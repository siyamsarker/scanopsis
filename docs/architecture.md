# How Scanopsis works

See what runs where, how data moves through Scanopsis, and why it is built this
way. Read it before you change the code, or when you need to explain the design
to someone.

**Audience:** Developers · **Back to:** [README](../README.md) · [All guides](../README.md#documentation)

---

The diagrams use [Mermaid](https://mermaid.js.org/), which GitHub draws as
pictures. In a plain text viewer, read each one as a list of steps.

## The parts

Scanopsis has two parts that run:

| Part | What it is | What it keeps |
| --- | --- | --- |
| Scanopsis | One Go binary. It serves the JSON API, the web interface (embedded in the binary) and the health check, and it runs the background jobs. | The backup files, in the folder `/var/lib/scanopsis/backups`. Everything else is in PostgreSQL, except a few things in memory, see [Run one server per database](#run-one-server-per-database). |
| PostgreSQL | The only datastore: users, sessions, settings, services, scans, findings, SonarQube analyses and the audit log. | Everything. Back it up, on the Backups page or with `pg_dump`. |

The binary has two more modes: `scanopsis admin ...` for account recovery and
report export (see [operations](operations.md)), and `scanopsis healthcheck`,
which the container health check runs.

Scanopsis talks to four outside systems:

| System | Direction | Why |
| --- | --- | --- |
| GitLab | Scanopsis calls GitLab | To sign users in with OpenID Connect, to read a user's groups, and to download the public keys that check CI ID tokens. |
| GitLab CI jobs | Jobs call Scanopsis | To upload Trivy reports. |
| SonarQube | Both ways | SonarQube calls the webhook after an analysis. Scanopsis calls the SonarQube Web API to read the results. |
| GitHub | Scanopsis calls GitHub | To learn whether a newer version exists, once a day, while the update check is on. See [security](security.md#the-update-check). |

Scanopsis never calls the GitLab API with a stored access token, see [Key design
decisions](#key-design-decisions).

```mermaid
flowchart LR
    Browser[Browser] -->|HTTPS| Proxy[Reverse proxy<br/>terminates TLS]
    CI[GitLab CI job] -->|HTTPS, ID token| Proxy
    Sonar[SonarQube] -->|HTTPS, signed webhook| Proxy
    Proxy -->|HTTP| App[Scanopsis<br/>Go binary + web UI]
    App --> DB[(PostgreSQL)]
    App -->|OIDC, signing keys| GitLab[GitLab]
    App -->|Web API, token| Sonar
```

## How data moves

### Sign-in with GitLab, then a two-factor code

Every user passes two factors, local and GitLab users alike. A session starts
after the first factor, but it cannot use the application until the second
factor is checked. When the second factor passes, the session gets a new token,
so a token captured before is useless.

```mermaid
sequenceDiagram
    actor U as User
    participant B as Browser
    participant S as Scanopsis
    participant G as GitLab
    participant D as PostgreSQL
    U->>B: Select "Sign in with GitLab"
    B->>S: GET /api/v1/auth/gitlab/login
    S-->>B: Set short-lived cookie (state, nonce, PKCE verifier), redirect to GitLab
    B->>G: Authorization request (code flow, PKCE)
    G-->>B: Redirect with code
    B->>S: GET /api/v1/auth/gitlab/callback?code=...
    S->>G: Exchange code, verify ID token
    opt Allowed groups are set
        S->>G: Read groups (userinfo)
    end
    S->>D: Create or update the user (new users are viewers), store session hash
    S-->>B: Session cookie, redirect
    alt User has no two-factor secret
        B->>S: POST /api/v1/auth/mfa/enrollment
        B->>S: POST /api/v1/auth/mfa/enrollment/confirm (code)
        S-->>B: 10 recovery codes (shown once)
    else User has enrolled
        B->>S: POST /api/v1/auth/mfa/verify (code)
    end
    S->>D: Mark the session as two-factor verified and replace its token
    S-->>B: New session cookie
```

Local sign-in replaces the first half with `POST /api/v1/auth/local/login`: a
username and a password, checked against an Argon2id hash. Then it goes on the
same way. The first administrator is created once, on the setup page, with a
one-time token from the server log. See the [getting started
guide](getting-started.md).

### Upload from CI with an ID token

```mermaid
sequenceDiagram
    participant J as CI job
    participant S as Scanopsis
    participant G as GitLab
    participant D as PostgreSQL
    Note over J,G: GitLab creates the ID token for the job (id_tokens, aud = Scanopsis URL)
    J->>S: POST /api/v1/ingest/trivy?kind=image (Bearer token, gzip JSON)
    S->>S: Rate limit per client address
    S->>G: Fetch signing keys, only for a key it does not have yet
    S->>S: Check signature, issuer, audience, expiry and claims
    S->>S: Check allowed namespaces, protected refs and the project rate
    S->>S: Wait for memory, then read and parse the report
    S->>S: Wait for a database slot
    S->>D: One transaction: find or create the service and lock it, replace the scan of the same job, insert scan and findings
    S-->>J: 201 with the stored counts
    Note over S,D: A refused upload gets an error code and is written to the audit log
```

The project, pipeline, job, branch and commit come from the checked token, never
from the report. Uploading the same job, reported artifact name and kind again
replaces the earlier scan, so a retried job never duplicates data. Uploads of one GitLab
project take a database advisory lock, one at a time, so two first uploads
create one service, not two. Each upload also locks the row of its service
before it writes the scan, so an administrator's archive or delete of the
service waits until the upload has finished. A service archived before that
lock refuses the upload (`409 service_archived`); a service deleted before it
is created again, as for a first upload, and the scan is stored.

Uploads are admitted by the memory they need, which grows with their size, so
many small reports run at once and large ones fewer at a time. At most a quarter
of the database connections store uploads at the same time. [Upload Trivy
reports from GitLab CI](integrations/gitlab-ci.md) lists every limit.

### SonarQube: webhook, Web API and sync

```mermaid
sequenceDiagram
    participant Q as SonarQube
    participant S as Scanopsis
    participant W as Worker (in the same process)
    participant D as PostgreSQL
    Q->>S: POST /api/v1/hooks/sonarqube (HMAC-SHA256 header)
    S->>S: Verify the signature over the raw body
    S->>D: Record the delivery as pending (once per task ID)
    S-->>Q: 202 Accepted
    S->>W: Queue (500 entries)
    W->>D: Find the service by project key
    W->>Q: Web API: measures, latest analysis
    W->>D: Store the analysis, set the delivery outcome
    loop Every sync interval (default 15 min)
        W->>Q: Latest analysis of every linked project
        W->>D: Store analyses that are new
    end
```

The webhook answers at once and does the work afterwards, because SonarQube
waits only 10 seconds. The sync every interval is the safety net for deliveries
that were lost, refused or interrupted. It runs under a database advisory lock,
so only one server syncs at a time.

### Reading the dashboards

```mermaid
flowchart LR
    B[Browser] -->|Session cookie| M{Middleware}
    M -->|No session| E1[401]
    M -->|Two-factor or password change pending| E2[403]
    M -->|Complete session, role ok| H[Handler]
    H -->|SQL, no raw reports| D[(PostgreSQL)]
    H --> J[JSON]
```

Reads never load the stored original report. Only `scanopsis admin
export-report` does, on request. The portfolio and the service pages are
computed in SQL from the counts kept on each scan row and from the latest
SonarQube analysis. See [What "current" means](#what-current-means).

## Trust boundaries

| Boundary | Who is on each side | What crosses it | What protects it |
| --- | --- | --- | --- |
| Network to the reverse proxy | Anyone, and the proxy | HTTPS requests | TLS at the proxy. |
| Proxy to Scanopsis | The proxy, and Scanopsis | HTTP requests with `X-Forwarded-For` | The proxy runs next to Scanopsis. `SCANOPSIS_TRUSTED_PROXIES` names the only addresses whose forwarded header is believed. |
| Browser to the API | Users, and Scanopsis | Session cookie, JSON | Session and role checks, a cross-origin check, security headers. |
| CI job to the upload endpoint | A job in your GitLab, and Scanopsis | A signed ID token and a report | Signature check against your GitLab's keys, audience, namespace and protected-ref rules. The report is treated as untrusted data. |
| SonarQube to the webhook | SonarQube, and Scanopsis | A signed JSON body | HMAC signature with a shared secret. The body only names a project and a task: the values are read from SonarQube afterwards. |
| Scanopsis to GitLab and SonarQube | Scanopsis, and those servers | Requests, with a bearer token for SonarQube | Certificate checks that cannot be turned off. No redirects to another scheme or host for SonarQube calls. |
| Scanopsis to PostgreSQL | Scanopsis, and the database | SQL | A private network. Secrets are encrypted before they are stored. |

[Security](security.md) lists the controls on each boundary and the risks that
remain.

## Data model

Migrations in `internal/store/migrations` create and update the schema when the
server starts. The tables:

| Table | What it holds |
| --- | --- |
| `users` | One row per person. `source` is `local` or `gitlab`. Local users have an Argon2id `password_hash`. GitLab users have a `gitlab_user_id` and the `gitlab_issuer` (the GitLab URL); the pair is unique. A GitLab user that an administrator added has no `gitlab_user_id` until the first sign-in, which matches it by username; at most one such row waits per GitLab URL and username. `role` is `admin` or `viewer`. `disabled_at` is set while the account is disabled. Two-factor state: the encrypted secret, when it was enabled, the last accepted time step, the count of wrong codes in a row (ten lock the second factor), and a flag that forces a password change after a reset. |
| `sessions` | One row per sign-in. The key is the SHA-256 of the session token, never the token. Also a stable number shown in the session list, the user, the creation, last-seen and expiry times, whether the second factor passed, and the client address and User-Agent (first 200 bytes) at sign-in. |
| `recovery_codes` | The stored form of each recovery code: an HMAC keyed from the secret key, or the SHA-256 of a code issued by version 0.1.0. Also its version and when it was used. |
| `settings` | The runtime settings. Plain values are JSON, secret values are encrypted. Each row records whether the value came from the environment or the Settings page, who changed it and when. |
| `audit_log` | Security events: actor, action and a JSON detail. |
| `services` | One service per GitLab project: name, GitLab project ID and path, the optional SonarQube project key, the key its pipeline declared in an upload while it waits for SonarQube to confirm it, the dashboard branch an administrator chose (`default_ref`), how it was created (`ingest` or `manual`), and whether it is archived. |
| `scans` | One Trivy report for one artifact in one CI job: pipeline, job, ref, whether the ref was protected, commit, the time Trivy ran (`scanned_at`), the time Scanopsis received it, the counts per severity and of fixable, secret and suppressed findings, and the report as uploaded, gzip-compressed (`raw_report`). The artifact is stored twice: `artifact_name` as the report named it (`web-frontend:4`) and `artifact_key`, the identity (see [Artifact identity](#artifact-identity)). A job, reported artifact name and kind exist once per service. |
| `vulnerabilities` | The vulnerabilities of a scan: target, class, package, installed and fixed version, ID, severity, status, title, link, and whether and why Trivy suppressed it. |
| `secret_findings` | The secret findings of a scan: target, rule, category, severity and line numbers. The matched text is never stored. |
| `sonar_analyses` | One SonarQube analysis of a linked service: the quality gate and its conditions, every measure as reported, the mode (`mqr` or `standard`), the normalised ratings, coverage and duplication (empty when not reported). |
| `sonar_deliveries` | Every webhook delivery, linked or not, with its outcome (`pending`, `linked`, `unlinked`, `failed`), a detail text, the number of attempts, and the GitLab project, pipeline and analysis time the analysis names. It feeds the Integrations page and the links described in the [SonarQube guide](integrations/sonarqube.md#step-4-link-projects-to-services). |

Deleting a service deletes its scans, findings and analyses (`ON DELETE
CASCADE`). Deleting a scan deletes its findings.

## Background jobs

All jobs run inside the Scanopsis process. There is no separate worker.

| Job | When | What it does |
| --- | --- | --- |
| Session clean-up | Every hour | Deletes sessions past their absolute or idle expiry. |
| SonarQube workers | All the time | Four workers process queued webhook deliveries. Up to 500 wait. A delivery that finds the queue full stays pending for the next sync. |
| SonarQube sync | Every sync interval (default 15 minutes, at least 1 minute), checked every 10 seconds | Reads the newest analysis of every linked project. Marks deliveries pending for more than 10 minutes as interrupted. Stops early when SonarQube does not answer. Holds an advisory lock on a connection of its own, and no pooled connection while it calls SonarQube. |
| Retention | One minute after start, then every 24 hours | Deletes scans, SonarQube analyses and deliveries older than the retention period (default 90 days), but keeps the current scans and the latest analysis of every service. Empties the stored original report of a scan that is not current after 30 days. Deletes audit events after 365 days, or after the retention period if that is longer. A run that deletes anything writes an audit event. See [operations](operations.md). |
| Update check | One minute after start, then every 24 hours, while the setting is on | Asks GitHub for the version branches and keeps the newest number in memory for `GET /api/v1/updates`. A failed check logs a warning and changes nothing else. |
| Backup schedule | At the times set on the Backups page, in the time zone set there; the clock is checked at least once a minute | Takes a scheduled backup, then deletes scheduled backups older than the keep period, except the newest. The result of the last run is kept in the backup folder, so a failure survives a restart. |

## Artifact identity

Scanopsis must know which scans are of the same thing, so that a new scan
replaces the older one and "new" and "fixed" mean something. That is the
**artifact key**, stored on every scan next to the artifact name as reported:

- An image: its name without the tag and digest. The registry and its port are
  part of the name, and letter case is kept (`registry.example.com:5000/team/app:1`
  is `registry.example.com:5000/team/app`).
- A scanned folder: `.` for the project's own folder, otherwise the path inside
  it, found with the project path of the token (`/builds/demo/web-frontend` is
  `.`, `/builds/demo/web-frontend/services/api` is `services/api`).
- Or the value of the optional `artifact` upload parameter, when the pipeline
  gives one.

Before 0.4.1 the name with its tag was the identity, so a pipeline that tags
each run (`web-frontend:4`, `web-frontend:5`) looked like many images and the
totals of a service added up over pipelines. Everything that means "the same
artifact" now uses the key: the current state, new and fixed findings, earlier
scans, trends, search, filters and data retention. The name as reported stays
for display and for replacing the scan of a retried job. The OS-package
targets of an image scan are stored with the key instead of the tagged name
(`web-frontend-stage (alpine 3.20.3)`), so the same finding matches from one
tag to the next. The [GitLab CI guide](integrations/gitlab-ci.md#how-scanopsis-tells-artifacts-apart)
shows the rules from a pipeline's side.

## What "current" means

The dashboards show the current state of a service. The definition is exact:

- **Which ref.** One rule decides the ref a dashboard shows. A `ref` you select
  on the page, or pass to the API, wins. Otherwise the **dashboard branch** an
  administrator chose for the service is used, even when it has no scans yet:
  the dashboards then say, for example, "No scans of main yet" and do not fall
  back to another branch. When no dashboard branch is chosen, the ref of the
  most recent scan is used, so a scan of any branch can change what is shown.
  The API reports which case applied as `ref_source`: `requested`, `default` or
  `latest`.
- **Which scans.** For that ref, the current state is the **latest scan per
  artifact key and kind**. "Latest" means the newest `scanned_at`, the time in the
  Trivy report (`CreatedAt`), then the highest scan ID. It is not the time the
  report arrived. If the report time is in the future, Scanopsis uses its own
  clock instead, so a wrong clock cannot keep a scan current forever.
- **Which numbers.** The numbers on the portfolio and the service page are the
  sums of the counts of those latest scans. Only unsuppressed findings count.

So a report uploaded late does not replace newer results, and a retried job
replaces only itself.

The queries behind these numbers read indexes, not whole tables. They stay fast
with 500 services and 90 days of history, which is about 540,000 scans and
millions of findings:

- The portfolio finds the latest scan per artifact key by jumping from one key
  to the next in a covering index on `scans` that also holds the counts, so it
  never reads the table. A second index finds the ref with the most recent scan
  of a service.
- "First seen" looks for the same finding in the earlier scans of an artifact,
  through an index on the scan and a hash of the vulnerability ID, package and
  target. The hash is needed because those fields can be 4,096 bytes long, more
  than an index entry holds. The query then compares the real values.
- The vulnerability search reads the current scans in its scope once, through an
  index on the lower-case vulnerability ID and the scan. By default the scope
  is, for each service, the ref its dashboards show and every protected ref. A
  partial index on the scans of protected refs finds those without visiting
  every branch. `scope=all` searches every ref. The search lists at most 1,000
  findings, the most severe first, and reports the true totals with a
  `truncated` flag. A scan diff lists at most 500 new and 500 fixed findings and
  reports the full counts the same way.
- A service overview reads all its numbers in one read-only transaction, so they
  all come from the same moment.

## Backups and restores

The package `internal/backup` writes, reads and restores backups. One job
runs at a time, and the service refuses a second job with `busy`. A
PostgreSQL advisory lock of its own keeps two instances of Scanopsis on one
database from running a backup or a restore at the same time. A backup does
not wait for the retention job or the SonarQube sync: it reads everything in
one transaction. Only a restore also takes their advisory locks, and waits up
to two minutes for them, so neither runs while the data is replaced. The jobs
run in the background; the page and the API read their progress.

Three other tasks read a whole backup: the check of an uploaded file, the
preview of a restore, and the check of a file that appeared in the folder
without being written or checked by Scanopsis, so the list can mark a damaged
one. They run in the background too, one at a time, and are stopped when
Scanopsis shuts down. When several wait, the check of an upload goes first,
then a preview, then the check for the list. A check for the list that is
running stops when an upload check or a preview starts to wait, and is tried
again at a later listing. The outcome of every check of a
whole file is kept in `.checked.json` in the backup folder, by name, size and
modification time. The API answers `202` with the state `checking` and
the page asks again every few seconds, so no request waits while a large file
is read. A preview that nobody asks for during 60 seconds, because its dialog
was closed, is stopped. A finished preview is kept for an hour while the file
stays the same.

**The archive.** A backup is a gzip-compressed tar file with a fixed order:

1. `manifest.json` first: the version of Scanopsis, the time, the kind, a
   fingerprint of the secret key, the schema version and the tables with their
   columns.
2. The tables, one after the other, as PostgreSQL CSV in `tables/<name>/`
   files of at most 8 MiB. A table is never held in memory as a whole.
3. `checksums.json`: the row count, size and SHA-256 of every table.
4. `signature` last: an HMAC-SHA-256 over the manifest and the checksums,
   keyed from `secrets/secret_key`. The checksums cover every table, so the
   signature covers the whole file.

A backup holds every Scanopsis table except `sessions` and the migration
history. All tables are read in one read-only, repeatable-read transaction, so
the backup is consistent while uploads continue.

**The restore.** Scanopsis reads and verifies the whole file first (signature,
checksums, key fingerprint, schema version, and limits on how far the file may
expand). Only then does it back up the current data (unless that was
skipped), so that a damaged file costs no backup and the data can change only
for a moment between that backup and the replacement. Then it changes the
database in one transaction:

1. drops the Scanopsis tables only, and nothing else in the database;
2. replays the migrations up to the schema version of the backup;
3. loads the table data and resets the sequences;
4. replays the migrations that are newer than the backup;
5. records the migration history, ends all sessions, writes the audit entry
   and runs `ANALYZE`;
6. commits.

Migrations run inside this transaction, so a statement that cannot run in a
transaction is not supported in a migration: it would make restores fail. The
one exception is `CREATE INDEX CONCURRENTLY` and `DROP INDEX CONCURRENTLY`,
which run without `CONCURRENTLY` here. A failure anywhere before the commit
leaves the database as it was. When the commit itself fails, for example
because the connection breaks, Scanopsis cannot tell whether PostgreSQL saved
the restore, so it handles it like a restore that committed and could not
finish (see below).

**Restore mode.** Restore mode starts when the data replacement starts: after
the whole file was verified and the backup of the current data (unless it was
skipped) was taken. From then until the restore has finished, the API answers
`503 restoring`, apart from the version and the restore status, so that
nothing writes to tables that are being replaced. After the commit,
Scanopsis refreshes what it holds in memory. If that fails, or the commit
failed, the server stays in restore mode and asks for a restart.

## Key design decisions

| Decision | Why |
| --- | --- |
| **No GitLab API token.** Scanopsis stores no personal or project access token for GitLab. Its only GitLab credential is the secret of the sign-in application, encrypted. | A stored token is a credential to protect, rotate and scope. Scanopsis needs only three things from GitLab: sign-in (users sign in themselves), group membership (read with the user's own token during sign-in), and the signing keys (public). |
| **GitLab CI ID tokens for uploads.** | GitLab creates and signs a short-lived token for each job. Scanopsis checks it against your GitLab's public keys. There is no shared upload secret to create, store or leak, and the token proves the project, pipeline, job, ref and commit. |
| **Current state follows the Trivy report time.** | The dashboards describe what Trivy found and when. Using the report time makes the result independent of upload order and network delays. |
| **The original report is kept compressed, for a while.** | It lets you check any number against what Trivy wrote: `scanopsis admin export-report` writes it out for `trivy convert`. No page or API reads it. It is also most of the database and of every backup, so retention empties it 30 days after the scan, unless the scan is current. A cleared report cannot be exported. |
| **Settings start from the environment, then live in the database.** | A new deployment can start from a file. Afterwards administrators change settings without a restart, and an old environment file cannot quietly undo their changes. See [configuration](configuration.md). |
| **Two-factor authentication for everyone.** | Scanopsis shows vulnerability data for every service, so every account, GitLab accounts too, enrols an authenticator app (TOTP). |
| **One binary and one database.** | The load is small: a few thousand uploads a day. Fewer parts means less to run, secure and upgrade. |
| **Secrets encrypted with one key from the environment.** | The database holds two-factor secrets and the credentials entered on the Settings page. A backup is useless without the key, and its signature is made with a key derived from it. See [configuration](configuration.md). |

### Run one server per database

The design supports one Scanopsis server per database, not more:

- Rate limits and the setup token live in memory, so each server would have its
  own.
- The settings are read into memory at start and updated in the server that
  handled the change. Another server would not see the change until it restarts.
- The SonarQube sync and the retention job use database advisory locks, so a
  second server does not corrupt data. That is a safety net, not support.

For availability, rely on the container restart policy and on backups. A second server on the same database would not know about a restore in progress.

---

[Back to the README](../README.md) · [All guides](../README.md#documentation) · Found a mistake? [Open an issue](https://github.com/siyamsarker/scanopsis/issues)
