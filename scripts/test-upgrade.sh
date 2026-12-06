#!/usr/bin/env bash
# Copyright 2026 Siyam Sarker
# SPDX-License-Identifier: Apache-2.0
#
# Exercise upgrade.sh against throwaway clones. Stand-ins for docker, make and
# sleep play a Compose installation and record every call; git is the real
# one, wrapped to record its calls too. Nothing here talks to Docker.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
script=$here/upgrade.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# Run the script with dash where it exists, so that bash-only syntax fails.
shell=$(command -v dash || command -v sh)
real_git=$(command -v git)
real_mktemp=$(command -v mktemp)
real_rm=$(command -v rm)
real_sleep=$(command -v sleep)
real_cat=$(command -v cat)

# Keep the user's git configuration out of the throwaway repositories.
export GIT_CONFIG_NOSYSTEM=1
export GIT_CONFIG_GLOBAL=$tmp/gitconfig
cat >"$GIT_CONFIG_GLOBAL" <<'EOF'
[user]
	name = Test Author
	email = author@example.com
[commit]
	gpgsign = false
[tag]
	gpgsign = false
[init]
	defaultBranch = main
[advice]
	detachedHead = false
EOF

fails=0
pass() { echo "ok   $1"; }
fail() {
  echo "FAIL $1"
  fails=1
}

# ---------------------------------------------------------------- stand-ins

bin=$tmp/bin
mkdir -p "$bin"

# Every stand-in writes one line per call: the arguments, the image that .env
# names at that moment, whether the state file exists, and the
# SCANOPSIS_IMAGE of the caller's environment.
cat >"$bin/record" <<'EOF'
#!/bin/sh
tool=$1
shift
env_image=$(sed -n 's/^SCANOPSIS_IMAGE=//p' "$STUB_CLONE/deploy/compose/.env" 2>/dev/null | tail -n 1)
state=no
[ -f "$STUB_CLONE/deploy/compose/.upgrade-state" ] && state=yes
printf '%s %s | env=%s state=%s image=%s\n' "$tool" "$*" "$env_image" "$state" "${SCANOPSIS_IMAGE:-}" >>"$CALLS"
EOF

cat >"$bin/git" <<'EOF'
#!/bin/sh
"$STUB_BIN/record" git "$@"
exec "$REAL_GIT" "$@"
EOF

# kill-script sends TERM (once per case) to the main shell of the script
# under test: going up from the caller, the topmost of the ancestors whose
# command line names upgrade.sh (the script's subshells share its command
# line; test-upgrade.sh does not match).
cat >"$bin/kill-script" <<'EOF'
#!/bin/sh
[ ! -e "$STUB_DIR/killed" ] || exit 0
: >"$STUB_DIR/killed"
pid=$PPID target=
while [ -n "$pid" ] && [ "$pid" -gt 1 ]; do
  case $(ps -o args= -p "$pid") in
  */upgrade.sh*) target=$pid ;;
  *) [ -z "$target" ] || break ;;
  esac
  pid=$(ps -o ppid= -p "$pid" | tr -d ' ')
done
[ -z "$target" ] || kill -TERM "$target"
EOF

# make can interrupt the script while it builds (STUB_KILL_AT_MAKE).
cat >"$bin/make" <<'EOF'
#!/bin/sh
"$STUB_BIN/record" make "$@"
[ -z "${STUB_KILL_AT_MAKE:-}" ] || "$STUB_BIN/kill-script"
exit "${STUB_MAKE_EXIT:-0}"
EOF

# cat fails, after the shell has already emptied the target, when it copies
# the script's scanopsis-env temporary file and STUB_ENV_WRITE_FAILS is set:
# a write of .env that breaks halfway.
cat >"$bin/cat" <<'EOF'
#!/bin/sh
if [ -n "${STUB_ENV_WRITE_FAILS:-}" ]; then
  case "$*" in *scanopsis-env.*)
    echo "cat: write error: No space left on device" >&2
    exit 1
    ;;
  esac
fi
exec "$REAL_CAT" "$@"
EOF

# sleep waits only when a case asks for it (STUB_SLEEP seconds).
cat >"$bin/sleep" <<'EOF'
#!/bin/sh
[ -z "${STUB_SLEEP:-}" ] || exec "$REAL_SLEEP" "$STUB_SLEEP"
EOF

# mktemp is recorded, so that the moment just before .env is rewritten (the
# script makes its scanopsis-env temporary file then) shows in the log.
cat >"$bin/mktemp" <<'EOF'
#!/bin/sh
"$STUB_BIN/record" mktemp "$@"
exec "$REAL_MKTEMP" "$@"
EOF

# rm can send the script a TERM signal (once) when it removes the file named
# in STUB_KILL_AT_RM, to interrupt it at that exact point.
cat >"$bin/rm" <<'EOF'
#!/bin/sh
if [ -n "${STUB_KILL_AT_RM:-}" ] && [ ! -e "$STUB_DIR/killed" ]; then
  case "$*" in *"$STUB_KILL_AT_RM"*)
    : >"$STUB_DIR/killed"
    kill -TERM "$PPID"
    ;;
  esac
fi
exec "$REAL_RM" "$@"
EOF

