# Troubleshooting

Something is wrong and you want it fixed. Find what you see in the tables
below, read the cause, and apply the fix.

**Audience:** Operators · **Back to:** [README](../README.md) · [All guides](../README.md#documentation)

---

Start with the log. Run `docker compose` commands in `deploy/compose`:

```sh
docker compose logs --since 10m scanopsis
```

Messages are quoted exactly as Scanopsis prints them. `...` stands for text
that depends on your installation. The tables are grouped by where you see the
problem.

## Start-up

The container restarts in a loop, or `docker compose ps` shows `Restarting`.
Read the first lines of the log.

### Configuration errors

Scanopsis checks its settings first. It prints `configuration error:`, then
one line per problem, and exits with status 2. Fix every line, then run
`docker compose up -d`.

| Message | Cause | Fix |
|---|---|---|
| `SCANOPSIS_PUBLIC_URL is required, for example https://scanopsis.example.com` | The variable is missing or empty. | Set it in `.env`. |
| `SCANOPSIS_PUBLIC_URL must be an absolute http or https URL, got "..."` | No scheme or host, or a scheme other than `http` or `https`. | Write the full address, such as `https://scanopsis.example.com`. |
| `SCANOPSIS_PUBLIC_URL must not contain a path, query, fragment or credentials, got "..."` | The address has more than scheme, host and port. | Remove the rest. A trailing slash is fine. |
| `SCANOPSIS_DATABASE_URL is required` | No database URL, or an empty one. | In Compose, check that `secrets/database_url` exists and is not empty. |
| `SCANOPSIS_DATABASE_URL and SCANOPSIS_DATABASE_URL_FILE are both set; set only one` | Both forms are set. The same message exists for the key and the other secrets. | Remove one. |
| `SCANOPSIS_DATABASE_URL_FILE cannot be read: open ...: no such file or directory` | The file is not in the container. The same for other `_FILE` variables. | Check the path and the `secrets:` entry in `compose.yaml`. |
| `SCANOPSIS_SECRET_KEY is required; generate one with: openssl rand -base64 32` | No key. | Create `secrets/secret_key`, see [step 2 of the getting started guide](getting-started.md#step-2-create-the-secrets). |
| `SCANOPSIS_SECRET_KEY is not valid (key must be 32 bytes, got 3); ...` or `(key is not valid base64)` | The key is not base64, or not 32 bytes. | Make a new key if no data depends on the old one. Otherwise see [the secret key](configuration.md#the-secret-key). |
| `SCANOPSIS_LOG_LEVEL must be debug, info, warn or error, got "..."` | Unknown level. | Use one of the four. |
| `SCANOPSIS_TRUSTED_PROXIES contains "...", which is not an IP address or CIDR range` | An entry is neither an address (`172.30.0.10`) nor a range (`10.0.0.0/8`). | Fix the entry. Separate entries with commas. |
| `SCANOPSIS_LOCAL_LOGIN_ENABLED must be true or false, got "yes"` | Also for `SCANOPSIS_GITLAB_LOGIN_ENABLED`, `SCANOPSIS_GITLAB_SIGNUP_ENABLED` and `SCANOPSIS_INGEST_PROTECTED_REFS_ONLY`. | Use `true` or `false`. |
| `SCANOPSIS_SESSION_IDLE_TIMEOUT must be a duration such as 30m or 8h, got "5"` | A number without a unit. Also for the absolute timeout and `SCANOPSIS_SONAR_SYNC_INTERVAL`. | Add a unit: `30m`, `8h`, `1h30m`. |
| `SCANOPSIS_SESSION_IDLE_TIMEOUT must be at least 5m` | Too short. | Use `5m` or more. |
| `SCANOPSIS_SESSION_ABSOLUTE_TIMEOUT must not be shorter than SCANOPSIS_SESSION_IDLE_TIMEOUT` | The two contradict each other. | Make the absolute timeout at least as long. |
| `SCANOPSIS_RETENTION_DAYS must be a whole number from 7 to 3650, got "..."` | Not a whole number, or out of range. | Use 7 to 3650. |
| `SCANOPSIS_GITLAB_URL is required when other GitLab settings are set` | A client ID, secret or groups without the GitLab URL. | Set the URL, or remove the others. |
| `SCANOPSIS_GITLAB_CLIENT_SECRET is required when SCANOPSIS_GITLAB_CLIENT_ID is set` (or the other way round) | Only one half of the GitLab application. | Set both or neither. |
| `SCANOPSIS_SONAR_URL and SCANOPSIS_SONAR_TOKEN must be set together (the webhook secret needs both)` | Only one of URL and token, or a webhook secret without them. | Set URL and token together. |
| `SCANOPSIS_GITLAB_URL must be an absolute http or https URL, got "..."` | Same rules as the public URL. Also for `SCANOPSIS_SONAR_URL`. | Fix the address. |

### Errors after the configuration was accepted

These show up as `scanopsis stopped with an error`, with the cause in the
`error` field.

| Message | Cause | Fix |
|---|---|---|
| `read SCANOPSIS_CA_FILE: open ...: no such file or directory` | The CA file is not mounted at that path. | Mount it, see [trust an internal certificate authority](deployment.md#trust-an-internal-certificate-authority). |
| `SCANOPSIS_CA_FILE ... contains no PEM certificates` | The file is empty or not PEM. | Put the CA certificate in PEM format in it. |
| `parse database URL: ... invalid percent-encoded token ...` | A special character in the password is not encoded. | [Encode the password](deployment.md#step-2-write-the-database-url). |
| `connect to database: ... connection refused` (or `no such host`, `password authentication failed`) | The database is down, unreachable, or the password differs. | `docker compose ps db`. Compare `secrets/database_url` with `secrets/postgres_password`. PostgreSQL reads the password only when `data/postgres` is first filled. |
| `connect to database: ... x509: certificate signed by unknown authority` | Your own PostgreSQL uses a private CA and the URL has `sslmode=verify-full`. `SCANOPSIS_CA_FILE` does not cover the database. | Add `sslrootcert=` to the URL, see [step 2](deployment.md#step-2-write-the-database-url), and mount the file, see [step 3](deployment.md#step-3-remove-the-bundled-database). |
| `read migration status: ... permission denied for schema public (SQLSTATE 42501)` | The database role cannot create tables. | Make the role the database owner, or run `GRANT CREATE ON SCHEMA public TO scanopsis;`, see [step 1](deployment.md#step-1-create-the-role-and-the-database). |
| `apply migration <file>: ...` | A schema change failed, for example because it could not lock a table within 10 seconds. | Read the database error. Start again; the next start continues where this one stopped. If it keeps failing, [roll back](deployment.md#roll-back). |
| `listen on :8080: ... address already in use` | Something else uses the port in the container, or `SCANOPSIS_LISTEN_ADDR` is wrong. | Check `SCANOPSIS_LISTEN_ADDR`. |
| `setting gitlab.client_secret cannot be decrypted: SCANOPSIS_SECRET_KEY changed or is wrong` | The saved secret was encrypted with another key. Also for `sonar.token` and `sonar.webhook_secret`. | Put the original key back, see [the secret key](configuration.md#the-secret-key). |
| `gitlab.allowed_groups from SCANOPSIS_GITLAB_ALLOWED_GROUPS: Group path "/platform" must not start or end with a slash.` | An invalid group path in the environment. Another rule: `must not contain spaces.` | Fix the variable. This check needs the database, so it shows up after the connection works. |
| `SCANOPSIS_SONAR_SYNC_INTERVAL must be at least 1m` | The variable is below one minute on a new installation, one without an administrator yet. | Set `1m` or more, or remove the variable to use `15m`. An installation that exists starts anyway: it ignores the variable and logs a warning that it is below the minimum. |
| `local sign-in is disabled but GitLab sign-in is not fully configured, so nobody could sign in: ...` | Local sign-in is off and GitLab sign-in is incomplete. The message names the fix. | Follow it, or [turn local sign-in on again](operations.md#turn-local-sign-in-on-again). |
| `local sign-in and GitLab sign-in are both turned off, so nobody could sign in: ...` | Both sign-in switches are off. If the message adds `and GitLab sign-in is not fully configured`, the GitLab URL, Application ID or secret is missing too. The message names the fix for each switch. | Follow it for one of the two switches, or [turn local sign-in on again](operations.md#turn-local-sign-in-on-again). |
| `setting ... has an unreadable stored value` or `... has an invalid stored value` | A row in the `settings` table was changed by hand. | Delete the row so the setting falls back to its default, or restore a backup. |

To see what the container sees:

```sh
docker compose config --quiet && echo config-ok
docker compose logs scanopsis | grep 'scanopsis starting' | tail -1
```

## Sign-in and two-factor

### First-run setup

| What you see | Cause | Fix |
|---|---|---|
| "The setup token is not correct. Copy it again from the server log." (`invalid_setup_token`) | The token is from an earlier start, or incomplete. Every start makes a new one. | `docker compose logs scanopsis \| grep setup_token` and use the last one. |
| "Setup is already complete. Sign in instead." (`setup_complete`) | An administrator exists. | Sign in. If you cannot, see [recovering access](operations.md#recovering-access-when-locked-out). |
| The log has no `setup_token` line | An administrator already exists. | Sign in. |
| The first page is **Welcome to Scanopsis** with two choices, not a form | This is the first screen of a new installation. | Select **Set up a new installation**, or **Restore from a backup** to move from another host. |
| "The password must be at least 12 characters long." (or another `weak_password` rule) | The password breaks a rule: at least 12 characters, at most 1024 bytes, not the user name, not one repeated character. | Choose another password. |

### Local sign-in

| What you see | Cause | Fix |
|---|---|---|
| "Wrong username or password." (`invalid_credentials`, 401) | Unknown user or wrong password; both get the same answer on purpose. GitLab users have no local password. | Check the spelling, or [reset the password](operations.md#reset-a-password). |
| "Too many sign-in attempts. Wait N seconds and try again." (`too_many_attempts`, 429) | A [rate limit](configuration.md#rate-limits). After repeated wrong passwords for one name, every password for it is refused for a while, the right one too. Behind a proxy without `SCANOPSIS_TRUSTED_PROXIES`, all users share one limit. | Wait the seconds in `Retry-After`. Set `SCANOPSIS_TRUSTED_PROXIES`. |
| "The server is busy. Try again in a moment." (`busy`, 503) | Many password checks at once. | Try again. |
| "Local sign-in is not enabled on this server." (`not_enabled`, 404) | Local sign-in is off. | Sign in with GitLab, or [turn it on again](operations.md#turn-local-sign-in-on-again). |
| "Sign-in failed because of a server problem. ..." (`internal_error`, 500) | A database or server error. | Read the log. |

### GitLab sign-in

After a failure, the browser opens `/login?error=<code>`.

| Code and message | Cause | Fix |
|---|---|---|
| `access_denied`: "You cancelled the sign-in on GitLab." | The user selected **Deny** on GitLab. | Try again. |
| `group_not_allowed`: "Your GitLab account is not in a group that may use Scanopsis. ..." | The user is in none of the allowed groups. | Add the group, with its exact upper and lower case, see the [GitLab sign-in guide](integrations/gitlab-sso.md). |
| `account_disabled`: "Your account is disabled. Ask an administrator to enable it." | An administrator disabled the account. | [Enable it](operations.md#disable-enable-or-delete-a-user). |
| `not_added`: "Your GitLab account has not been added to Scanopsis. Ask an administrator to add you." | No administrator added this GitLab user, and **GitLab sign-up** is off. An added user with another spelling, or added before the GitLab URL changed, does not match. The audit log has a failed sign-in with the reason `not_added`. | Add the user on the **Users** page with **Add person** and **GitLab user**, by the username they sign in with, or turn **GitLab sign-up** on, see [who gets an account](integrations/gitlab-sso.md#who-gets-an-account). |
| `login_expired`: "The sign-in took too long or was started in another tab. Try again." | The sign-in cookie is missing or older than 10 minutes, or the browser used another host name than `SCANOPSIS_PUBLIC_URL`. | Start again under exactly the public URL. Check that the proxy passes `Set-Cookie`. |
| `login_failed`: "Sign-in with GitLab failed. ..." | Anything else: wrong client secret, GitLab unreachable, an untrusted certificate, a wrong clock. | Read the log line `GitLab sign-in failed` and its `error` field. |
| `gitlab_unavailable`, 503: "GitLab could not be reached. Try again in a few seconds, or sign in as the local administrator." | Scanopsis could not read GitLab's OpenID Connect configuration. The log line `GitLab discovery failed` says why. | Check DNS, the route and the certificate. For a private CA, see [trust an internal certificate authority](deployment.md#trust-an-internal-certificate-authority). Scanopsis tries again 10 seconds after a failure. |
| `not_enabled`: "GitLab sign-in is turned off. Use a local account instead." | GitLab sign-in is not fully set up, or **GitLab accounts** is off on the Settings page. | Set the GitLab URL, application ID and secret, and turn **GitLab accounts** on. `curl -s <public URL>/api/v1/auth/methods` must show `"gitlab":true`. |

### Two-factor codes and passwords

| What you see | Cause | Fix |
|---|---|---|
| "That code is not correct. Wait for a new one in the app and try again." (`invalid_code`, 401) | The code expired, was mistyped or already used, or a clock is wrong. A code is valid 30 seconds before and after the current time, once. | Wait for the next code. Check the time on the server and the phone. |
| "That recovery code is not correct, or it was already used." | Wrong or used code. Each works once. | Use another one. If none is left, ask an administrator to reset your two-factor authentication. |
| `too_many_attempts`, 429, on the code page | More than 5 code attempts at once for this user; after that, one every 30 seconds. | Wait. |
| `mfa_locked`, 423: "Too many wrong codes. Ask an administrator to reset two-factor authentication." | Ten wrong codes in a row. The second factor is locked and the user's sessions ended. The audit log has `mfa.locked`. | An administrator selects **Reset two-factor** in the user's actions menu on the **Users** page or runs [`reset-2fa`](operations.md#reset-two-factor-authentication). A password reset from the command line also lifts the lock. |
| Every code fails and the log says `cannot decrypt TOTP secret; check SCANOPSIS_SECRET_KEY` | The key is not the one that encrypted the secrets, for example after a restore. | Put the original key back, see [the secret key](configuration.md#the-secret-key). |
| `password_change_required`, 403: "Change your password to continue." | The account is new, or an administrator reset its password, on the **Users** page or from the command line. | Change it on the page that opens. |
| "The current password is not correct. Use the temporary password you were given." | Wrong current password. | Use the temporary password the administrator gave you. |
| "The current password is not correct." under **Current password** on the account page | Wrong current password. | Type the password you signed in with. If you forgot it, ask an administrator for a temporary one with **Reset password** on the **Users** page. |
| `not_local`, 403: "Only local accounts have a password here. Change it where you sign in." | A GitLab user tried to change a password. | Change it in GitLab. |

### Errors you can see anywhere

| What you see | Cause | Fix |
|---|---|---|
| `unauthenticated`, 401: "Sign in to continue." | The session is missing, expired or ended. | Sign in again. |
| Sign-in works, but the next page asks you to sign in again | With an `https` public URL, the cookie is `Secure` and uses the `__Host-` prefix. Opening the site over plain `http`, or under another host name, loses it. | Open the exact public URL over `https`. |
| `forbidden`, 403: "This action requires the admin role." | You are a viewer. | Ask an administrator. |
| `cross_origin`, 403: "Cross-origin request rejected." | A browser sent a change from another site, or a proxy removed or rewrote `Origin` or `Sec-Fetch-Site`, or a proxy on a port other than 443 dropped the port from `Host` (nginx `$host` instead of `$http_host`), which refuses requests that send `Origin` without `Sec-Fetch-Site`, such as those of older browsers or scripts. | Open Scanopsis under its public URL. Do not rewrite `Origin` in the proxy, and pass `Host` with its port, see [use nginx](deployment.md#use-nginx). |
| `last_admin`, 409: "At least one enabled administrator must remain. Promote or enable another administrator first." | The change would leave no administrator. | Promote or enable another user first. |
| `username_taken`, 409: "A local account named "alice" already exists." or "A GitLab user named "alice" was already added or has signed in." | **Add person** refuses a name that is taken: for a local account the exact name, for a GitLab user the name in any letter case, among the GitLab users of the saved GitLab URL. | Use the existing account, or choose another name. |
| "A GitLab username can contain only letters, digits, '_', '-' and '.', cannot start with '-' or end in '.', '.git' or '.atom', and has at most 255 characters." (`invalid_request`, 400) | **Add person** with **GitLab user** accepts only usernames GitLab allows. A pasted name can hold a look-alike character or a space. | Copy the username from the person's GitLab profile address and type it again if needed. |
| `gitlab_not_configured`, 409: "Save the GitLab URL on the Settings page before adding GitLab users." | GitLab users belong to a GitLab URL, and none is saved. The **GitLab user** choice of **Add person** says "Save the GitLab URL on the Settings page first." | Save the GitLab URL in **Settings**, section **GitLab**, then add the user. |
| `own_account`, 409: "You cannot reset your own password. Ask another administrator, or run reset-password on the server." | An administrator asked the API to reset their own password. The **Users** page does not offer it. | Ask another administrator, or run [`reset-password`](operations.md#reset-a-password). |
| `no_admin_can_sign_in`, 409: "No administrator could sign in afterwards. Make another account that can sign in an administrator first." | The other administrators sign in with a method that is off, for example GitLab users while GitLab sign-in is off. | Make an account that can sign in an administrator first, or turn the other sign-in method on. |
| `busy`, 503: "The server is busy. Try again in a moment." with `Retry-After` | More API requests than database connections, or one client address used more than its quarter of the slots, for 3 seconds. Nothing was done. The log warns `request rejected: too many concurrent requests`. | Retry after `Retry-After`. If it happens often, find what keeps the database busy before raising `pool_max_conns`, see [when the server is busy](deployment.md#when-the-server-is-busy). |
| `request_timeout`, 408 | A request body did not arrive within 2 seconds. | Check the network between client and proxy. |
| `payload_too_large`, 413 (JSON) | An API body over 1 MiB. Uploads have their own limit. | Send less. |
| `internal_error`, 500: "Something went wrong. Try again later." | The cause is in the log. | Read the log. |
| "Scanopsis could not reach the server. Check your connection and try again." | The browser got no answer. | Check the proxy, the container and the network. |

## Uploads from CI

The [GitLab CI guide](integrations/gitlab-ci.md) lists every error code of the
upload with its fix. Use it first. The rows below are problems around
Scanopsis that give no Scanopsis message, or a surprising one.

| What the job log shows | Cause | Fix |
|---|---|---|
| `HTTP 000` and a curl error above it | No answer: wrong URL, DNS, firewall, or a certificate the runner does not trust. | From the runner, `curl <public URL>/healthz`. Install your CA on the runner. |
| `HTTP 000` after about four minutes, below `curl: (3) URL using bad/illegal format or missing URL` or `URL rejected` | curl refused the address before sending anything: `SCANOPSIS_URL` has a space, a quote or another character a URL cannot hold, or a hand-written upload added a value to the URL without encoding it. | Correct `SCANOPSIS_URL`. Encode added values as the scripts of the [GitLab CI guide](integrations/gitlab-ci.md) do. |
| `curl: (60) SSL certificate problem` | The runner does not trust the proxy's certificate. | Add the CA to the runner image. Do not use `curl -k`. |
| `HTTP 413` and an HTML page that names `nginx` | nginx accepts 1 MB by default. | Set `client_max_body_size 100m;`, see [use nginx](deployment.md#use-nginx). |
| `HTTP 502` or `HTTP 504` and an HTML page | The proxy cannot reach Scanopsis, or waited too long. | `docker compose ps`. In nginx use the `resolver` form from [use nginx](deployment.md#use-nginx), or restart nginx after Scanopsis was recreated. |
| `HTTP 503`, `gitlab_unavailable`: "The signature could not be checked: Scanopsis could not fetch the signing keys from GitLab. Try again later." | Scanopsis could not get GitLab's signing keys within 10 seconds (network, untrusted certificate). Not the token's fault. The answer hides the details on purpose. | Read the `cause` field of the log line `upload rejected`. For a private CA, set `SCANOPSIS_CA_FILE`, see [trust an internal certificate authority](deployment.md#trust-an-internal-certificate-authority). |
| `HTTP 503`, `busy`: "The server is processing other uploads. Retry later." | Other uploads use the upload memory, and this one did not fit within 30 seconds. | The CI script retries. Spread large uploads out, or raise the container memory and `GOMEMLIMIT` together, see [sizing](deployment.md#sizing). |
| `HTTP 503`, `ingest_not_configured`: "Uploads are not enabled: the GitLab URL is not configured in Scanopsis." | No GitLab URL is set. | Set it on the Settings page. |
| `HTTP 429`, `too_many_requests`, for many jobs at once | Runners behind one NAT address share a limit: 60 at once, then one a second. | Spread the uploads. The script retries. |
| The upload hangs, then `408` (`request_timeout`) | The report did not arrive within 5 minutes. | Upload from a faster network, or send it compressed (the CI script does). |
| `HTTP 201`, but the dashboard shows fewer findings than Trivy printed (for example no MEDIUM or LOW) | The scan ran with `TRIVY_SEVERITY` or `TRIVY_IGNORE_UNFIXED=true` set in the job, and the report was cut before the upload. | Use the scan flags of the [GitLab CI guide](integrations/gitlab-ci.md#step-2-add-the-scan-script-to-your-repository): `--severity UNKNOWN,LOW,MEDIUM,HIGH,CRITICAL --ignore-unfixed=false`. A flag wins over the variable. |
| `HTTP 400`, `invalid_parameter`: "artifact must be 1 to 200 printable characters: ..." | The optional `artifact` parameter is empty, only spaces, too long, or holds a control character or a non-ASCII space. | Use a plain name, see [keep two variants apart](integrations/gitlab-ci.md#keep-two-variants-apart). |
| `HTTP 400`, `invalid_parameter`: "sonar_key must be a SonarQube project key: ..." | `SONAR_PROJECT_KEY` is not a SonarQube project key: it has a character other than ASCII letters, digits, `-`, `_`, `.` and `:`, only digits, or more than 400 characters. The scripts encode the value, so Scanopsis gets it as written. | Use the key exactly as `sonar.projectKey` has it. |
| `HTTP 201` with `"sonar_key_ignored":"sonar_key_pending"` | The upload declared a SonarQube key, and no analysis of that key named this GitLab project in the last 7 days. The key waits on the service, and the Services page shows "Waiting for SonarQube project ...". | Nothing, if the analysis passes `-Dsonar.analysis.gitlabProjectId="$CI_PROJECT_ID"`: its webhook sets the key. Otherwise add that property, see [link from the upload](integrations/sonarqube.md#link-from-the-upload). |
| `HTTP 201` with `"sonar_key_ignored":"key_linked_to_other_service"` | Another service, maybe an archived one, has the declared key. A key of this project that waited is dropped. The audit log has `ingest.sonar_key_ignored`, not again while the service is unchanged, but again for a new reason or key or after any change of the service; the server log has a warning for every upload. | Check `SONAR_PROJECT_KEY`. If it is right, free the key on the other service on the Services page. |
| `HTTP 201` with `"sonar_key_ignored":"service_has_other_key"` | The service is linked to another SonarQube project, and Scanopsis keeps that link. The audit log has `ingest.sonar_key_ignored` with both keys, not again while the service is unchanged, but again for a new reason or key or after any change of the service. | If the project was renamed in SonarQube, change the key on the Services page. Otherwise correct `SONAR_PROJECT_KEY`. |
| `HTTP 201`, but nothing new on the dashboard | The dashboard shows another branch, or the portfolio is filtered. | See [web interface](#web-interface). |
| Rejected uploads you cannot see in the job log | The job ignores the answer on purpose. | The **Integrations** page lists recently refused uploads with the service and the reason; the audit log has `ingest.rejected`. Rejections before the allowed-namespaces check are recorded at most 10 at once per address, then one a minute. The server log has `upload rejected` for every one. |

## SonarQube

Open the **Integrations** page as an administrator. The **SonarQube** band
says whether analyses arrive and, if not, why. Each recent delivery shows the
service, an outcome and a detail. The
[SonarQube guide](integrations/sonarqube.md) explains the setup.

### The status band

| What you see | Cause | Fix |
|---|---|---|
| "SonarQube needs attention" | URL, token or webhook secret missing. | Set them on the Settings page. |
| "Server Unknown" or "Last sync Never" | No sync has finished yet. The first runs shortly after start. | Wait a minute. If it stays, read the last sync error. |
| "Ready, waiting for the first webhook" or "Last webhook Never" | No delivery arrived. | Check the webhook in SonarQube. |
| "Some analyses could not be read" | Recent deliveries have the outcome **Failed**. | Read their detail, see [delivery outcomes](#delivery-outcomes). |
| "Analyses arrive for projects no service is linked to" | Recent deliveries have the outcome **No service**. | Link the key on the service, or pass `-Dsonar.analysis.gitlabProjectId`, see [delivery outcomes](#delivery-outcomes). |
| "The last sync with SonarQube failed" with `payments:api: SonarQube answered 401 on api/measures/component` | The text names the project and SonarQube's answer. 401: wrong token. 403 or 404: no Browse permission, or the project key does not exist. 5xx: SonarQube failed. | Fix the token or the permission. The next sync clears the message. |
| The same, ending in "the request failed or the answer was unreadable; see the server log" | SonarQube could not be reached: DNS, firewall, certificate, a 10-second timeout, or a redirect to another host or scheme. | Read the warning `SonarQube sync finished with failures`. Configure the final address, not one that redirects. |
| "Listing the services failed." | A database error. | Read the log. |
| Log: `the SonarQube token is sent without TLS; use an https:// SonarQube URL` | The URL starts with `http://`. | Use `https` unless the network is fully trusted. |

### Webhook answers

SonarQube's own delivery log shows these. A timeout or connection error there
means SonarQube cannot reach Scanopsis, or blocks private addresses.

| Answer | Cause | Fix |
|---|---|---|
| 202, no body | Accepted (also for a repeated delivery). | None. |
| 503 `sonar_not_configured` | URL, token or webhook secret missing. | Set all three. |
| 401 `invalid_signature` | The secret differs, the `X-Sonar-Webhook-HMAC-SHA256` header is missing, or a proxy changed the body. | Use the same secret in both places. Do not rewrite the body. |
| 400 `invalid_payload` | The body is not a SonarQube webhook. | Check the webhook URL. |
| 413 `payload_too_large` | Over 1 MiB, from too many `sonar.analysis.*` properties. | Send fewer. |
| 403 from the proxy | You [restricted the webhook](deployment.md#add-rate-limits-and-lock-down-the-webhook-optional) and SonarQube calls from another address. | Allow the address the proxy sees for SonarQube. |

### Delivery outcomes

The page shows the outcomes **Pending**, **Linked**, **No service** and
**Failed**; the API calls them `pending`, `linked`, `unlinked` and `failed`.

| Outcome and detail | Cause | Fix |
|---|---|---|
| **Pending** | Waiting. A delivery pending for more than 10 minutes is marked failed by the next sync. | Wait. |
| **Pending**: "The processing queue was full; the next sync will read the analysis." | More than 500 deliveries waited at once. | None; the sync picks it up. |
| **Linked** | Stored. Details such as "The analysis was already stored by a sync." or "The analysis was already stored while this delivery was processed." are for information. | None. |
| **No service**: "No service is linked to SonarQube project "...". ..." | No service has that key. | Set the key on the service, or pass `-Dsonar.analysis.gitlabProjectId="$CI_PROJECT_ID"` and `-Dsonar.analysis.pipelineId="$CI_PIPELINE_ID"` to the scanner. |
| **No service**: "No service is linked to SonarQube project "..." yet. The analysis is linked when the scan of the same pipeline ..." | The analysis ran before the first Trivy scan of the project. | None; the first scan of that pipeline links it. If that upload declares another key with `sonar_key`, only an analysis of the declared key is linked and this delivery is not. Its detail then says why: `Not linked: the service of GitLab project ... is linked to SonarQube project "...", the key its pipeline declared in its upload.` when an analysis already confirmed the declared key, `Not linked: the service of GitLab project ... was linked to SonarQube project "..." by the analysis of the pipeline of its first scan.` when one of the declared key arrived just as the upload finished, or `The service of GitLab project ... waits for SonarQube project "...", the key its pipeline declared in an upload, so this analysis was not linked to it.` while the declared key waits (next rows). If the upload's `sonar_key` is ignored, the delivery stays as it is: set the key on the service. |
| **No service**: "More than one SonarQube project names GitLab project ..." or "Not linked: the service of GitLab project ... was linked to ..." | The analysis could not be tied to the first scan of the project alone. | Set the right key on the service. |
| **No service**: "Not linked: the service of GitLab project ... is linked to SonarQube project "...". An administrator can change the SonarQube key on the service." | A delivery linked the service while the first scan of the pipeline was linking the analysis that waited for it; this analysis came from another pipeline or named another project. | None, if the link is right. Otherwise change the key on the service. |
| **No service**: "The service named by sonar.analysis.gitlabProjectId is linked to a different SonarQube project, ..." | The service already has another key. | Change the key on the service if the project was renamed. |
| **No service**: "The service of GitLab project ... waits for SonarQube project "...", the key its pipeline declared in an upload, ..." | An upload declared another key (`sonar_key`), which waits for an analysis of its own. The Services page shows it as "Waiting for SonarQube project ...". | None, if the declared key is right. Otherwise correct `SONAR_PROJECT_KEY` in the pipeline, or set the key on the service, or select **Cancel waiting key** in its **Edit** dialog on the Services page. |
| **No service**: "Not linked: the service of GitLab project ... is linked to SonarQube project "...", the key its pipeline declared in its upload. ..." | The declared key is set, and this analysis is of another project. | None, if the link is right. Otherwise change the key on the service. |
| **Linked**: "Linked when an upload of the service's pipeline declared this SonarQube project key; ..." | The analysis arrived first; the upload's `sonar_key` then set its key. | None. |
| **No service**: "The service named by sonar.analysis.gitlabProjectId cannot be linked to SonarQube project "..." because the service or the key is already linked, or the service's pipeline declared another key in an upload." | Another service, maybe an archived one, has this key, or the service waits for another key its pipeline declared, or the service got another key while the delivery was processed. Two deliveries of the same project that link the service at the same moment both end **Linked**. | Open the service on the Services page: a waiting key shows as "Waiting for SonarQube project ...". Free the key on the other service, correct `SONAR_PROJECT_KEY`, or set the key on the service, which cancels a waiting key; **Cancel waiting key** in the service's **Edit** dialog cancels it without setting one. |
| **Failed**: "The analysis task ended with status "..."; nothing was stored." | The analysis failed in SonarQube. | Fix the analysis. |
| **Failed**: "Reading measures failed: SonarQube answered 403 on api/measures/component. The next sync will retry." | Token or permission, as on the card. | Fix the token or the permission. |
| **Failed**: "... failed; see the server log." | A database error. | Read the log. |
| **Failed**: "Processing was interrupted. Redeliver the webhook from SonarQube to process it again; ..." | The server stopped while processing. | Redeliver in SonarQube. Projects linked by key need nothing. |

You can redeliver a failed delivery from SonarQube: Scanopsis accepts it again
for the same project, at least a minute after the last try, up to five times.

## Settings page

| What you see | Cause | Fix |
|---|---|---|
| "Enter this value again when you change the URL, so the stored one is never sent to a new address." | You changed the GitLab or SonarQube URL without entering the secret sent there. | Enter the secret again in the same save. |
| "Required when other GitLab sign-in settings are set.", "Must be at least 5m.", "Local sign-in can be turned off only while GitLab sign-in is on and fully configured." and similar | A rule that spans several settings, see the [configuration guide](configuration.md). | Fix the field the message sits next to. Nothing is saved until every field is valid. |
| "GitLab sign-in can be turned off only while local sign-in is on." | Local accounts and GitLab sign-in cannot both be off. | Leave **GitLab accounts** on, or turn **Local accounts** on in the same save. |
| "No administrator could sign in afterwards. Make a local account an administrator first." | The save turns GitLab sign-in off, with the switch or by clearing the GitLab URL, Application ID or secret, and no enabled administrator has a local account. | On the **Users** page, make a local account an admin, or enable a disabled one, then save again. |
| "No administrator could sign in afterwards. Make a GitLab user an administrator first." | The save turns local sign-in off, and no enabled administrator signs in with GitLab. | On the **Users** page, make a GitLab user an admin, or enable a disabled one, then save again. |
| "Not active yet: fill in the GitLab URL, Application ID and Application secret in the GitLab section." | **GitLab accounts** is on, but GitLab sign-in is not set up, so nobody can use it yet. | Fill in the three values in the section **GitLab** and save, see the [GitLab sign-in guide](integrations/gitlab-sso.md). |

## Web interface

| What you see | Cause | Fix |
|---|---|---|
| "No services yet" | No upload was accepted yet. A service appears with its first accepted upload, or when an administrator adds it. | On **Integrations**, "Last upload" and the rejections show why. See [uploads from CI](#uploads-from-ci). |
| "No services match" | A filter or search hides everything. | Clear it. |
| A service you deleted is back | Its pipeline uploaded again. An upload that was in progress when you deleted the service creates it again too, and stores its scan; a pipeline never fails because of a delete. | [Archive](user-guide.md#what-admins-also-see) the service instead: an archived service refuses uploads. Or remove the upload step from the pipeline. |
| "No scans yet" on a service | An administrator added the service, but no upload came. | Add the upload step to the pipeline. |
| "No scans of main yet" | `main` is the dashboard branch and no upload came from it. Other branches are never shown instead. | Run the pipeline on that branch, or [choose another branch](operations.md#choose-the-dashboard-branch-of-a-service). |
| "Stale" next to "Last scan" | The latest scan is older than 7 days. | Run the pipeline, or archive a retired service. |
| The numbers do not change after a pipeline | The dashboard shows one branch: the chosen dashboard branch, or else the branch of the most recent scan. A report with an older `CreatedAt` never replaces a newer one. | Check the branch named under the service title, and compare the scan time with the report's `CreatedAt`. |
| A count differs from Trivy's output | Scanopsis counts unsuppressed findings only, sums the latest scan of every artifact, and shows secrets separately. | Follow the [accuracy check](verification.md). |
| An artifact is missing | It was not uploaded for this branch, or its image name (without the tag) or folder is not the one you expect. | Check `ArtifactName` in the report. The artifact is the image name without its tag, so two tags of one image are one artifact. To keep two variants apart, see [keep two variants apart](integrations/gitlab-ci.md#keep-two-variants-apart). |
| An image shows its newest tag only, and older tags of it are gone from the totals | One image name is one artifact: the newest scan replaces the older ones, whatever the tag. This is how Scanopsis has worked since 0.4.1. After the upgrade from 0.4.0 or older, the totals dropped to the real values and the older per-tag scans stopped counting. | Nothing to fix. The first [clean-up](operations.md#data-retention) after the upgrade deletes the ones older than the retention period. If the tags are variants you want to keep apart (platforms, environments), pass `artifact=` for each, see [keep two variants apart](integrations/gitlab-ci.md#keep-two-variants-apart); rows already stored cannot be split. |
| "No SonarQube analysis yet" | The project is linked, but no analysis arrived. | Run an analysis and check **Integrations**. |
| "SonarQube already confirmed ..." after **Cancel waiting key** | An analysis confirmed the waiting key, and the service was linked to it, just before the cancel. A cancel never unlinks, so nothing changed. | None, if the key is right. Otherwise clear or change the key in the service's **Edit** dialog. |
| "<service> is already linked to ..." after **Cancel waiting key** | Another key, not the waiting one, was set on the service just before the cancel, for example by another administrator. A cancel never unlinks, so nothing changed. | None, if the key is right. Otherwise clear or change the key in the service's **Edit** dialog. |
| "Not available" for coverage, duplication or a rating | SonarQube did not report that value. Scanopsis never shows 0 for an unknown value. | Check the project in SonarQube, for example that tests produced a coverage report. |
| Old scans are gone | [Data retention](operations.md#data-retention) deleted them. | Raise `retention.days` if you need more history. |
| A link to GitLab is plain text | The link is not `http` or `https`, or the GitLab URL is not set. | Set the GitLab URL. |
| A blank page, or "The web interface is not included in this build." | The binary was built without the web interface. | Build the image with `make image`, see [install the newest version](versions.md#install-the-newest-version). |

## Reverse proxy and TLS

| What you see | Cause | Fix |
|---|---|---|
| The browser warns about the certificate | Self-signed or private-CA certificate, or the name does not match. | Install the CA in the browsers, or use a certificate from a public CA. |
| Every user has the same address in the log, and one shared rate limit | `SCANOPSIS_TRUSTED_PROXIES` is empty. | Set it to the proxy's address, see [check the proxy](deployment.md#check-the-proxy). |
| The log still shows the proxy's address after you set `SCANOPSIS_TRUSTED_PROXIES` | The value is not the address Scanopsis sees, or you did not restart. | Use the `client_ip` of a request through the proxy. Run `docker compose up -d`; the start-up line must show `"trusted_proxies":1` (or your count). |
| No `Strict-Transport-Security` header | The public URL starts with `http://`. | Use `https://`. |
| GitLab says the redirect URI is invalid | The application's redirect URI is not `<public URL>/api/v1/auth/gitlab/callback`. | Fix it in GitLab. |
| CI tokens are refused with "The token audience (aud) does not contain ..." | `aud` in `id_tokens` differs from the public URL. | Use the exact public URL. |
| A blank page or an unstyled sign-in page under a path such as `/scanopsis/` | Sub-paths do not work: the interface loads its files from `/assets/...`. | Serve Scanopsis at the root of its own host name, see [reverse proxy and TLS](deployment.md#reverse-proxy-and-tls). |
| `429` before the application's limit is reached | A proxy rate limit (`limit_req`) counts everyone behind one address together. | Raise the proxy limit or its `burst`. |
| Answers are not compressed | No `gzip` (nginx) or `encode` (Caddy), or the client sends no `Accept-Encoding`. | Add it, see [check the proxy](deployment.md#check-the-proxy). |

## Backups and restores

Open the **Backups** page first: it shows the reason in a notice. The audit
log has the same sentence; the server log has the full error. See
[backup and restore](operations.md#backup-and-restore).

| What you see | Cause | Fix |
|---|---|---|
| `Scanopsis cannot write to the backup folder.` or `The backup folder does not exist.`; **Back up now** is disabled | The folder `backups` is missing, or the user 65532 that runs Scanopsis cannot write to it. | In `deploy/compose`: `sudo install -d -m 700 -o 65532 -g 65532 backups` (or `sudo chown 65532:65532 backups` for an existing folder). Check that the disk has free space and is not read-only. While Scanopsis runs, the page notices the fixed folder within a few seconds. Only if the folder could not be used when Scanopsis started (the page says so) restart it: `docker compose restart scanopsis`. |
| `Not enough free space for a backup: a backup needs about ... and the backup folder has ... free.` or `The backup folder is full.` | The disk of `backups` has less than the estimated size plus 512 MiB. | Delete old backups on the Backups page, or free or add disk space. For a restore, tick **Skip the backup of the current state** only if you accept that the restore cannot be undone. |
| `The backup was made with another secret key and cannot be restored into this installation.` or the list label **Made with another secret key** | The backup belongs to an installation with another `secrets/secret_key`. It cannot be restored into this installation. | Do not change the secret key of a running installation: saved secrets and every two-factor secret would become unreadable, and Scanopsis can stop starting. To use the backup, set up a **new** installation with an empty database, put the secret key the backup was made with into its `secrets/secret_key`, and use **Restore from a backup** on its setup screen, see [restore on a new host](operations.md#restore-on-a-new-host). |
| `scanopsis admin: Scanopsis is still running on this database. Stop it with docker compose stop scanopsis, then try again.` from `admin restore --at-backup-schema` | A Scanopsis server is connected to the database. The command restores only while none is. | In `deploy/compose`: `docker compose stop scanopsis`, then run the command again. See [back up and go back from the command line](operations.md#back-up-and-go-back-from-the-command-line). |
| `The backup was made by a newer version of Scanopsis (...)` | You run an older version than the one that made the file. | Install the newer version first, see [versions](versions.md), then restore. |
| `The backup was not made by this installation's secret key, or it was changed after it was made.` | The signature does not match: the file was changed or damaged after it was made, or it comes from an installation with another secret key. | Download the backup again from its source. Do not change the secret key of this installation for it: a backup from an installation with another key is handled as in the row `The backup was made with another secret key ...`. |
| `The file is not a Scanopsis backup: ...` or `The file is damaged: ...`, also as **Cannot be read** in the list | The upload is not a backup, or it is incomplete. | Upload the original file again. |
| An upload stops halfway | The network dropped. | The page offers **Resume upload**, which continues from the last part the server has. Parts are 8 MiB; a proxy that limits the body to less than that refuses them, see [deployment](deployment.md#reverse-proxy-and-tls). |
| A restore is refused with `Table ... belongs to role ..., not to ...: the database user in secrets/database_url must own all Scanopsis tables.` | With your own PostgreSQL, a Scanopsis table has another owner than the user in `secrets/database_url`. A group role the user belongs to is not enough. | Make that user the owner of every Scanopsis table, see [use an existing PostgreSQL](deployment.md#use-an-existing-postgresql). |
| A restore is refused with `Another database object depends on Scanopsis table ... (...); remove it or restore into a database used only by Scanopsis.` | Something else in the database, such as a view or foreign key of another application, uses a Scanopsis table. | Remove it, or restore into a database used only by Scanopsis. |
| After a restore the page says `The backup was restored, but Scanopsis must restart to finish.` | The data was restored, but a step after it failed. The server stays in restore mode and answers `503 restoring`. | `docker compose restart scanopsis`, then sign in. |
| After a restore the page says `The restore may have finished, but Scanopsis must restart to finish.` | PostgreSQL did not confirm the end of the restore, for example because the connection broke, so Scanopsis cannot tell whether it was saved. The server stays in restore mode and answers `503 restoring`. | `docker compose restart scanopsis`, then sign in. If the accounts of the backup do not work, the restore was not saved: sign in with an account from before and restore again. |
| `The restore failed and nothing was changed. Admins see the reason on the Backups page.` | A step before the commit failed; the database is as it was. | An administrator signs in and reads the reason on the **Backups** page (it is also in the server log, `docker compose logs scanopsis`), fixes it and tries again. |
| Many scans disappeared the day after a restore | The backup was old, and the daily clean-up removed scans older than the retention period. | Raise the retention period on the Settings page right after a restore, before the next daily clean-up. If the clean-up already ran, restore the same backup again and raise the period at once. |
| A backup or restore did not finish: `Something unexpected stopped the job. The server log has the details.` | An error of the database or the file system that has no plain explanation. | Read the server log, `docker compose logs scanopsis` in `deploy/compose`: the lines `backup failed` or `restore failed` hold the full error. |
| A scheduled backup failed (banner) | One of the reasons above, most often the folder or the disk. | Fix it; the next scheduled run tries again, or select **Back up now**. The banner shows only while the schedule is on. Select **Dismiss** to hide it until the next scheduled run; a later failure shows it again. |
| A backup is listed as **Made by a newer version of Scanopsis** | A newer version made the file; this version cannot read or restore it. | Install that version or a later one, see [versions](versions.md), then restore it. |
| `Two uploads are already in progress` | Two uploads are open, for example ones whose browser tab was closed during the upload. | Select **Cancel upload** next to one under **Unfinished uploads** on the Backups page. An upload that receives nothing for 10 minutes also makes room for a new one; the message says when. |
| `This upload was cancelled elsewhere, for example in another tab or under Unfinished uploads.` | Someone selected **Cancel upload** for it, in another tab or under **Unfinished uploads** on the Backups page. With the dialog closed, nothing is shown. | Upload the file again if it is still needed. |
| `Scanopsis restarted while the file was being checked. Upload it again.` | Scanopsis restarted while it checked an uploaded file; it keeps uploads in memory, so it forgot this one. | Upload the file again. |
| The check of an uploaded file, or **Checking the backup…** before a restore, takes long | Scanopsis reads the whole file, one file at a time; the check of an upload goes before a preview. A large backup takes several minutes. | Wait; the page asks for the result by itself. Once the whole file was sent, you can also select **Close and keep checking** or leave the page: the check goes on, and the backup appears in the list when it passes. On the setup screen, reload the page in the same browser tab and enter the setup token to follow the check. Only **Cancel upload** stops it. |

## Upgrade command

`scripts/upgrade.sh` (see [upgrade with one command](versions.md#upgrade-with-one-command))
stops with a line that starts with `scanopsis upgrade:`, followed by the fix.
Unless the row says otherwise, it changed nothing. It exits with 1, or with 2
for wrong arguments.

| Message | Cause | Fix |
|---|---|---|
| `Give the version as three numbers, for example 0.6.0.` | No version, or one such as `0.6`, `v0.6.0` or `latest`. | `./scripts/upgrade.sh 0.7.1`. |
| `Unknown option ...` | An option other than `--yes` or `--help`. | Run `./scripts/upgrade.sh --help`. |
| `SCANOPSIS_UPGRADE_TIMEOUT must be a whole number of seconds from 1, without leading zeros, got "..."` or `... must be at most 9999999 seconds ...` | The variable is not a plain number of seconds, for example `0900` or `15m`. | Give seconds, for example `3600`. |
| `Run this command in the root folder of your Scanopsis clone, the folder that holds go.mod and deploy/compose.` | It was started in another folder, such as `deploy/compose`. | `cd` to the root folder of the clone and run it again. |
| `deploy/compose/.env is missing.` | The installation does not run with Docker Compose in `deploy/compose` of this clone. | The command upgrades Compose installations only. Otherwise [upgrade by hand](versions.md#upgrade-by-hand). |
| `deploy/compose/.env is not writable for you.` | It runs as a user who cannot change `.env`. | Run it as the user who manages the installation. |
| `deploy/compose/.env has no SCANOPSIS_IMAGE line.` or `SCANOPSIS_IMAGE in deploy/compose/.env is not an image name: ...` | `.env` does not name the image that runs. | Set `SCANOPSIS_IMAGE` to the image that runs now, such as `scanopsis:v0.5.0`. |
| `Your clone has local changes to files that a version switch replaces: ...` | A file that git tracks, such as `deploy/compose/compose.yaml`, was changed. The switch would refuse or replace it, and the image would be built as a changed version. | Keep a copy and undo the change, as the message shows (`git restore <file>`). Carry a Compose change over into `compose.override.yaml`, which no version replaces. |
| `docker compose does not work here.` | Docker or its Compose plugin is missing, or this user cannot reach the Docker daemon. | Run it as a user who can run `docker compose` for the installation. |
| `Scanopsis is not running (its container is ...).` | The container is stopped. | In `deploy/compose`: `docker compose up -d`, then wait until `docker compose ps` shows it `(healthy)`. If the message adds that an upgrade did not finish, run `./scripts/upgrade.sh rollback` instead. |
| `Scanopsis runs but does not answer its health check.` | It is still starting, or something is wrong. | Wait a minute and try again. Otherwise `docker compose logs scanopsis` shows why; the upgrade starts with a backup of a working installation. |
| `Could not read the version of the running Scanopsis.` | `docker compose exec scanopsis /scanopsis -version` failed. | Run that command in `deploy/compose` and fix what it prints. |
| `Scanopsis runs a development build (...), not a published version.` | The image was built from `main` or from a changed clone. | [Upgrade by hand](versions.md#upgrade-by-hand). |
| `Scanopsis ... runs here. This command upgrades from 0.5.0 or later.` | An older version runs. | [Upgrade by hand](versions.md#upgrade-by-hand) to 0.5.0 first. |
| `Scanopsis 0.6.0 is already running.` | That version already runs. | Nothing to do. |
| `Scanopsis ... is older than the running ...` | The command only upgrades. | To undo the last upgrade with the command, run `./scripts/upgrade.sh rollback`. |
| `deploy/compose/.env already names scanopsis:v0.6.0, but Scanopsis 0.5.0 runs.` | `.env` was changed without a restart. | Set `SCANOPSIS_IMAGE` back to the image that runs now; `docker inspect scanopsis --format '{{.Config.Image}}'` prints it. |
| `The image in deploy/compose/.env, ..., is not on this host, so there would be no way back.` | The old image was removed, for example by `docker image prune -a`. | Build it again, as step 1 of [roll back to the previous version](versions.md#roll-back-to-the-previous-version) shows, then run the command again. |
| `An earlier upgrade to ... did not finish (deploy/compose/.upgrade-state).` | An upgrade with the command was interrupted, or left as it was after `n`. | `./scripts/upgrade.sh rollback`, then upgrade again. |
| `Could not fetch version ... from origin.` | The version does not exist, the host cannot reach GitHub, or `origin` points elsewhere. | Check the version on the [Branches page](https://github.com/siyamsarker/scanopsis/branches), the network, and `git remote -v`. |
| `Version ... has no upgrade command.` | The version is older than 0.6.0. | [Upgrade by hand](versions.md#upgrade-by-hand). |
| `Stopped. Nothing was changed.` | You answered no. | Run the command again when you are ready. |
| `Could not switch the clone to release/....` | git refused the switch; its message is printed above, for example an untracked file that the new version adds. | Move the file aside and run the command again. |
| `The branch release/... in this clone is not at the tag v....` | The local version branch holds other commits. | `git branch -D release/<version>`, then run the command again. |
| `The image scanopsis:v... did not build.` | The build failed, for example for lack of disk space or network. The clone is switched back. | Read the build output above, fix the cause, run the command again. |
| `The backup before the upgrade failed.` | The backup folder is full or not writable, another backup or restore runs (`a backup or restore is already running on this database`), the database is down, or the new Compose files do not load (a required setting is missing from `.env`: `required variable ... is missing a value`). The clone is switched back. | Fix the cause, see [backups and restores](#backups-and-restores), then run the command again. |
| `Could not write deploy/compose/.upgrade-state.` or `Could not set SCANOPSIS_IMAGE=... in deploy/compose/.env.` | The folder or `.env` cannot be written, or the disk is full. The clone is switched back. | Fix the permissions or free space, then run the command again. |
| `The Compose files of 0.6.0 do not load here (the Compose error is above), so 0.6.0 never started and 0.5.0 was not stopped.` | `docker compose` cannot read the Compose files of the new version: most often a new required setting is missing from `.env` (the error above says `required variable ... is missing a value`), or this host's Docker Compose is too old for the new files. The old version keeps running; `.env` and the clone are back on it. | Add the setting to `deploy/compose/.env` (compare with `git diff HEAD v0.7.1 -- deploy/compose`), or update Docker Compose, then run the command again. |
| `Could not put deploy/compose/.env and the clone back on ....` | After Compose could not load the new files, `.env` or the clone could not be changed back. | Do what the message says: set `SCANOPSIS_IMAGE` and switch the clone as it names. |
| `docker compose cannot load the files of 0.6.0 now (the error is above).` | During the way back or `rollback`, after the new version may have started, Compose stopped loading its files, for example because `.env` was changed meanwhile, or a required setting was set only in the shell that ran the upgrade. Nothing was changed by the way back; the state file is kept, so the backup can still be restored. | Fix the error in `deploy/compose/.env`, for example add the setting it names, then run `./scripts/upgrade.sh rollback`. |
| `Scanopsis 0.6.0 did not start: its container is restarting.` (or `exited`, `it did not answer within 15 minutes.`, `it reports ... instead of v0.6.0.`, `docker compose up -d failed.`) | The new version refused to start; the log lines printed with it say why, often a setting in `.env` (see [configuration errors](#configuration-errors)). Or its database changes took longer than the wait. | The command goes back, at once without a terminal or `--yes`, otherwise when you answer yes. Fix the cause, then upgrade again; for long database changes set `SCANOPSIS_UPGRADE_TIMEOUT`, see [upgrade with one command](versions.md#upgrade-with-one-command). |
| `Scanopsis 0.6.0 is left as it is.` | You answered no to `Go back to 0.5.0 now?`. The new version, its image and `.env` stay. | Look at the log. Go back with `./scripts/upgrade.sh rollback`, or fix the cause and run `docker compose up -d`. |
| `Could not stop Scanopsis.` | `docker compose stop scanopsis` failed during the way back. | Stop it yourself in `deploy/compose`, then run `./scripts/upgrade.sh rollback`. |
| `The way back stopped: the backup ... could not be restored.` | The restore failed; its message is printed above, for example `a backup or restore is already running on this database`. Scanopsis is stopped; `.env` and the clone are still on the new version. | Fix the cause (see [backups and restores](#backups-and-restores)), then run `./scripts/upgrade.sh rollback`. |
| `Could not set SCANOPSIS_IMAGE=... in deploy/compose/.env.` during the way back | `.env` cannot be written. The data is restored; Scanopsis is stopped. | Fix the permissions, then run `./scripts/upgrade.sh rollback`. |
| `Could not switch the clone back to ....` | git refused the switch. The data is restored, and `.env` names the old image. | `git switch release/<old version>`, then `docker compose up -d` in `deploy/compose`. |
| `Scanopsis ... did not start after the way back: ...` | The old version does not start on the restored data. The data, `.env` and the clone are back on the old version. | Read the log lines printed with it, or `docker compose logs scanopsis`, and [open an issue](https://github.com/siyamsarker/scanopsis/issues). |
| `There is no upgrade to go back from: deploy/compose/.upgrade-state does not exist.` | No upgrade with the command, or its way back already finished. | Go back by hand, see [roll back to the previous version](versions.md#roll-back-to-the-previous-version). |
| `deploy/compose/.upgrade-state is incomplete or damaged.` | The file was changed by hand. | Go back by hand, then delete the file. |
| `The image ... is not on this host any more, so there is no way back.` | The old image was removed after the upgrade. | Build it again, as step 1 of [roll back to the previous version](versions.md#roll-back-to-the-previous-version) shows, then run `./scripts/upgrade.sh rollback` again. |
| `The image ... is not on this host any more; the way back restores the backup with it.` | The new image was removed; `rollback` restores the backup with it. | In the clone, on the new version's branch, `make image IMAGE=scanopsis:v<new version>`, then run `./scripts/upgrade.sh rollback` again. |
| `The running Scanopsis reports ..., not ... from the last upgrade (deploy/compose/.upgrade-state).` | The version was changed by hand after the upgrade. | Go back by hand, then delete the file. |
| `The backup of the current data failed.` | The backup that `rollback` makes first failed, for the reasons of `The backup before the upgrade failed.`, or because the database is stopped. Without a terminal or with `--yes` it stops here; with a terminal it asks whether to go back anyway, without a copy of the changes since the upgrade (default no). | Fix the cause (a stopped bundled database: `docker compose up -d db`), then run `./scripts/upgrade.sh rollback` again. |
| `The clone has no tag v..., the version that runs, so a way back would not know where to put the clone.` | The tag of the running version is missing in the clone, for example in a clone made without tags. | `git fetch --depth 1 origin tag v<running version>`, then run the command again. |
| A line that starts with `Interrupted` | Ctrl-C, a closed terminal or a stop signal. | Follow the line after it. Once the new version was being started, `./scripts/upgrade.sh rollback` goes back. |

The lines just above the message name the cause. Two examples from real runs
of the upgrade from 0.5.0 to 0.6.0 (shortened; the names on your host differ).
A `.env` line that 0.6.0 refuses, `SCANOPSIS_UPDATE_CHECK_ENABLED=never`, shows
in the log of the new version:

```text
scanopsis upgrade: Scanopsis 0.6.0 did not start: its container is restarting.

The last lines of the Scanopsis log:
configuration error:
SCANOPSIS_UPDATE_CHECK_ENABLED must be true or false, got "never"

Go back to 0.5.0 now? [Y/n]
```

Fix the line as [configuration errors](#configuration-errors) describes, then
upgrade again. [Upgrade with one command](versions.md#upgrade-with-one-command)
shows the rest of this output, the way back.

A backup folder that Scanopsis cannot write to stops the upgrade before
anything changes, here in the same upgrade from 0.5.0 to 0.6.0:

```text
Backing up the database with scanopsis:v0.6.0 while 0.5.0 still runs.
scanopsis admin: Scanopsis cannot write to the backup folder. Make it writable for the user the server runs as (uid 65532 in the container image), and check that the disk has free space and is not read-only. (the backup folder cannot be used: /var/lib/scanopsis/backups: open /var/lib/scanopsis/backups/.write-test-905246292: permission denied)
scanopsis upgrade: The backup before the upgrade failed.
The output above shows why. Nothing was changed: the clone is back on 0.5.0 and Scanopsis 0.5.0 still runs.
```

Fix the folder as [backups and restores](#backups-and-restores) describes,
then run the command again.

## Containers and the host

| What you see | Cause | Fix |
|---|---|---|
| `docker compose` warns about `orphan containers` after you moved to your own database | The old `db` container still exists. | `docker compose up -d --remove-orphans`. |
| `docker inspect "$(docker compose ps -q scanopsis)" --format '{{.State.OOMKilled}}'` prints `true` | The container ran out of memory. | Raise `mem_limit` and keep `GOMEMLIMIT` about 20% below it, see [check the memory and process limits](deployment.md#check-the-memory-and-process-limits). |
| Log times are in UTC | The container runs in UTC. | Set `TZ`, see [show local time in the log](deployment.md#show-local-time-in-the-log). |
| Compose says `no configuration file provided: not found` | You are not in `deploy/compose`. | `cd deploy/compose`. |

## Still stuck?

Collect the log (`docker compose logs --since 30m scanopsis`), the output of
`curl -s <public URL>/api/v1/version` and the steps that lead to the problem.
Remove tokens and addresses you do not want to share, then
[open an issue](https://github.com/siyamsarker/scanopsis/issues). For a
security problem, follow the [security policy](../SECURITY.md) instead.

---

[Back to the README](../README.md) · [All guides](../README.md#documentation) · Found a mistake? [Open an issue](https://github.com/siyamsarker/scanopsis/issues)
