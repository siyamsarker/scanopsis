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

cat >"$bin/make" <<'EOF'
#!/bin/sh
"$STUB_BIN/record" make "$@"
exit "${STUB_MAKE_EXIT:-0}"
EOF

cat >"$bin/sleep" <<'EOF'
#!/bin/sh
exit 0
EOF

# docker plays a Compose installation. $STUB_DIR/running holds the image of
# the running container (empty: stopped). An image listed in STUB_BROKEN
# keeps restarting; one listed in STUB_SICK runs but does not answer its
# health check.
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
case $sub in
version) echo "Docker Compose version v5.7.1" ;;
ps)
  if [ -z "$running" ]; then echo exited; elif broken "$running"; then echo restarting; else echo running; fi
  ;;
exec)
  [ -n "$running" ] || { echo "service \"scanopsis\" is not running" >&2; exit 1; }
  while [ "$1" != /scanopsis ]; do shift; done
  shift
  case $1 in
  healthcheck) if sick "$running"; then exit 1; fi ;;
  -version)
    if [ -n "${STUB_VERSION_LINE:-}" ]; then
      echo "$STUB_VERSION_LINE"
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
up) echo "${SCANOPSIS_IMAGE:-$env_image}" >"$STUB_DIR/running" ;;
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
# release/0.6.0 with this script, and release/0.7.0 with a copy that records
# how it was started (to see the hand-over).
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
  export STUB_CLONE=$clone STUB_DIR=$dir/stub STUB_BIN=$bin REAL_GIT=$real_git CALLS=$dir/calls.log
  : >"$CALLS"
  out=$dir/out.txt
  unset STUB_BROKEN STUB_SICK STUB_BACKUP_FAIL STUB_VERSION_LINE STUB_MAKE_EXIT STUB_MISSING_IMAGES SCANOPSIS_UPGRADE_REMOTE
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
expect_call "upgrade: state is written before .env changes" 'docker compose up -d \| env=scanopsis:v0\.6\.0 state=yes'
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

# --------------------------------------------------------------- hand-over

new_install 0.6.0
upgrade 0.7.0
expect_code 0 "hand-over"
expect_call "hand-over: reads the target's script" 'git show v0\.7\.0:scripts/upgrade\.sh'
expect_call "hand-over: the target's script runs with --handover" '^target script: --handover 0\.7\.0$'
expect_eq "hand-over: one fetch" "$(grep -c '^git fetch' "$CALLS")" "1"
expect_eq "hand-over: .env names the new image" "$(env_image)" "scanopsis:v0.7.0"

exit "$fails"