# docker plays a Compose installation. $STUB_DIR/running holds the image of
# the running container (empty: stopped). An image listed in STUB_BROKEN
# keeps restarting; one listed in STUB_SICK runs but does not answer its
# health check; the one in STUB_WRONG reports version v0.5.9. While .env
# names the image in STUB_BAD_CONFIG, the project does not load and every
# compose command but version fails (with STUB_BAD_AFTER_UP, only after a
# first up -d succeeded).
cat >"$bin/docker" <<'EOF'
#!/bin/sh
"$STUB_BIN/record" docker "$@"
running=$(cat "$STUB_DIR/running" 2>/dev/null || true)
env_image=$(sed -n 's/^SCANOPSIS_IMAGE=//p' .env 2>/dev/null | tail -n 1)
broken() {
  case " ${STUB_BROKEN:-} " in *" $1 "*) return 0 ;; esac
  return 1
}
sick() {
  case " ${STUB_BROKEN:-} ${STUB_SICK:-} " in *" $1 "*) return 0 ;; esac
  return 1
}
if [ "$1" != compose ]; then
  if [ "$1 $2" = "image inspect" ]; then
    case " ${STUB_MISSING_IMAGES:-} " in *" $3 "*) exit 1 ;; esac
  fi
  exit 0
fi
shift
sub=$1
shift
if [ "$sub" != version ] && [ -n "${STUB_BAD_CONFIG:-}" ] && [ "$env_image" = "$STUB_BAD_CONFIG" ] &&
  { [ -z "${STUB_BAD_AFTER_UP:-}" ] || [ -e "$STUB_DIR/upped" ]; }; then
  echo 'error while interpolating services.scanopsis.environment.SCANOPSIS_NEW_SETTING: required variable SCANOPSIS_NEW_SETTING is missing a value' >&2
  exit 1
fi
case $sub in
version) echo "Docker Compose version v5.7.1" ;;
ps)
  # A one-off container left by an interrupted docker compose run, listed
  # first (STUB_RUN_LEFTOVER).
  [ -z "${STUB_RUN_LEFTOVER:-}" ] || echo "scanopsis-scanopsis-run-0a1b2c3d4e5f exited"
  if [ -z "$running" ]; then
    echo "scanopsis exited"
  elif broken "$running"; then
    echo "scanopsis restarting"
  else
    echo "scanopsis running"
  fi
  ;;
exec)
  [ -n "$running" ] || { echo "service \"scanopsis\" is not running" >&2; exit 1; }
  while [ "$1" != /scanopsis ]; do shift; done
  shift
  case $1 in
  healthcheck)
    # STUB_KILL_AT_HEALTH: send TERM (once) to the script's main shell while
    # it waits on this redirected health check. The script's subshells share
    # its command line, so the topmost of them is the main shell.
    [ "$running" != "${STUB_KILL_AT_HEALTH:-}" ] || "$STUB_BIN/kill-script"
    if sick "$running"; then exit 1; fi
    ;;
  -version)
    if [ -n "${STUB_VERSION_LINE:-}" ]; then
      echo "$STUB_VERSION_LINE"
    elif [ "$running" = "${STUB_WRONG:-}" ]; then
      echo "scanopsis v0.5.9 (commit 3cf6852, go1.27.4)"
    else
      echo "scanopsis ${running##*:} (commit 3cf6852, go1.27.4)"
    fi
    ;;
  esac
  ;;
run)
  echo " Container scanopsis-scanopsis-run-1 Creating" >&2
  while [ "$1" != admin ]; do shift; done
  shift
  case $1 in
  backup)
    if [ -n "${STUB_BACKUP_FAIL:-}" ]; then
      echo "scanopsis admin: not enough free space for a backup" >&2
      exit 1
    fi
    n=$(($(cat "$STUB_DIR/backups" 2>/dev/null || echo 0) + 1))
    echo "$n" >"$STUB_DIR/backups"
    echo "Backup written: scanopsis-backup-20261201T04565${n}Z-manual-abcde${n}.tar.gz"
    ;;
  restore)
    if [ -n "$running" ]; then
      echo "scanopsis admin: Scanopsis is still running on this database. Stop it with docker compose stop scanopsis, then try again." >&2
      exit 1
    fi
    echo "Restored $3 (database schema 17)."
    ;;
  esac
  ;;
up)
  echo "${SCANOPSIS_IMAGE:-$env_image}" >"$STUB_DIR/running"
  : >"$STUB_DIR/upped"
  ;;
stop) : >"$STUB_DIR/running" ;;
logs)
  if [ -n "$running" ]; then
    echo '{"level":"INFO","msg":"applying migration","file":"00018_example.sql"}'
    echo '{"level":"INFO","msg":"applied migration","file":"00018_example.sql","duration":"3ms"}'
  fi
  ;;
