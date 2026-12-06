# Versions and upgrades

Which version to install, and how to upgrade or roll back.

**Audience:** Everyone · **Back to:** [README](../README.md) · [All guides](../README.md#documentation)

---

## The short version

Install **0.7.2**, the newest version. It is on the branch `release/0.7.2`
with the tag `v0.7.2`. Scanopsis publishes no container image, so you build
it yourself from that branch, as [install the newest version](#install-the-newest-version)
shows.

| Do | Do not |
| --- | --- |
| Deploy the newest version branch, `release/0.7.2`. | Deploy from `main`. It is development code and can be broken at any time. |
| Upgrade as soon as a newer version is published. Only the newest version receives fixes. | Install an older version, or stay on one. |
| Back up the database and the secret key before every upgrade. | Upgrade without a backup. Some versions change the database, and that cannot be undone. |
| Tag your image with the version: `scanopsis:v0.7.2`. | Reuse one image name for different versions; you lose the way back. |

A version branch never changes once it is published. Fixes go into the next
version.

> **Older versions:** the branches `release/0.1.0`, `release/0.2.0`,
> `release/0.3.0`, `release/0.4.0`, `release/0.4.1`, `release/0.4.2`,
> `release/0.4.3`, `release/0.5.0`, `release/0.6.0`, `release/0.7.0` and
> `release/0.7.1` stay on GitHub only as a record. They receive no fixes,
> including security fixes, and are not meant for new installations. If you
> run one, [upgrade to 0.7.2](#upgrade-to-the-newest-version); you can go
> straight there from any older version.

Versions before 1.0.0 are early versions: compare the numbers with your own
Trivy and SonarQube results before you rely on them. The
[accuracy check](verification.md) shows how.

## Find the newest version

These guides show the newest version at the time they were written. If you
read them on a version branch, a newer version may exist since. Open the
[Branches page](https://github.com/siyamsarker/scanopsis/branches) on GitHub
and look for the highest `release/` number, or run:

```sh
git ls-remote --heads https://github.com/siyamsarker/scanopsis.git 'release/*'
```

Compare the numbers one part at a time: 1.10.0 is newer than 1.9.0.

## Install the newest version

Do this for a new installation.

1. Get the version and check it:

   ```sh
   git clone --branch release/0.7.2 --depth 1 https://github.com/siyamsarker/scanopsis.git
   cd scanopsis
   git describe --tags --always --dirty
   ```

   The last command prints `v0.7.2`. If it prints a commit hash, run
   `git fetch --depth 1 origin tag v0.7.2` and try again.

2. Build the image:

   ```sh
   make image IMAGE=scanopsis:v0.7.2
   ```

3. Continue with [step 2 of the getting started guide](getting-started.md#step-2-create-the-secrets).
   `deploy/compose/.env.example` already names the image `scanopsis:v0.7.2`.

## Check the running version

```sh
curl -s http://127.0.0.1:8080/api/v1/version
```

It prints the version the image was built from. The line looks like this
(an example: the commit and the Go version on your build differ):

```text
{"version":"v0.7.2","commit":"<commit>","go":"<go version>"}
```

`version` must be `v0.7.2`.

If `version` is not the one you expect, the container runs another image.
Build the image again from the version branch.

## Upgrade to the newest version

**When:** a newer version is published. **Takes:** about 10 minutes, plus
the backup.

You can upgrade from any older version straight to 0.7.2; you do not need to
install the versions in between. The newest version applies every database
change it finds missing.

| You run | Database change | Read first |
| --- | --- | --- |
| 0.7.1 | No | [From 0.7.1](#from-071) |
| 0.7.0 | No | [From 0.7.0](#from-070) |
| 0.6.0 | No | [From 0.6.0](#from-060) |
| 0.5.0 | No | [From 0.5.0](#from-050) |
| 0.4.3 | Yes: the three small migrations of 0.5.0, applied when 0.7.2 starts | [From 0.4.3](#from-043) |
| 0.4.2 | Yes: the same three | [From 0.4.2](#from-042) |
| 0.4.1 | Yes: five small migrations, the two of 0.4.2 and the three of 0.5.0 | [From 0.4.1](#from-041) |
| 0.4.0 | Yes: seven migrations, the two of 0.4.1, the two of 0.4.2 and the three of 0.5.0 | [From 0.4.0](#from-040) |
| 0.3.0 | Yes: the same seven | [From 0.3.0](#from-030) |
| 0.2.0 | Yes: the same seven | [From 0.2.0](#from-020) |
| 0.1.0 | Yes: all the changes since 0.1.0, applied when 0.7.2 starts | [From 0.1.0](#from-010) |

### Upgrade with one command

Use this for an installation that runs 0.5.0 or later with Docker Compose in
`deploy/compose`, with the bundled database or with
[an existing PostgreSQL](deployment.md#use-an-existing-postgresql). First read
[before you upgrade](#before-you-upgrade) for the version you run. Then, as
the user who manages the installation, run this in the root folder of your
clone, the folder that holds `go.mod`:

```sh
./scripts/upgrade.sh 0.7.2
```

A clone of 0.5.0 has no `scripts/upgrade.sh` yet. Use the
[first upgrade from 0.5.0](#first-upgrade-from-050) command once instead.

The command does the upgrade in these steps:

1. It checks the installation: the folder is the root of the clone,
   `deploy/compose/.env` exists, Scanopsis runs and answers its health check,
   the version you give is newer than the one that runs, the files git tracks
   have no local changes, and the image named in `.env` is on the host. If
   something is not right, it stops with the reason and the fix, and changes
   nothing. The [troubleshooting guide](troubleshooting.md#upgrade-command)
   lists every message.
2. It fetches `release/0.7.2` and the tag `v0.7.2`, and hands over to the
   upgrade command of 0.7.2, so the steps of the new version run.
3. It shows the changes to the Compose files, with a link to the notes for
   the version you run, and asks `Upgrade to 0.7.2 now?`. If the changes need
   a new setting in `.env`, answer `n`, add it, and run the command again.
   If you miss one that the new Compose files require, the backup in step 5
   fails, because it already runs with the new Compose files; the command
   then switches the clone back and the old version keeps running.
4. It switches the clone to `release/0.7.2` and builds the image
   `scanopsis:v0.7.2`, as [install the newest version](#install-the-newest-version)
   does. Scanopsis keeps running.
5. It backs up the database with the new image while the old version still
   runs. The backup is an ordinary one in `deploy/compose/backups`, listed on
   the Backups page with the note `before the upgrade to 0.7.2`. If the build
   or the backup fails, the command switches the clone back and stops; the
   old version keeps running.
6. It writes what the way back needs (the old image, the commit of the old
   version and the backup) to `deploy/compose/.upgrade-state`, keeps a copy
   of `.env` as `deploy/compose/.env.before-upgrade`, sets
   `SCANOPSIS_IMAGE=scanopsis:v0.7.2` in `.env` and runs
   `docker compose up -d`.
7. It waits until the new version answers and prints the
   `applying migration` and `applied migration` log lines as the database
   changes. It waits up to 15 minutes, because the changes of some versions
   take a while on a large database; only a container that stops or keeps
   restarting ends the wait sooner. To wait longer, set
   `SCANOPSIS_UPGRADE_TIMEOUT` to a number of seconds before the command, for
   example `SCANOPSIS_UPGRADE_TIMEOUT=3600 ./scripts/upgrade.sh 0.7.2`.
8. It checks that the new version reports `v0.7.2`, then prints that it runs,
   the name of the backup and how to go back.

**Takes:** a few minutes for the build, plus the backup and the database
changes. The old image stays on the host as the way back. `.env`, the secrets,
the data and the files git does not track, such as `compose.override.yaml`,
stay as they are.

This is what an upgrade from 0.5.0 to 0.6.0 printed, in a real run (the
backup name and the times on your host differ); an upgrade to 0.7.2 goes
through the same steps. The changes to the Compose files,
the build output and the progress lines of Docker Compose are left out. 0.6.0
changed nothing in the database, so no migration lines show:

```text
Fetching version 0.6.0 from origin.
Scanopsis 0.5.0 runs here. Upgrading to 0.6.0.

Changes to the Compose files from 0.5.0 to 0.6.0 (lines with + are new):

Add the new settings you need to deploy/compose/.env; .env, the secrets and the data stay as they are.
Read what changes from 0.5.0 first: https://github.com/siyamsarker/scanopsis/blob/release/0.6.0/docs/versions.md#from-050

Upgrade to 0.6.0 now? Scanopsis 0.5.0 keeps running while the image builds and the backup is made. [y/N] y
Switching the clone to release/0.6.0.
Building the image scanopsis:v0.6.0. This takes a few minutes.
Backing up the database with scanopsis:v0.6.0 while 0.5.0 still runs.
Backup written: scanopsis-backup-20261201T093243Z-manual-3p2k4y.tar.gz (in deploy/compose/backups, also listed on the Backups page).
Starting Scanopsis 0.6.0.
Waiting for Scanopsis 0.6.0 to answer, for up to 15 minutes. Database changes run first; their log lines show here.

Scanopsis 0.6.0 runs.
The clone is on release/0.6.0 and deploy/compose/.env names scanopsis:v0.6.0.
The backup from before the upgrade is scanopsis-backup-20261201T093243Z-manual-3p2k4y.tar.gz in deploy/compose/backups.
The image scanopsis:v0.5.0 stays on this host as the way back. To go back to 0.5.0 with that backup, run:
  scripts/upgrade.sh rollback
```

If the new version does not start or reports another version, the command
prints the reason and the last lines of the log, and asks
`Go back to 0.5.0 now? [Y/n]`. Yes, also just Enter, goes back: it stops
Scanopsis, restores the backup of step 5 at the database schema of the old
version (with `admin restore --at-backup-schema`, see
[operations](operations.md#back-up-and-go-back-from-the-command-line)), sets
the old image in `.env`, switches the clone back, starts the old version and
checks that it answers. Changes made in the moment between the backup and
the switch are not in the backup. `n` leaves the new version as it is, so that
you can look at it; go back later with `./scripts/upgrade.sh rollback`.

For example, a line in `.env` that the new version refuses stops it at start.
In this real run, `.env` held `SCANOPSIS_UPDATE_CHECK_ENABLED=never`, which
0.5.0 ignores and 0.6.0 refuses. After `Starting Scanopsis 0.6.0.` the output
went on like this (the names and times on your host differ):

```text
Waiting for Scanopsis 0.6.0 to answer, for up to 15 minutes. Database changes run first; their log lines show here.
scanopsis upgrade: Scanopsis 0.6.0 did not start: its container is restarting.

The last lines of the Scanopsis log:
configuration error:
SCANOPSIS_UPDATE_CHECK_ENABLED must be true or false, got "never"
configuration error:
SCANOPSIS_UPDATE_CHECK_ENABLED must be true or false, got "never"
configuration error:
SCANOPSIS_UPDATE_CHECK_ENABLED must be true or false, got "never"

Go back to 0.5.0 now? [Y/n] y
Stopping Scanopsis.
Restoring scanopsis-backup-20261201T093421Z-manual-mqk3q4.tar.gz at the database schema of 0.5.0.
Restored scanopsis-backup-20261201T093421Z-manual-mqk3q4.tar.gz (database schema 17).
Starting Scanopsis 0.5.0.
Waiting for Scanopsis 0.5.0 to answer, for up to 15 minutes. Database changes run first; their log lines show here.

Scanopsis 0.5.0 runs again, with the data of the backup from 2026-12-01 09:34 UTC.
Please tell us what went wrong: https://github.com/siyamsarker/scanopsis/issues
```

The log lines name the cause. Correct the line in `.env`, here to `false` or
`true`, and run the upgrade again.

Without anyone to answer, the command asks nothing and goes back at once when
the new version does not start. That is the case with `--yes`, and whenever no
terminal is attached, for example in a cron job:

```sh
./scripts/upgrade.sh --yes 0.7.2
```

The command exits with 0 when the new version runs, with 1 when it stopped or
went back, and with 2 when the arguments are wrong. `rollback` exits with 0
once the old version runs again.

#### Go back after an upgrade

```sh
./scripts/upgrade.sh rollback
```

This goes back to the version that ran before the last upgrade with the
command. It first backs up the current data with the note
`before going back to 0.5.0`, whether the new version runs or not, so the
scans since the upgrade are kept in a file. If that backup fails, for example
because the database is stopped, it stops without changing anything; with a
terminal it first asks whether to go back anyway, without that copy (the
answer defaults to no). Then it names the time of the backup it goes back to, asks, and goes
back as described above. The question defaults to no, so type `y`. A real run
(the names and times on your host differ; the progress lines of Docker
Compose are left out):

```text
Backing up the current data first, so that nothing since the upgrade is lost.
Backup written: scanopsis-backup-20261201T093317Z-manual-s6gc0x.tar.gz (in deploy/compose/backups).

This goes back to Scanopsis 0.5.0 with the backup from 2026-12-01 09:32 UTC (scanopsis-backup-20261201T093243Z-manual-3p2k4y.tar.gz), made before the upgrade to 0.6.0.
Scans and changes since then are not in it; they stay in the backup scanopsis-backup-20261201T093317Z-manual-s6gc0x.tar.gz.
Go back to 0.5.0 now? [y/N] y
Stopping Scanopsis.
Restoring scanopsis-backup-20261201T093243Z-manual-3p2k4y.tar.gz at the database schema of 0.5.0.
Restored scanopsis-backup-20261201T093243Z-manual-3p2k4y.tar.gz (database schema 17).
Starting Scanopsis 0.5.0.
Waiting for Scanopsis 0.5.0 to answer, for up to 15 minutes. Database changes run first; their log lines show here.

Scanopsis 0.5.0 runs again, with the data of the backup from 2026-12-01 09:32 UTC.
Please tell us what went wrong: https://github.com/siyamsarker/scanopsis/issues
```

The Backups page of 0.5.0 lists both backups too, without their notes,
because 0.5.0 shows no notes.

Use the command also when an upgrade was interrupted, for example by a closed
terminal: it finishes the way back. If the old version still runs, because
the upgrade stopped before the new version started, it restores nothing and
only puts `.env` and the clone back on the old version. A rollback is a way
out of an emergency, see
[roll back to the previous version](#roll-back-to-the-previous-version).

### First upgrade from 0.5.0

0.5.0 has no upgrade command. Run this once, in the root folder of the clone;
it copies the command of 0.7.2 into a temporary file, runs it with the steps
above, and removes the file:

```sh
git fetch --depth 1 origin tag v0.7.2 && f=$(mktemp) && git show v0.7.2:scripts/upgrade.sh > "$f" && sh "$f" 0.7.2; rm -f "$f"
```

From then on, the clone has `scripts/upgrade.sh`. A `rollback` to 0.5.0 puts
the clone back on 0.5.0, which has no `scripts/upgrade.sh`; for the next
upgrade, run this command again.

### Upgrade by hand

Use these steps when Scanopsis runs with `docker run` or Podman (see
[run without Compose](deployment.md#run-without-compose)), or runs a version
before 0.5.0. They also explain what the upgrade command does.

1. Read [before you upgrade](#before-you-upgrade) for the version you run.

2. Back up the database and the secret key, as the
   [operations guide](operations.md) describes under "Back up with pg_dump
   instead" (the Backups page exists only from 0.4.0). If you run 0.4.0 or
   later, use **Back up now** on the Backups page; it backs up the database,
   so also copy `deploy/compose/secrets/secret_key` to a password manager or
   vault, not next to the backups. An upgrade from 0.4.3 or older changes the
   database, so do not skip this.

3. Get 0.7.2 in your existing clone, and compare its Compose files with the
   ones you run before you switch, because the switch replaces them:

   ```sh
   git fetch --depth 1 origin release/0.7.2:release/0.7.2 tag v0.7.2
   git diff HEAD v0.7.2 -- deploy/compose
   git status --short deploy/compose
   ```

   The diff shows what changes in `compose.yaml` and `.env.example`: lines
   with `+` are new. Note each new setting for your `.env`. Your `.env`,
   secrets and data are not tracked by git, so the switch leaves them alone.
   `git status` lists the tracked files you changed yourself, marked `M`, and
   files git does not track, marked `??` (such as `compose.override.yaml`, a
   `Caddyfile` or a dump); the switch leaves the `??` files alone. If it lists
   `compose.yaml` or `compose.external-db.yaml` with `M`, keep your copy and
   undo the change, or the switch refuses with
   `Your local changes ... would be overwritten`:

   ```sh
   cp deploy/compose/compose.yaml ../compose.yaml.mine
   git restore deploy/compose/compose.yaml
   ```

   After the switch, carry your changes over into the new file, or better
   into `compose.override.yaml`, which no version replaces.

4. Switch and build:

   ```sh
   git switch release/0.7.2
   make image IMAGE=scanopsis:v0.7.2
   ```

   A fresh clone, as in [install the newest version](#install-the-newest-version),
   works too; compare its `deploy/compose` folder with yours.

   The new `compose.yaml` is now in place: it keeps the database and the
   backups in folders. Add the new settings you noted to `.env`. Leave
   `SCANOPSIS_IMAGE` in `.env` on your old image for now.

5. If your database is still in a Docker volume (every version before 0.4.0
   does this), [move it into a folder](#move-the-database-into-a-folder)
   now, while the old image is still set. A new 0.7.2 `compose.yaml` started
   without the move would create an empty database in `data/postgres` and
   leave your data behind in the volume. If `deploy/compose/data/postgres`
   exists already, skip this step.

6. Set `SCANOPSIS_IMAGE=scanopsis:v0.7.2` in `deploy/compose/.env` and start
   it:

   ```sh
   cd deploy/compose
   docker compose up -d
   ```

   From 0.7.1, 0.7.0, 0.6.0 or 0.5.0 the database does not change. From 0.4.1,
   0.4.2 or 0.4.3 it changes in a moment. From an older version it takes a
   while on a large database: the change that gives every scan its artifact
   key took about 25 seconds on a laptop with 540,000 scans and 4.3 million
   findings. The log has an `applying migration` and an
   `applied migration` line for each change, the second with its duration,
   for example `"duration":"41ms"`:

   ```sh
   docker compose logs scanopsis | grep -E 'applying migration|applied migration'
   ```

   If it stops partway (for example when the host restarts), start 0.7.2 again
   and it continues. Do not start the old version on a database that is half
   upgraded.

7. [Check the running version](#check-the-running-version). It must show
   `v0.7.2`.

8. Once 0.7.2 runs well and the backup you made before the upgrade (step 2)
   still exists, remove the old volume, if you moved one. Until then it is
   your way back:

   ```sh
   docker volume rm scanopsis_db-data
   ```

The [deployment guide](deployment.md#upgrade-and-roll-back) shows the output
of each step in a recorded upgrade from 0.4.3 to 0.5.0 and back.

### Move the database into a folder

Versions before 0.4.0 keep the database in the Docker volume
`scanopsis_db-data`. A volume is deleted by `docker compose down -v` and by
`docker volume prune`. From 0.4.0 the database lives in the folder
`deploy/compose/data/postgres` and the backups in `deploy/compose/backups`,
which no Docker cleanup command (`docker compose down -v`,
`docker volume prune`, `docker system prune`) deletes. Move the data once, with the old version
stopped. **Takes:** a few minutes, plus the copy. You need the free disk space
for a second copy of the database.

1. In `deploy/compose`, stop Scanopsis so that nothing writes any more. The
   database keeps running. Count the rows of every table and keep the
   output:

   ```sh
   docker compose stop scanopsis
   docker compose exec -T db psql -U scanopsis -d scanopsis -c "SELECT table_name, (xpath('/row/c/text()', query_to_xml(format('SELECT count(*) AS c FROM %I', table_name), false, true, '')))[1]::text AS rows FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY 1"
   ```

   Run against a database with sample data (recorded with 0.3.0), it printed:

   ```text
       table_name    | rows
   ------------------+------
    audit_log        | 1
    goose_db_version | 11
    recovery_codes   | 0
    scans            | 2
    secret_findings  | 2
    services         | 2
    sessions         | 0
    settings         | 0
    sonar_analyses   | 2
    sonar_deliveries | 1
    users            | 0
    vulnerabilities  | 2
   (12 rows)
   ```

2. Stop the rest. Do not add `-v`:

   ```sh
   docker compose down
   ```

3. Check that the old volume exists, create the two folders and copy the
   volume into `data/postgres`. The volume is named `<project>_db-data`, and
   the project is `scanopsis` unless you changed `name:` in `compose.yaml`;
   `docker volume ls` shows it.

   ```sh
   # 70 is the user the PostgreSQL image runs as; only it may open the database files.
   docker volume inspect scanopsis_db-data > /dev/null &&
   sudo install -d -m 700 -o 70 -g 70 data/postgres &&
   sudo install -d -m 700 -o 65532 -g 65532 backups &&
   docker run --rm -v scanopsis_db-data:/from -v "$PWD/data/postgres":/to \
     alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f \
     sh -c 'test -z "$(ls -A /to)" || { echo "data/postgres is not empty" >&2; exit 1; }; cp -a /from/. /to/' &&
   sudo chown 70:70 data/postgres &&
   sudo chmod 700 data/postgres
   ```

   The commands are chained, so the block stops at the first one that fails.
   If the first prints `no such volume`, do not go on: without the check,
   `docker run` would create an empty volume and copy nothing. The copy
   refuses to run if `data/postgres` already holds files, so it never mixes
   two databases. Otherwise the commands print nothing and exit with 0. `cp -a`
   keeps the owners of the files, which the database needs; the last two
   commands set the folder itself back to user 70 and mode 700, because the
   copy can carry over the owner and mode of the volume's top folder. The folder
   `data/postgres` then holds one folder named `18`, the PostgreSQL major
   version. `data/postgres` has mode 700 because it holds the database files, and belongs to user 70, the user the PostgreSQL image runs as; only it may open them.

4. Start again. `compose.yaml` is the new one, and `SCANOPSIS_IMAGE` in `.env`
   still names your old image, so that the move is the only change:

   ```sh
   docker compose up -d
   ```

5. Wait until `docker compose ps` shows both containers `(healthy)`, then run
   the count from step 1 again. Every number must be exactly the same as
   before the move. If a number differs, run `docker compose down`, keep both
   the volume and the folder, and
   [open an issue](https://github.com/siyamsarker/scanopsis/issues).

Go on with the upgrade: set the new image only now. The old volume stays until
the upgraded version runs well (step 8 of
[upgrade to the newest version](#upgrade-to-the-newest-version)).

From now on `docker compose down -v` removes only the containers and the
network, and the database is still there after `docker compose up -d`.

### Before you upgrade

#### From 0.7.1

- 0.7.2 does not change the database or the settings: the schema version
  stays 17, and the log has no `applying migration` line. **Back up first**
  anyway; the [upgrade command](#upgrade-with-one-command) does it for you.
  To go back by hand, set the 0.7.1 image again; no restore is needed.
- Nothing you see or use changes. 0.7.2 updates a tool that the build uses to
  check the licences of the web packages; the old one had known security
  problems. That tool is not part of the image.

#### From 0.7.0

Everything in [from 0.7.1](#from-071), and also:

- 0.7.1 does not change the database or the settings: the schema version
  stays 17, and the log has no `applying migration` line. **Back up first**
  anyway; the [upgrade command](#upgrade-with-one-command) does it for you.
  To go back by hand, set the 0.7.0 image again; no restore is needed.
- Scanopsis has a new logo. It shows in the sidebar and the top bar, in the
  artwork of the sign-in page, in the pictures on empty and error pages, in
  the loading animation and in the browser icons. Browsers keep tab icons
  for a long time, so yours may show the old icon until its cache
  refreshes.

#### From 0.6.0

Everything in [from 0.7.0](#from-070), and also:

- 0.7.0 does not change the database: the schema version stays 17, and the
  log has no `applying migration` line. **Back up first** anyway; the
  [upgrade command](#upgrade-with-one-command) does it for you. To go back by
  hand, set the 0.6.0 image again; no restore is needed.
- The API has a new endpoint, `GET /api/v1/scans/{id}/secrets`, which lists
  the secrets one scan found, suppressed ones included. Like the scan itself,
  every signed-in user may read it, and it never returns the matched secret
  text. See [the API reference](api.md#get-apiv1scansidsecrets).
- Each section of the Settings page has its own address, such as
  `/settings#sessions`, and the page shows one section at a time. Links to the
  old addresses, such as `/settings#section-sessions`, still open their
  section, and an address that names no section opens the first one.
- The command palette remembers the last 5 services opened in a browser, in
  that browser's local storage, and lists them under **Recent**. Nothing of
  it is sent to the server, and the browser forgets them when someone signs in
  or out there. See [find your way around](user-guide.md#find-your-way-around).

#### From 0.5.0

Everything in [from 0.6.0](#from-060), and also:

- 0.6.0 does not change the database either: the schema version stays 17,
  and the log has no `applying migration` line. **Back up first** anyway; the
  [upgrade command](#upgrade-with-one-command) does it for you. To go back by
  hand, set the 0.5.0 image again; no restore is needed.
- 0.5.0 has no upgrade command. `scripts/upgrade.sh` upgrades an installation
  that runs 0.5.0 or later; an older one follows
  [upgrade by hand](#upgrade-by-hand). For the first upgrade from 0.5.0, run
  the command in [first upgrade from 0.5.0](#first-upgrade-from-050). After a
  `rollback` to 0.5.0 the clone has no `scripts/upgrade.sh` again, so the next
  upgrade needs that command again.
- `/readyz` is removed and answers `404`. Point monitors, load balancers and
  reverse proxies that call it at `/healthz`. `/healthz` now checks the
  database too, and its answer changed from `{"status":"ok"}` to
  `{"status":"ok","server":"ok","database":"ok"}`. While the database cannot
  be reached, it answers `503` with
  `{"status":"fail","server":"ok","database":"unreachable"}`. See
  [check that Scanopsis is healthy](operations.md#check-that-scanopsis-is-healthy).
- The container health check calls `/healthz`, so `docker compose ps` shows
  `scanopsis` as `unhealthy` while the database is down. It shows `healthy`
  again once the database is back.
- A new two-factor enrolment shows in the authenticator app as **Scanopsis**
  with the username and the host name of `SCANOPSIS_PUBLIC_URL`, for example
  `root@scanopsis.example.com`. Entries that are already in an app keep their
  old name, such as `local:root`, until you rename them there or enrol again.
- Scanopsis asks GitHub once a day whether a newer version exists, and shows
  administrators a notice when one does. The check is on by default and sends
  nothing about your installation, see
  [the update check](security.md#the-update-check). To turn it off for
  certain, set `SCANOPSIS_UPDATE_CHECK_ENABLED=false` in `.env` before the
  upgrade; then no administrator can turn it on on the Settings page. Write
  `true` or `false`: a value such as `never` stops 0.7.2 at start.
- If someone who already has an account renames themselves in GitLab to the
  username of a GitLab user that an administrator added and that has not
  signed in yet, their next sign-in no longer removes the added entry.
  Scanopsis disables it instead, and the audit log records it as disabled by
  Scanopsis, with a reason that names the GitLab user whose sign-in caused
  it. The renamed user keeps their own account and role. Once the username
  belongs to the person you meant, enable the entry again on the **Users**
  page, see [who gets an account](integrations/gitlab-sso.md#who-gets-an-account).
- The administration commands find `gitlab:<username>` in any letter case. If
  several accounts have the name, the command changes nothing and lists them,
  each as `gitlab-id:<n>` or `id:<n>`; use that form instead. See
  [administration commands](operations.md#administration-commands).
- A service name with a control character, such as a tab or a line break, is
  refused with `name must not contain control characters`, when a service is
  created and when it is renamed.
- Scanopsis names its database connections `scanopsis`, and those of the
  administration commands `scanopsis-admin`, whatever `application_name` the
  database URL sets.
- New on the command line: `admin backup` writes a backup, with an optional
  note that the Backups page shows, and `admin restore --at-backup-schema`
  restores one for the way back to an older version, see
  [back up and go back from the command line](operations.md#back-up-and-go-back-from-the-command-line).
- The API has a new endpoint, `GET /api/v1/updates`, which gives
  administrators the result of the update check.

#### From 0.4.3

Everything in [from 0.5.0](#from-050), and also:

- The three migrations of 0.5.0 run when 0.7.2 starts, and the schema version
  goes from 14 to 17. **Back up first**, with **Back up now** on the Backups page. Going
  back to 0.4.3 needs that backup. Each takes milliseconds whatever the size
  of the database.
  - Migration 00015 adds the switch **GitLab accounts**
    (`auth.gitlab_login_enabled`). It is off on a new installation. Where the
    GitLab URL, the Application ID and the secret are saved, the migration
    saves it on, so GitLab sign-in keeps working.
  - Migration 00016 adds the switch **GitLab sign-up**
    (`auth.gitlab_signup_enabled`). When it is off, Scanopsis refuses a GitLab
    user whom no administrator added. On the same condition the migration
    saves it on, so every GitLab user who can sign in still gets a Viewer
    account at the first sign-in, as before.
  - Migration 00017 lets the user list hold GitLab users that an
    administrator added before their first sign-in.
- Both switches that the upgrade saved show on the Settings page as saved by
  Scanopsis (The server itself), and the audit log has a `settings.changed`
  entry for each, with the reason. To let in only the GitLab users you add,
  turn **GitLab sign-up** off and add them on the **Users** page, see
  [who gets an account](integrations/gitlab-sso.md#who-gets-an-account).
- GitLab credentials count when they are saved in the database. Values from
  `SCANOPSIS_GITLAB_URL`, `SCANOPSIS_GITLAB_CLIENT_ID` and
  `SCANOPSIS_GITLAB_CLIENT_SECRET` are saved at every start for a setting
  without a saved value, so they count too, with two exceptions: variables
  that you add together with the upgrade, and a GitLab setting that you reset
  on the Settings page without a restart since. Then GitLab sign-in is off
  after the upgrade: turn on **GitLab accounts** (and **GitLab sign-up**, if
  you want the old behaviour) on the Settings page, or set
  `SCANOPSIS_GITLAB_LOGIN_ENABLED=true` (and
  `SCANOPSIS_GITLAB_SIGNUP_ENABLED=true`) in `.env`. If local sign-in is also
  off, 0.7.2 does not start and its log names this fix.
- The containers are now named `scanopsis` and `scanopsis-db`, no longer
  `scanopsis-scanopsis-1` and `scanopsis-db-1`. The first
  `docker compose up -d` with the new `compose.yaml` replaces both containers
  once; the data stays in `data/postgres` and `backups`. Change scripts that
  use the old names, or use `docker compose logs scanopsis` and
  `docker compose exec scanopsis`, which work with both.
  - A container name is unique on a host. If another container already has
    one of these names (for example from
    [running without Compose](deployment.md#run-without-compose)), remove or
    rename it first, or Compose stops with
    `Conflict. The container name "/scanopsis" is already in use`.
  - A second installation on the same host, with its own project name, needs
    other names in its `compose.override.yaml`, for example
    `container_name: scanopsis-test`.
- New for administrators: **Add person** on the **Users** page adds local
  accounts, with a temporary password shown once, and GitLab users by their
  GitLab username. **Reset password** and **Edit name and e-mail** are in each
  local account's actions menu, and `create-user` adds a local account from
  the command line. A new account is always a Viewer. A change that would
  leave no administrator who can sign in is refused, on the Users page and on
  the Settings page; `disable-user --force` and `delete-user --force` on the
  command line still lock out a compromised administrator.
- New for everyone with a local account: **Password** on the account page
  changes your password and signs out your other browsers.
- Scripts that read `GET /api/v1/users` get a new field, `pending`: `true` for
  a GitLab user who was added but has not signed in yet.

#### From 0.4.2

Everything in [from 0.4.3](#from-043), and also:

- Every upload now locks its service before it stores the scan. An upload
  that arrives while an administrator archives the service is refused with
  `409` and the code `service_archived`, and nothing is stored. An upload for
  a service that an administrator deleted meanwhile creates the service again
  and stores the scan with `201`, as the next upload would; it failed with a
  server error before. An upload can wait a moment while an administrator
  archives, deletes or renames that same service.
- **Cancel waiting key** on the Services page never removes a SonarQube key
  any more. If SonarQube confirmed the waiting key just before you selected
  it, the key stays linked and the page says "SonarQube already confirmed
  <key>.". Scripts can do the same with
  `PATCH /api/v1/services/{id}` and the body `{"sonar_key_declared": null}`.
  If another key was set on the service just before, the page says
  "<service> is already linked to <key>." instead.
- If `SCANOPSIS_SONAR_SYNC_INTERVAL` is below `1m`, which 0.4.2 accepted,
  nothing is needed: 0.7.2 starts, ignores the variable and logs a warning
  that it is below the minimum, and uses the saved interval, else the default
  of `15m`, also after a reset of the interval or a restore. Remove the
  variable or set `1m` or more. A saved interval below `1m` still runs at most
  once a minute, and the Settings page asks for `1m` or more at the next save.
  Only a new installation, one without an administrator yet, does not start
  with such a value.

#### From 0.4.1

Everything in [from 0.4.2](#from-042), and also:

- The two migrations of 0.4.2 run before those of 0.5.0. Going back to the
  version you ran before needs the backup you made first.
  - Migration 00013 adds the analysis time to the SonarQube deliveries, so an
    analysis that is linked when the first scan of its pipeline arrives keeps
    its pipeline number.
  - Migration 00014 adds to each service the SonarQube key its pipeline
    declared in an upload, and when, while SonarQube has not confirmed it.
  - Both only add empty columns and rewrite no rows, so they take
    milliseconds whatever the size of the database.
- Deliveries that arrived before the upgrade have no analysis time, so an
  analysis linked from one of them later still shows no pipeline number.
- Take over the new job scripts from the
  [GitLab CI guide](integrations/gitlab-ci.md). They keep retrying an upload
  while Scanopsis is down (with curl 7.71 or later), and they send
  `SONAR_PROJECT_KEY` as `sonar_key`, so a service links itself to its
  SonarQube project once an analysis confirms the key, see
  [link the SonarQube project](integrations/gitlab-ci.md#link-the-sonarqube-project).
  Both scripts end with `2`, not `1`, when Trivy cannot scan, and the
  central scan script takes a list of images. A job with
  `allow_failure: exit_codes: [1]` then stops the pipeline on a scan error,
  which it let pass before.
- A key that a pipeline declared and that waits for SonarQube shows on the
  Services page. Setting or clearing a service's SonarQube key there cancels
  it.
- If you run the [accuracy check](verification.md), take its new commands:
  step A counts the secrets in image layers apart, and `collect.sh` keeps the
  backslashes of the API answer.
- The `applied migration` log line gives its duration as text, such as
  `"duration":"1ms"`, no longer as a number of nanoseconds.

#### From 0.4.0

Everything in [from 0.4.1](#from-041), and also:

- The two migrations of 0.4.1 run before those of 0.4.2. **Back up first**,
  with **Back up now** on the Backups page, because 0.4.0 can start on the
  upgraded database but cannot work with it: its uploads fail.
  - Migration 00011 gives every scan its artifact key (the image name without
    its tag, or the folder relative to the repository) and rewrites the
    OS-package targets of image scans with it. It works in batches, and Scanopsis
    serves requests only after all migrations are done, so it is unavailable
    while they run; it took about 25 seconds on a laptop with
    540,000 scans and 4.3 million findings. Rows are rewritten, so the
    database needs free disk space of about the size of the vulnerabilities
    table and its indexes while it runs.
  - Migration 00012 adds two columns to the SonarQube deliveries, used to link
    analyses that arrive before the first scan.
- If the upgrade stops partway, start 0.7.2 again. Do not go back to 0.4.0:
  0.4.0 cannot handle a database where 00011 ran only in part. Going back to
  0.4.0 after a finished upgrade needs the backup you made first.
- Totals are correct at once. A service whose pipelines tagged each image per
  run (`web-frontend:4`, `web-frontend:5`) added the pipelines up before; now
  each image name counts once, with its newest scan, and the risk and the
  counts drop to the real values. The older per-tag scans stop counting.
- Images that differ only by their tag, such as `web-frontend:amd64` and
  `web-frontend:arm64` (platforms or environments) scanned on one branch,
  become **one** artifact at the upgrade, and only the newer scan counts. In the
  same pipeline change that takes over the new job script, pass the optional
  `artifact` parameter for each variant, see
  [keep two variants apart](integrations/gitlab-ci.md#keep-two-variants-apart).
  Rows that are already stored cannot be split afterwards.
- The first data clean-up runs one minute after Scanopsis starts. Version 0.4.0
  kept every tag's latest scan, because each tag counted as "the latest". After
  the upgrade those are ordinary older scans, so the first clean-up deletes the
  ones older than the retention period, with their findings, and empties the
  stored original report of every scan that is not current and is older than 30
  days. See the [retention rules](operations.md#data-retention). To keep more
  history, raise the retention period on the Settings page **before** you
  upgrade.
- Take over the new job script from the
  [GitLab CI guide](integrations/gitlab-ci.md): it uploads the full report
  (every severity, unfixed findings, secrets in image layers) whatever
  `TRIVY_SEVERITY` or `TRIVY_IGNORE_UNFIXED` the job sets.
- The first setup screen of a new installation is **Welcome to Scanopsis**; an
  existing installation is not affected.

#### From 0.3.0

Everything in [from 0.4.0](#from-040), and also:

- 0.4.0 added no migration, so the migrations that run are the four of 0.4.1
  and 0.4.2 and the three of 0.5.0.
  Which storage a version uses is decided by the `compose.yaml` you run it
  with: with the `compose.yaml` of 0.3.0, the database is the old Docker
  volume. Going back to 0.3.0 needs the backup you made before the upgrade.
- The database lives in a folder now, not in the Docker volume. Follow
  [move the database into a folder](#move-the-database-into-a-folder) before
  you start 0.7.2.
- Take over the new `compose.yaml`: longer stop times (2 minutes for the
  database, 30 seconds for Scanopsis), 256 MB of shared memory for the
  database, and the `backups` folder mounted into Scanopsis.
- Backups and restores are new. After the first sign-in, open **Backups** in
  the Admin menu and turn on scheduled backups; see
  [back up from the Backups page](operations.md#back-up-from-the-backups-page).

#### From 0.2.0

Everything in [from 0.3.0](#from-030), and also:

- The database changes on the way to 0.7.2. If you need to go back, restore
  the backup you made before the upgrade.
- The web interface is new. Ask users to reload pages that are open during the
  upgrade.
- Scripts that read `GET /api/v1/services/{id}/trends` receive at most the
  newest 300 scans of the chosen period. The answer says `truncated: true`
  when it left older scans out.

#### From 0.1.0

Everything in [from 0.2.0](#from-020), and the database changes more on the
way (every migration since 0.1.0 runs), and also:

- If a reverse proxy runs in front of Scanopsis, set
  `SCANOPSIS_TRUSTED_PROXIES` to its address. Without it, all users count as
  one client and share a small number of request slots.
- Take over the memory limit, `GOMEMLIMIT`, the process limit and log rotation
  from the new `compose.yaml`.
- Users are signed out after 30 minutes without use and 12 hours after sign-in
  (it was 8 and 24 hours), unless you set other values on the Settings page.
- If you change the GitLab URL later, GitLab users sign in as new viewers. The
  [operations guide](operations.md) explains this under "GitLab users and the
  GitLab URL".

## Roll back to the previous version

**When:** the upgrade does not work for you. A rollback is a way out of an
emergency, not a place to stay: please
[open an issue](https://github.com/siyamsarker/scanopsis/issues) that says
what went wrong, and upgrade again once it is fixed.

After an upgrade with the [upgrade command](#upgrade-with-one-command), go
back with `./scripts/upgrade.sh rollback` instead, see
[go back after an upgrade](#go-back-after-an-upgrade). The steps below are the
way back by hand.

If the upgrade changed the database ([before you upgrade](#before-you-upgrade)
says so), you need the backup from before the upgrade, because the old
version cannot read the updated database. Otherwise skip the restore in
step 3.

1. Find the image of the version you ran before, for example 0.2.0:

   ```sh
   docker image ls scanopsis
   ```

   If `scanopsis:v0.2.0` is no longer there, build it again in your clone:

   ```sh
   git fetch --depth 1 origin release/0.2.0:release/0.2.0 tag v0.2.0
   git switch release/0.2.0
   make image IMAGE=scanopsis:v0.2.0
   ```

2. If the version you go back from is 0.6.0 or later and the backup was
   made by Scanopsis (**Back up now**, `admin backup` or the upgrade command),
   restore it with that newer version's image, before you change `.env`. The
   newer version knows the tables it added and removes them:

   ```sh
   cd deploy/compose
   docker compose stop scanopsis
   docker compose run --rm --no-deps scanopsis admin restore --at-backup-schema <backup file name>
   ```

   See [back up and go back from the command line](operations.md#back-up-and-go-back-from-the-command-line).
   Then set `SCANOPSIS_IMAGE=scanopsis:v0.2.0` in `deploy/compose/.env` and
   run `docker compose up -d`.

3. Otherwise (0.5.0 and older have no such command, or the backup is a
   `pg_dump` file), set `SCANOPSIS_IMAGE=scanopsis:v0.2.0` in
   `deploy/compose/.env`, then restore the backup and start the old version,
   as the [deployment guide](deployment.md#roll-back) describes. Without a
   database change, only set the image and run `docker compose up -d` in
   `deploy/compose`.

Versions before 0.4.0 keep the database in a Docker volume, not in
`data/postgres`. To go back to one, use the `compose.yaml` of that version and
restore the backup into its database, as the
[deployment guide](deployment.md#roll-back) shows; the folder `data/postgres`
is not read by the old version.

If you came from 0.1.0, use 0.1.0 wherever these steps say 0.2.0. A restore
loses everything that changed after the backup, including scans uploaded in
the meantime.

## Maintainers: publish a version

Publish only from `main`, and only a commit you tested. Replace `X.Y.Z` with
the new version and `A.B.C` with the version it replaces.

1. On a clean, up-to-date `main`, run every check. There is no CI service, so
   this is the whole gate:

   ```sh
   git switch main && git pull --ff-only
   make check test-integration generate-check coverage perf e2e image-scan dco commits
   ```

2. Make the guides point to the new version. They always show the newest
   version in their commands, never a placeholder:

   - List every place that names the version it replaces, with
     `git grep -n 'A\.B\.C'`, and change each install or upgrade command,
     example output and image tag to `X.Y.Z`. Leave the sentences that
     describe how an older version behaved.
   - README: the badge, the status note and the quick start. `SECURITY.md`:
     the supported version.
   - This page: the short version, the older-versions note (add `A.B.C`), the
     check-the-version output, the upgrade table and the upgrade steps. Add a
     "From A.B.C" list to [before you upgrade](#before-you-upgrade) and extend
     the lists of older versions with it, so that every older version still
     has a path to the newest one.
   - If the API changed, set `info.version` in `api/openapi.yaml` and run
     `make generate`.

   Commit with `git commit -s -am "docs: prepare version X.Y.Z"`.

3. Tag the commit, create the branch and push both with `main`:

   ```sh
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git branch release/X.Y.Z vX.Y.Z
   git push origin main vX.Y.Z release/X.Y.Z
   ```

4. Check it as an operator would: [install the version](#install-the-newest-version)
   in an empty directory and confirm that `git describe` prints `vX.Y.Z`.

Never move a tag and never push to a version branch again. In the GitHub
repository settings, under **Rules**, block updates and deletion for branches
matching `release/*` and tags matching `v*`, and protect `main`.

---

[Back to the README](../README.md) · [All guides](../README.md#documentation) · Found a mistake? [Open an issue](https://github.com/siyamsarker/scanopsis/issues)