esac
EOF
chmod +x "$bin"/*

# ------------------------------------------------- the published versions

# A bare repository plays GitHub: release/0.5.0 without the script,
# release/0.6.0 with this script, and release/0.7.0, release/0.7.1 and
# release/0.7.2 with a copy that records how it was started (to see the
# hand-over).
remote=$tmp/remote.git
work=$tmp/work
"$real_git" init -q "$work"
(
  cd "$work"
  mkdir -p deploy/compose scripts
  printf 'module github.com/siyamsarker/scanopsis\n\ngo 1.27.0\n' >go.mod
  printf '.env\n/deploy/compose/backups/\n' >.gitignore
  # shellcheck disable=SC2016 # a Compose variable, not a shell one
  printf 'services:\n  scanopsis:\n    image: ${SCANOPSIS_IMAGE}\n' >deploy/compose/compose.yaml
  "$real_git" add -A
  "$real_git" commit -q -m "version 0.5.0"
  "$real_git" tag -a v0.5.0 -m v0.5.0
  "$real_git" branch release/0.5.0

  printf '    restart: unless-stopped\n' >>deploy/compose/compose.yaml
  printf 'deploy/compose/.upgrade-state\n' >>.gitignore
  cp "$script" scripts/upgrade.sh
  "$real_git" add -A
  "$real_git" commit -q -m "version 0.6.0"
  "$real_git" tag -a v0.6.0 -m v0.6.0
  "$real_git" branch release/0.6.0

  {
    head -n 1 "$script"
    # shellcheck disable=SC2016 # expanded by the copy, not here
    echo 'echo "target script: $*" >>"$CALLS"'
    tail -n +2 "$script"
  } >scripts/upgrade.sh
  "$real_git" add -A
  "$real_git" commit -q -m "version 0.7.0"
  "$real_git" tag -a v0.7.0 -m v0.7.0
  "$real_git" branch release/0.7.0

  "$real_git" commit -q --allow-empty -m "version 0.7.1"
  "$real_git" tag -a v0.7.1 -m v0.7.1
  "$real_git" branch release/0.7.1

  "$real_git" commit -q --allow-empty -m "version 0.7.2"
  "$real_git" tag -a v0.7.2 -m v0.7.2
  "$real_git" branch release/0.7.2
)
"$real_git" clone -q --bare "$work" "$remote"
v050=$("$real_git" -C "$remote" rev-parse 'v0.5.0^{commit}')
v060=$("$real_git" -C "$remote" rev-parse 'v0.6.0^{commit}')

# ------------------------------------------------------------- helpers

case_no=0
# new_install <version>: a clone of release/<version> as the install guide
# makes it, with .env naming scanopsis:v<version> and that image running.
new_install() {
  case_no=$((case_no + 1))
  dir=$tmp/case-$case_no
  mkdir -p "$dir/stub"
  clone=$dir/scanopsis
  "$real_git" clone -q --depth 1 --branch "release/$1" "file://$remote" "$clone"
  printf 'SCANOPSIS_IMAGE=scanopsis:v%s\nSCANOPSIS_PUBLIC_URL=https://scanopsis.example.com\n' "$1" >"$clone/deploy/compose/.env"
  echo "scanopsis:v$1" >"$dir/stub/running"
  mkdir -p "$dir/tmp"
  export STUB_CLONE=$clone STUB_DIR=$dir/stub STUB_BIN=$bin REAL_GIT=$real_git CALLS=$dir/calls.log
  export REAL_MKTEMP=$real_mktemp REAL_RM=$real_rm REAL_SLEEP=$real_sleep REAL_CAT=$real_cat TMPDIR=$dir/tmp
  : >"$CALLS"
  out=$dir/out.txt
  unset STUB_BROKEN STUB_SICK STUB_WRONG STUB_BAD_CONFIG STUB_BAD_AFTER_UP STUB_KILL_AT_RM STUB_KILL_AT_HEALTH STUB_SLEEP TIMEOUT
  unset STUB_KILL_AT_MAKE STUB_RUN_LEFTOVER STUB_ENV_WRITE_FAILS
  unset STUB_BACKUP_FAIL STUB_VERSION_LINE STUB_MAKE_EXIT STUB_MISSING_IMAGES SCANOPSIS_UPGRADE_REMOTE
}

# upgrade [args...]: run the script in the clone root without a terminal on
# stdin; sets $code.
upgrade() {
  code=0
  (cd "$clone" && PATH="$bin:$PATH" SCANOPSIS_UPGRADE_TIMEOUT=${TIMEOUT:-30} "$shell" "$script" "$@" </dev/null >"$out" 2>&1) || code=$?
}

expect_code() { # expect_code <want> <description>
  if [ "$code" = "$1" ]; then pass "$2: exit $1"; else
    fail "$2: exit $code, wanted $1"
    sed 's/^/     | /' "$out"
  fi
}
expect_out() { # expect_out <description> <fixed text>
  if grep -qF -- "$2" "$out"; then pass "$1"; else
    fail "$1: output lacks \"$2\""
    sed 's/^/     | /' "$out"
  fi
}
expect_call() { # expect_call <description> <extended regexp>
  if grep -Eq -- "$2" "$CALLS"; then pass "$1"; else
    fail "$1: no call matches /$2/"
    sed 's/^/     | /' "$CALLS"
  fi
}
expect_no_call() { # expect_no_call <description> <extended regexp>
  if ! grep -Eq -- "$2" "$CALLS"; then pass "$1"; else
    fail "$1: unexpected call /$2/"
    grep -E -- "$2" "$CALLS" | sed 's/^/     | /'
  fi
}
# expect_order <description> <regexp>...: each regexp matches a call after
# the call the previous one matched.
expect_order() {
  desc=$1
  shift
  from=0
  for re in "$@"; do
    line=$(awk -v from="$from" -v re="$re" 'NR > from && $0 ~ re { print NR; exit }' "$CALLS")
    if [ -z "$line" ]; then
      fail "$desc: no call matches /$re/ after call $from"
      sed 's/^/     | /' "$CALLS"
      return
    fi
    from=$line
  done
  pass "$desc"
}
env_image() { sed -n 's/^SCANOPSIS_IMAGE=//p' "$clone/deploy/compose/.env"; }
head_commit() { "$real_git" -C "$clone" rev-parse HEAD; }
branch() { "$real_git" -C "$clone" symbolic-ref -q --short HEAD || echo detached; }
expect_eq() { # expect_eq <description> <got> <want>
  if [ "$2" = "$3" ]; then pass "$1"; else fail "$1: got \"$2\", wanted \"$3\""; fi
}
# expect_unchanged <description>: the installation is as new_install left a
# 0.5.0 clone.
expect_unchanged() {
  expect_eq "$1: .env still names the old image" "$(env_image)" "scanopsis:v0.5.0"
  expect_eq "$1: clone still on release/0.5.0" "$(branch) $(head_commit)" "release/0.5.0 $v050"
  if [ -e "$clone/deploy/compose/.upgrade-state" ]; then fail "$1: a state file was left"; else pass "$1: no state file"; fi
  expect_no_call "$1: Scanopsis was not restarted" 'docker compose (up|stop)'
}

# --------------------------------------------------------------- usage

new_install 0.5.0
upgrade --help
expect_code 0 "help"
expect_out "help: shows the usage" "scripts/upgrade.sh [--yes] X.Y.Z"
expect_out "help: names the remote override" "SCANOPSIS_UPGRADE_REMOTE"

for arg in 0.6 v0.6.0 latest "" 0.06.0; do
  new_install 0.5.0
  upgrade "$arg"
  expect_code 2 "version_args: \"$arg\""
  expect_out "version_args: \"$arg\" names the form" "Give the version as three numbers, for example 0.6.0."
  expect_no_call "version_args: \"$arg\" touches nothing" '.'
done

new_install 0.5.0
upgrade
expect_code 2 "version_args: no argument"
expect_out "version_args: no argument names the form" "Give the version as three numbers, for example 0.6.0."

new_install 0.5.0
upgrade --force 0.6.0
expect_code 2 "unknown option"

for value in 0900 0 1x 12345678; do
  new_install 0.5.0
  TIMEOUT=$value
  upgrade 0.6.0
  expect_code 2 "timeout \"$value\""
  expect_out "timeout \"$value\": says what it takes" "SCANOPSIS_UPGRADE_TIMEOUT must be"
  expect_no_call "timeout \"$value\": touches nothing" '^(git|docker|make) '
done

# --------------------------------------------------------------- checks

new_install 0.5.0
echo "scanopsis:v0.6.0" >"$STUB_DIR/running"
upgrade 0.6.0
expect_code 1 "same version"
expect_out "same version: says so" "Scanopsis 0.6.0 is already running."
expect_no_call "same version: no fetch" 'git fetch'

new_install 0.5.0
upgrade 0.4.3
expect_code 1 "older version"
expect_out "older version: says so" "Scanopsis 0.4.3 is older than the running 0.5.0."
expect_no_call "older version: no fetch" 'git fetch'

new_install 0.5.0
echo "# mine" >>"$clone/deploy/compose/compose.yaml"
upgrade 0.6.0
expect_code 1 "changed Compose file"
expect_out "changed Compose file: names the file" "deploy/compose/compose.yaml"
expect_out "changed Compose file: names the fix" "git restore deploy/compose/compose.yaml"
expect_no_call "changed Compose file: no fetch" 'git fetch'

new_install 0.5.0
rm "$clone/deploy/compose/.env"
upgrade 0.6.0
expect_code 1 "missing .env"
expect_out "missing .env: names it" "deploy/compose/.env"
expect_no_call "missing .env: no docker call" 'docker'

new_install 0.5.0
code=0
(cd "$clone/deploy/compose" && PATH="$bin:$PATH" "$shell" "$script" 0.6.0 </dev/null >"$out" 2>&1) || code=$?
expect_code 1 "not in the clone root"
expect_out "not in the clone root: says where" "root folder of your Scanopsis clone"

new_install 0.5.0
export STUB_VERSION_LINE="scanopsis v0.5.0-12-gabc1234 (commit abc1234, go1.27.4)"
upgrade 0.6.0
expect_code 1 "development build"
expect_out "development build: says so" "development build (v0.5.0-12-gabc1234)"
expect_no_call "development build: no fetch" 'git fetch'

new_install 0.5.0
: >"$STUB_DIR/running"
upgrade 0.6.0
expect_code 1 "not running"
expect_out "not running: says how to start it" "docker compose up -d"

new_install 0.5.0
export STUB_SICK="scanopsis:v0.5.0"
upgrade 0.6.0
expect_code 1 "not healthy"
expect_out "not healthy: says so" "does not answer its health check"

new_install 0.5.0
export STUB_MISSING_IMAGES="scanopsis:v0.5.0"
upgrade 0.6.0
expect_code 1 "old image missing"
expect_out "old image missing: says there is no way back" "no way back"

new_install 0.5.0
export SCANOPSIS_UPGRADE_REMOTE=$tmp/nowhere.git
upgrade 0.6.0
expect_code 1 "fetch fails"
expect_out "fetch fails: says so" "Could not fetch version 0.6.0"
expect_no_call "fetch fails: no build" '^make '
expect_unchanged "fetch fails"

# --------------------------------------------------------------- upgrade

new_install 0.5.0
upgrade 0.6.0
expect_code 0 "upgrade"
expect_eq "upgrade: .env names the new image" "$(env_image)" "scanopsis:v0.6.0"
expect_eq "upgrade: clone on release/0.6.0" "$(branch) $(head_commit)" "release/0.6.0 $v060"
expect_call "upgrade: fetches the branch and the tag" 'git fetch --depth 1 origin release/0.6.0:release/0.6.0 tag v0.6.0'
expect_call "upgrade: builds the image" '^make image IMAGE=scanopsis:v0\.6\.0 '
expect_call "upgrade: backs up with the new image while the old one is set" \
  'admin backup --note before the upgrade to 0\.6\.0 \| env=scanopsis:v0\.5\.0 state=no image=scanopsis:v0\.6\.0$'
expect_order "upgrade: the state file exists before .env changes" \
  'admin backup .* \| env=scanopsis:v0\.5\.0 state=no' \
  '^mktemp .*/scanopsis-env\.XXXXXX \| env=scanopsis:v0\.5\.0 state=yes' \
  'docker compose up -d \| env=scanopsis:v0\.6\.0 state=yes'
expect_order "upgrade: steps in order" '^git fetch' '^git switch -q release/0\.6\.0' '^make image' 'admin backup' 'compose up -d' 'healthcheck' '-version'
expect_out "upgrade: shows the Compose changes" "+    restart: unless-stopped"
expect_out "upgrade: links the notes" "docs/versions.md#from-050"
expect_out "upgrade: prints the migration lines" '"msg":"applied migration"'
expect_out "upgrade: names the backup" "scanopsis-backup-20261201T045651Z-manual-abcde1.tar.gz"
expect_out "upgrade: says how to go back" "scripts/upgrade.sh rollback"
state=$clone/deploy/compose/.upgrade-state
# shellcheck disable=SC2012 # ls is the portable way to read the mode
mode=$(ls -l "$state" | cut -c1-10)
expect_eq "upgrade: state file mode 600" "$mode" "-rw-------"
expect_eq "upgrade: state file keys" "$(sed 's/=.*//' "$state" | tr '\n' ' ')" \
  "FROM_VERSION FROM_IMAGE FROM_REF TO_VERSION TO_IMAGE BACKUP STARTED_AT "
expect_eq "upgrade: state file values" "$(grep -v STARTED_AT "$state" | tr '\n' ' ')" \
  "FROM_VERSION=0.5.0 FROM_IMAGE=scanopsis:v0.5.0 FROM_REF=$v050 TO_VERSION=0.6.0 TO_IMAGE=scanopsis:v0.6.0 BACKUP=scanopsis-backup-20261201T045651Z-manual-abcde1.tar.gz "
if grep -Eq '^STARTED_AT=[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$' "$state"; then
  pass "upgrade: STARTED_AT is RFC 3339"
else
  fail "upgrade: STARTED_AT is not RFC 3339: $(grep STARTED_AT "$state")"
fi
expect_eq "upgrade: .env.before-upgrade holds .env from before the run" \
  "$(sed -n 's/^SCANOPSIS_IMAGE=//p' "$clone/deploy/compose/.env.before-upgrade")" "scanopsis:v0.5.0"
if "$real_git" -C "$clone" status --porcelain | grep -q upgrade-state; then
  fail "upgrade: git sees the state file"
else
  pass "upgrade: git ignores the state file"
fi

# The way back after a successful upgrade.
: >"$CALLS"
upgrade rollback
expect_code 0 "rollback"
expect_order "rollback: backup, stop, restore the first backup, image and clone back, start" \
  'admin backup --note before going back to 0\.5\.0 \| env=scanopsis:v0\.6\.0 state=yes image=scanopsis:v0\.6\.0$' \
  'compose stop scanopsis' \
  'admin restore --at-backup-schema scanopsis-backup-20261201T045651Z-manual-abcde1\.tar\.gz \| env=scanopsis:v0\.6\.0 state=yes image=scanopsis:v0\.6\.0$' \
  '^git switch -q release/0\.5\.0 \| env=scanopsis:v0\.5\.0' \
  'compose up -d \| env=scanopsis:v0\.5\.0 state=no'
expect_out "rollback: names the time of the backup it goes back to" "2026-12-01 04:56 UTC"
expect_out "rollback: names the backup of the current data" "scanopsis-backup-20261201T045652Z-manual-abcde2.tar.gz"
expect_eq "rollback: .env names the old image" "$(env_image)" "scanopsis:v0.5.0"
expect_eq "rollback: clone back on release/0.5.0" "$(branch) $(head_commit)" "release/0.5.0 $v050"
if [ -e "$state" ]; then fail "rollback: state file kept"; else pass "rollback: state file removed"; fi

new_install 0.5.0
upgrade rollback
expect_code 1 "rollback without an upgrade"
expect_out "rollback without an upgrade: says so" "There is no upgrade to go back from"
expect_no_call "rollback without an upgrade: Scanopsis untouched" 'docker compose (up|stop|run)'

# --------------------------------------------------------------- failures

new_install 0.5.0
export STUB_BACKUP_FAIL=1
upgrade 0.6.0
expect_code 1 "backup fails"
expect_out "backup fails: says so" "The backup before the upgrade failed."
expect_unchanged "backup fails"

new_install 0.5.0
export STUB_MAKE_EXIT=2
upgrade 0.6.0
expect_code 1 "build fails"
expect_out "build fails: says so" "did not build"
expect_unchanged "build fails"

new_install 0.5.0
export STUB_BROKEN="scanopsis:v0.6.0"
upgrade 0.6.0
expect_code 1 "unattended failure"
expect_out "unattended failure: says why" "Scanopsis 0.6.0 did not start"
expect_order "unattended failure: goes back (stop, restore, image back, ref back, up)" \
  'compose up -d \| env=scanopsis:v0\.6\.0' \
  'compose stop scanopsis' \
  'admin restore --at-backup-schema scanopsis-backup-20261201T045651Z-manual-abcde1\.tar\.gz \| env=scanopsis:v0\.6\.0 state=yes image=scanopsis:v0\.6\.0$' \
  '^git switch -q release/0\.5\.0 \| env=scanopsis:v0\.5\.0' \
  'compose up -d \| env=scanopsis:v0\.5\.0 state=no'
expect_eq "unattended failure: .env names the old image" "$(env_image)" "scanopsis:v0.5.0"
expect_eq "unattended failure: clone back on release/0.5.0" "$(branch) $(head_commit)" "release/0.5.0 $v050"
if [ -e "$clone/deploy/compose/.upgrade-state" ]; then fail "unattended failure: state file kept"; else pass "unattended failure: state file removed"; fi
expect_out "unattended failure: old version runs again" "Scanopsis 0.5.0 runs again"

new_install 0.5.0
cat >"$clone/deploy/compose/.upgrade-state" <<EOF
FROM_VERSION=0.5.0
FROM_IMAGE=scanopsis:v0.5.0
FROM_REF=$v050
TO_VERSION=0.6.0
TO_IMAGE=scanopsis:v0.6.0
BACKUP=scanopsis-backup-20261201T045651Z-manual-abcde1.tar.gz
STARTED_AT=2026-12-01T04:56:40Z
EOF
upgrade 0.6.0
expect_code 1 "unfinished upgrade"
expect_out "unfinished upgrade: points to rollback" "An earlier upgrade to 0.6.0 did not finish"
expect_no_call "unfinished upgrade: no fetch" 'git fetch'

new_install 0.5.0
export STUB_SICK="scanopsis:v0.6.0" STUB_SLEEP=1
TIMEOUT=1
upgrade 0.6.0
expect_code 1 "wait times out"
expect_out "wait times out: says so" "Scanopsis 0.6.0 did not start: it did not answer within 1 second."
expect_order "wait times out: goes back" 'compose up -d \| env=scanopsis:v0\.6\.0' 'compose stop scanopsis' \
  'admin restore' '^git switch -q release/0\.5\.0 \| env=scanopsis:v0\.5\.0' 'compose up -d \| env=scanopsis:v0\.5\.0'
expect_eq "wait times out: .env names the old image" "$(env_image)" "scanopsis:v0.5.0"

new_install 0.5.0
export STUB_WRONG="scanopsis:v0.6.0"
upgrade 0.6.0
expect_code 1 "wrong version"
expect_out "wrong version: says so" "Scanopsis 0.6.0 did not start: it reports v0.5.9 instead of v0.6.0."
expect_order "wrong version: goes back" 'compose up -d \| env=scanopsis:v0\.6\.0' 'compose stop scanopsis' \
  'admin restore' '^git switch -q release/0\.5\.0 \| env=scanopsis:v0\.5\.0' 'compose up -d \| env=scanopsis:v0\.5\.0'
expect_eq "wrong version: clone back on release/0.5.0" "$(branch) $(head_commit)" "release/0.5.0 $v050"

new_install 0.5.0
export STUB_BAD_CONFIG="scanopsis:v0.6.0"
upgrade 0.6.0
expect_code 1 "new Compose files do not load"
expect_out "new Compose files do not load: shows the Compose error" "required variable SCANOPSIS_NEW_SETTING is missing a value"
expect_out "new Compose files do not load: says so" "The Compose files of 0.6.0 do not load here"
expect_order "new Compose files do not load: checks the project after up fails" \
  'compose up -d \| env=scanopsis:v0\.6\.0' 'compose config -q \| env=scanopsis:v0\.6\.0'
expect_eq "new Compose files do not load: .env names the old image" "$(env_image)" "scanopsis:v0.5.0"
expect_eq "new Compose files do not load: clone back on release/0.5.0" "$(branch) $(head_commit)" "release/0.5.0 $v050"
if [ -e "$clone/deploy/compose/.upgrade-state" ]; then fail "new Compose files do not load: state file kept"; else pass "new Compose files do not load: state file removed"; fi
expect_no_call "new Compose files do not load: no restore" 'admin restore'
expect_eq "new Compose files do not load: the old version still runs" "$(cat "$STUB_DIR/running")" "scanopsis:v0.5.0"

new_install 0.5.0
# The wait cannot see the container either, so it waits until the time limit.
export STUB_BROKEN="scanopsis:v0.6.0" STUB_BAD_CONFIG="scanopsis:v0.6.0" STUB_BAD_AFTER_UP=1 STUB_SLEEP=1
TIMEOUT=1
upgrade 0.6.0
expect_code 1 "Compose files stop loading before the way back"
expect_order "Compose files stop loading before the way back: checks the project after stop fails" \
  'compose stop scanopsis \| env=scanopsis:v0\.6\.0' 'compose config -q \| env=scanopsis:v0\.6\.0'
expect_out "Compose files stop loading before the way back: says to fix it and run rollback" \
  "docker compose cannot load the files of 0.6.0 now"
expect_out "Compose files stop loading before the way back: points to rollback" "scripts/upgrade.sh rollback"
if grep -q 'never started' "$out"; then
  fail "Compose files stop loading before the way back: claims 0.6.0 never started"
else
  pass "Compose files stop loading before the way back: no claim that 0.6.0 never started"
fi
expect_eq "Compose files stop loading before the way back: .env still names the new image" "$(env_image)" "scanopsis:v0.6.0"
expect_eq "Compose files stop loading before the way back: clone still on release/0.6.0" "$(branch) $(head_commit)" "release/0.6.0 $v060"
if [ -e "$clone/deploy/compose/.upgrade-state" ]; then pass "Compose files stop loading before the way back: state file kept"; else fail "Compose files stop loading before the way back: state file removed"; fi
expect_no_call "Compose files stop loading before the way back: no restore" 'admin restore'

# An interrupt right after .env was rewritten, before the start.
new_install 0.5.0
export STUB_KILL_AT_RM=scanopsis-env.
upgrade 0.6.0
expect_code 1 "interrupted after .env changed"
expect_out "interrupted after .env changed: says nothing was changed" "Interrupted. Nothing was changed"
expect_unchanged "interrupted after .env changed"

# An interrupt right after the clone was switched back on the way back.
new_install 0.5.0
export STUB_BROKEN="scanopsis:v0.6.0" STUB_KILL_AT_RM=.upgrade-state
upgrade 0.6.0
expect_code 1 "interrupted after the way back switched the clone"
expect_out "interrupted after the way back switched the clone: says how to start" "Start it in deploy/compose with docker compose up -d."
if grep -q 'upgrade.sh rollback' "$out"; then
  fail "interrupted after the way back switched the clone: points to rollback"
else
  pass "interrupted after the way back switched the clone: does not point to rollback"
fi
if [ -e "$clone/deploy/compose/.upgrade-state" ]; then fail "interrupted after the way back switched the clone: state file kept"; else pass "interrupted after the way back switched the clone: state file removed"; fi

# An interrupt while the wait runs a health check whose output goes to
# /dev/null: the message must still reach stderr.
new_install 0.5.0
export STUB_SICK="scanopsis:v0.6.0" STUB_KILL_AT_HEALTH="scanopsis:v0.6.0"
err=$dir/err.txt
code=0
(cd "$clone" && PATH="$bin:$PATH" SCANOPSIS_UPGRADE_TIMEOUT=30 "$shell" "$script" 0.6.0 </dev/null >"$out" 2>"$err") || code=$?
expect_code 1 "interrupted during the wait"
if grep -qF "scanopsis upgrade: Interrupted while Scanopsis 0.6.0 starts." "$err" &&
  grep -qF "To go back to 0.5.0, run: scripts/upgrade.sh rollback" "$err"; then
  pass "interrupted during the wait: the message is on stderr"
else
  fail "interrupted during the wait: stderr lacks the message"
  sed 's/^/     | /' "$err"
fi
if [ -e "$clone/deploy/compose/.upgrade-state" ]; then pass "interrupted during the wait: state file kept"; else fail "interrupted during the wait: state file removed"; fi
expect_eq "interrupted during the wait: .env names the new image" "$(env_image)" "scanopsis:v0.6.0"

# --------------------------------------------------- more edge cases

# A one-off container of docker compose run left behind is listed first.
new_install 0.5.0
export STUB_RUN_LEFTOVER=1
upgrade 0.6.0
expect_code 0 "leftover one-off container"
expect_eq "leftover one-off container: .env names the new image" "$(env_image)" "scanopsis:v0.6.0"

# A closed terminal (every write to stderr fails) and a signal during the
# build: the clean-up still puts the clone back.
new_install 0.5.0
export STUB_KILL_AT_MAKE=1
code=0
(cd "$clone" && PATH="$bin:$PATH" SCANOPSIS_UPGRADE_TIMEOUT=30 "$shell" "$script" 0.6.0 </dev/null >"$out" 2</dev/null) || code=$?
expect_code 1 "interrupted with a closed terminal"
expect_unchanged "interrupted with a closed terminal"

# The clone is not on the running version (an earlier run was cut short): the
# way back is the tag of the running version, not HEAD.
new_install 0.5.0
"$real_git" -C "$clone" fetch -q --depth 1 origin release/0.6.0:release/0.6.0 tag v0.6.0
"$real_git" -C "$clone" switch -q release/0.6.0
upgrade 0.6.0
expect_code 0 "clone not on the running version"
expect_eq "clone not on the running version: FROM_REF is v0.5.0" \
  "$(sed -n 's/^FROM_REF=//p' "$clone/deploy/compose/.upgrade-state")" "$v050"

new_install 0.5.0
"$real_git" -C "$clone" tag -d v0.5.0 >/dev/null
upgrade 0.6.0
expect_code 1 "no tag of the running version"
expect_out "no tag of the running version: says so" "The clone has no tag v0.5.0"
expect_no_call "no tag of the running version: no fetch" 'git fetch'

# rollback when the new version is stopped: the current data is backed up
# first all the same.
new_install 0.5.0
upgrade 0.6.0
expect_code 0 "rollback with the new version stopped: upgrade"
: >"$CALLS"
: >"$STUB_DIR/running"
upgrade rollback
expect_code 0 "rollback with the new version stopped"
expect_order "rollback with the new version stopped: backup first" \
  'admin backup --note before going back to 0\.5\.0 \| env=scanopsis:v0\.6\.0 state=yes image=scanopsis:v0\.6\.0$' \
  'admin restore --at-backup-schema scanopsis-backup-20261201T045651Z-manual-abcde1\.tar\.gz' \
  'compose up -d \| env=scanopsis:v0\.5\.0'
expect_out "rollback with the new version stopped: names the copy" "they stay in the backup scanopsis-backup-20261201T045652Z-manual-abcde2.tar.gz"

new_install 0.5.0
upgrade 0.6.0
expect_code 0 "rollback with a failing backup: upgrade"
: >"$CALLS"
export STUB_BROKEN="scanopsis:v0.6.0" STUB_BACKUP_FAIL=1
upgrade rollback
expect_code 1 "rollback with a failing backup"
expect_out "rollback with a failing backup: says so" "The backup of the current data failed."
expect_no_call "rollback with a failing backup: nothing stopped or restored" 'compose (stop|up)|admin restore'
expect_eq "rollback with a failing backup: .env still names the new image" "$(env_image)" "scanopsis:v0.6.0"
if [ -e "$clone/deploy/compose/.upgrade-state" ]; then pass "rollback with a failing backup: state file kept"; else fail "rollback with a failing backup: state file removed"; fi

# An interrupt during the trial of the old version: .env and the clone go
# back to the new version, the state file stays.
new_install 0.5.0
upgrade 0.6.0
expect_code 0 "interrupted during the trial: upgrade"
: >"$CALLS"
export STUB_BAD_CONFIG="scanopsis:v0.6.0" STUB_KILL_AT_HEALTH="scanopsis:v0.6.0"
"$real_rm" -f "$STUB_DIR/killed"
upgrade rollback
expect_code 1 "interrupted during the trial"
expect_out "interrupted during the trial: says so" "Interrupted. deploy/compose/.env and the clone are back as they were, on 0.6.0"
expect_eq "interrupted during the trial: .env names the new image" "$(env_image)" "scanopsis:v0.6.0"
expect_eq "interrupted during the trial: clone on release/0.6.0" "$(branch) $(head_commit)" "release/0.6.0 $v060"
if [ -e "$clone/deploy/compose/.upgrade-state" ]; then pass "interrupted during the trial: state file kept"; else fail "interrupted during the trial: state file removed"; fi

# A write of .env that fails halfway leaves .env as it was, and the message
# names the copy.
new_install 0.5.0
before=$("$real_cat" "$clone/deploy/compose/.env")
export STUB_ENV_WRITE_FAILS=1
upgrade 0.6.0
expect_code 1 "failed .env write"
expect_out "failed .env write: names the copy" "deploy/compose/.env.before-upgrade is a copy of .env from before this run."
expect_eq "failed .env write: .env is whole" "$("$real_cat" "$clone/deploy/compose/.env")" "$before"
expect_unchanged "failed .env write"

# --------------------------------------------------- rollback edge cases

# interrupted_upgrade: the clone and .env on 0.6.0 and a state file, while
# 0.5.0 still runs (an upgrade stopped before docker compose up -d).
interrupted_upgrade() {
  new_install 0.5.0
  "$real_git" -C "$clone" fetch -q --depth 1 origin release/0.6.0:release/0.6.0 tag v0.6.0
  "$real_git" -C "$clone" switch -q release/0.6.0
  printf 'SCANOPSIS_IMAGE=scanopsis:v0.6.0\nSCANOPSIS_PUBLIC_URL=https://scanopsis.example.com\n' >"$clone/deploy/compose/.env"
  cat >"$clone/deploy/compose/.upgrade-state" <<EOF
FROM_VERSION=0.5.0
FROM_IMAGE=scanopsis:v0.5.0
FROM_REF=$v050
TO_VERSION=0.6.0
TO_IMAGE=scanopsis:v0.6.0
BACKUP=scanopsis-backup-20261201T045651Z-manual-abcde1.tar.gz
STARTED_AT=2026-12-01T04:56:40Z
EOF
}

interrupted_upgrade
upgrade rollback
expect_code 0 "rollback while the old version still runs"
expect_out "rollback while the old version still runs: says so" "Scanopsis 0.5.0, the version from before the upgrade, still runs"
expect_unchanged "rollback while the old version still runs"
expect_no_call "rollback while the old version still runs: no backup or restore" 'admin (restore|backup)'

interrupted_upgrade
export STUB_BAD_CONFIG="scanopsis:v0.6.0"
upgrade rollback
expect_code 0 "rollback when the new Compose files do not load"
expect_out "rollback when the new Compose files do not load: says the old version runs" "Scanopsis 0.5.0, the version from before the upgrade, still runs"
expect_unchanged "rollback when the new Compose files do not load"
expect_no_call "rollback when the new Compose files do not load: no backup or restore" 'admin (restore|backup)'

# After a successful upgrade the Compose files stop loading: the way back
# must not forget the backup.
new_install 0.5.0
upgrade 0.6.0
expect_code 0 "rollback when the files stop loading after the upgrade: upgrade"
: >"$CALLS"
export STUB_BAD_CONFIG="scanopsis:v0.6.0"
upgrade rollback
expect_code 1 "rollback when the files stop loading after the upgrade"
expect_out "rollback when the files stop loading after the upgrade: says to fix it and run rollback" \
  "docker compose cannot load the files of 0.6.0 now"
expect_eq "rollback when the files stop loading after the upgrade: .env still names the new image" "$(env_image)" "scanopsis:v0.6.0"
expect_eq "rollback when the files stop loading after the upgrade: clone still on release/0.6.0" "$(branch) $(head_commit)" "release/0.6.0 $v060"
if [ -e "$clone/deploy/compose/.upgrade-state" ]; then pass "rollback when the files stop loading after the upgrade: state file kept"; else fail "rollback when the files stop loading after the upgrade: state file removed"; fi
expect_no_call "rollback when the files stop loading after the upgrade: Scanopsis untouched" 'docker compose (up|stop|run)'
expect_eq "rollback when the files stop loading after the upgrade: 0.6.0 still runs" "$(cat "$STUB_DIR/running")" "scanopsis:v0.6.0"

interrupted_upgrade
export STUB_MISSING_IMAGES="scanopsis:v0.6.0"
upgrade rollback
expect_code 1 "rollback without the new image"
expect_out "rollback without the new image: says so" "The image scanopsis:v0.6.0 is not on this host any more"
expect_no_call "rollback without the new image: Scanopsis untouched" 'docker compose (up|stop|run)'

# ------------------------------------------- the bootstrap from 0.5.0

# The command exactly as docs/versions.md gives it.
bootstrap=$(grep -E '^git fetch --depth 1 origin tag v[0-9.]+ && f=\$\(mktemp\)' "$here/../docs/versions.md" || true)
if [ -n "$bootstrap" ]; then pass "bootstrap: found in docs/versions.md"; else fail "bootstrap: not found in docs/versions.md"; fi
new_install 0.5.0
code=0
(cd "$clone" && PATH="$bin:$PATH" SCANOPSIS_UPGRADE_TIMEOUT=30 sh -c "$bootstrap" </dev/null >"$out" 2>&1) || code=$?
expect_code 0 "bootstrap"
if grep -q 'Handing over' "$out"; then fail "bootstrap: handed over a second time"; else pass "bootstrap: no second hand-over"; fi
# The version the documented command installs, the newest one.
bootstrap_to=$(printf '%s\n' "$bootstrap" | sed -E 's/^git fetch --depth 1 origin tag v([0-9.]+) .*/\1/')
expect_eq "bootstrap: .env names the new image" "$(env_image)" "scanopsis:v$bootstrap_to"
expect_call "bootstrap: makes its temporary file" '^mktemp '
if [ -z "$(ls -A "$TMPDIR")" ]; then pass "bootstrap: no temporary file left"; else fail "bootstrap: left $(ls -A "$TMPDIR")"; fi

# --------------------------------------------------------------- hand-over

new_install 0.6.0
upgrade 0.7.0
expect_code 0 "hand-over"
expect_call "hand-over: reads the target's script" 'git show v0\.7\.0:scripts/upgrade\.sh'
expect_call "hand-over: the target's script runs with --handover" '^target script: --handover 0\.7\.0$'
expect_eq "hand-over: one fetch" "$(grep -c '^git fetch' "$CALLS")" "1"
expect_eq "hand-over: .env names the new image" "$(env_image)" "scanopsis:v0.7.0"
if [ -z "$(ls -A "$TMPDIR")" ]; then pass "hand-over: no temporary file left"; else fail "hand-over: left $(ls -A "$TMPDIR")"; fi

exit "$fails"
