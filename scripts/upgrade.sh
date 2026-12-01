#!/bin/sh
# Copyright 2026 Siyam Sarker
# SPDX-License-Identifier: Apache-2.0
#
# Upgrade a Docker Compose installation of Scanopsis to a newer version, or go
# back to the version that ran before the last upgrade. Run it in the root
# folder of the clone. docs/versions.md explains each step.
#
# The clone's script fetches the new version and hands over to that version's
# script, so the script that upgrades is always the new version's. Its
# arguments and the state file are therefore kept by every later version.
#
# Everything runs inside main, called on the last line: the shell has read the
# whole file before the clone switches to another version and replaces it.
set -eu

repo_url=https://github.com/siyamsarker/scanopsis
module_line="module github.com/siyamsarker/scanopsis"
min_version=0.5.0
compose_rel=deploy/compose
state_rel=$compose_rel/.upgrade-state

usage() {
  cat <<'EOF'
Usage:
  scripts/upgrade.sh [--yes] X.Y.Z     upgrade to version X.Y.Z, for example 0.6.0
  scripts/upgrade.sh [--yes] rollback  go back to the version that ran before
                                       the last upgrade, with its backup
  scripts/upgrade.sh --help            show this help

Run it in the root folder of the Scanopsis clone, the installation that runs
with Docker Compose in deploy/compose. It checks the installation, fetches
release/X.Y.Z, builds scanopsis:vX.Y.Z, backs up the database, switches
deploy/compose/.env to the new image and waits until the new version answers.
If the new version does not start, it offers to go back.

Options:
  --yes   Do not ask. If the new version does not start, go back at once.
          The same applies when standard input is not a terminal.

Environment:
  SCANOPSIS_UPGRADE_TIMEOUT  seconds to wait for the new version to answer
                             (default 900); database changes run first
  SCANOPSIS_UPGRADE_REMOTE   git remote or URL to fetch versions from
                             (default origin)

Exit status: 0 done, 1 stopped or failed, 2 wrong usage.
EOF
}

# ------------------------------------------------------------------ output

say() { printf '%s\n' "$@"; }

# stop <what happened> [<what to do>...]: print to stderr and exit 1.
stop() {
  printf 'scanopsis upgrade: %s\n' "$1" >&2
  shift
  for line in "$@"; do printf '%s\n' "$line" >&2; done
  exit 1
}

usage_error() {
  printf 'scanopsis upgrade: %s\n' "$1" >&2
  printf 'Run scripts/upgrade.sh --help for the usage.\n' >&2
  exit 2
}

# ask <question>: 0 for yes. The default answer is no.
ask() {
  printf '%s [y/N] ' "$1"
  answer=
  read -r answer || answer=
  case $answer in [yY] | [yY][eE][sS]) return 0 ;; esac
  return 1
}

# ask_default_yes <question>: 0 for yes, also for an empty answer.
ask_default_yes() {
  printf '%s [Y/n] ' "$1"
  answer=
  read -r answer || answer=
  case $answer in [nN] | [nN][oO]) return 1 ;; esac
  return 0
}

# duration <seconds>: "15 minutes" or "90 seconds".
duration() {
  if [ "$1" -ge 120 ] && [ $(($1 % 60)) -eq 0 ]; then
    printf '%s minutes' $(($1 / 60))
  else
    if [ "$1" -eq 1 ]; then printf '1 second'; else printf '%s seconds' "$1"; fi
  fi
}

# ----------------------------------------------------------------- values

is_version() {
  case $1 in '' | *[!0-9.]*) return 1 ;; esac
  printf '%s\n' "$1" | grep -Eqx '(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'
}

# version_cmp <a> <b>: prints -1, 0 or 1.
version_cmp() {
  awk -v a="$1" -v b="$2" 'BEGIN {
    split(a, x, "."); split(b, y, ".")
    for (i = 1; i <= 3; i++) {
      if (x[i] + 0 < y[i] + 0) { print -1; exit }
      if (x[i] + 0 > y[i] + 0) { print 1; exit }
    }
    print 0
  }'
}

is_image() {
  case $1 in '' | *[!A-Za-z0-9._/:@-]*) return 1 ;; esac
}

is_backup_name() {
  case $1 in '' | *[!A-Za-z0-9._-]* | .*) return 1 ;; esac
}

is_commit() {
  case $1 in '' | *[!0-9a-f]*) return 1 ;; esac
  [ ${#1} -eq 40 ] || [ ${#1} -eq 64 ]
}

# backup_time <file name>: "2026-12-01 04:56 UTC" from the name of a backup
# file, else the start of the upgrade.
backup_time() {
  t=$(printf '%s\n' "$1" | sed -n 's/^scanopsis-backup-\([0-9]\{4\}\)\([0-9]\{2\}\)\([0-9]\{2\}\)T\([0-9]\{2\}\)\([0-9]\{2\}\)[0-9]\{2\}Z-.*/\1-\2-\3 \4:\5 UTC/p')
  if [ -n "$t" ]; then say "$t"; else say "$s_started_at"; fi
}

# ------------------------------------------------------ clone and .env

# find_root: the current folder must be the root of a Scanopsis clone.
find_root() {
  top=$(git rev-parse --show-toplevel 2>/dev/null) || top=
  root=$(pwd -P)
  if [ -z "$top" ] || [ "$top" != "$root" ] || [ ! -f "$compose_rel/compose.yaml" ] ||
    ! grep -qx "$module_line" go.mod 2>/dev/null; then
    stop "Run this command in the root folder of your Scanopsis clone, the folder that holds go.mod and deploy/compose." \
      "For example: cd /path/to/scanopsis && scripts/upgrade.sh 0.6.0"
  fi
  compose_dir=$root/$compose_rel
  env_file=$compose_dir/.env
  env_copy=$compose_dir/.env.before-upgrade
  state_file=$root/$state_rel
}

env_image() {
  sed -n 's/^SCANOPSIS_IMAGE=//p' "$env_file" | tail -n 1 |
    sed -e 's/[[:space:]]#.*//' -e 's/[[:space:]]*$//' -e "s/^[\"']//" -e "s/[\"']\$//"
}

# set_env_image <image>: change SCANOPSIS_IMAGE in .env, keeping the file
# itself (owner, mode) and every other line. The first change of a run keeps
# a copy of .env as it was in .env.before-upgrade, and a write that fails
# halfway puts .env back from that copy.
set_env_image() {
  if [ -z "$env_copied" ]; then
    cp -p "$env_file" "$env_copy" || return 1
    env_copied=1
  fi
  env_tmp=$(mktemp "${TMPDIR:-/tmp}/scanopsis-env.XXXXXX") || return 1
  if sed "s|^SCANOPSIS_IMAGE=.*|SCANOPSIS_IMAGE=$1|" "$env_file" >"$env_tmp"; then
    if cat "$env_tmp" >"$env_file"; then
      rm -f "$env_tmp"
      return 0
    fi
    cat "$env_copy" >"$env_file" 2>/dev/null || :
  fi
  rm -f "$env_tmp"
  return 1
}

env_hint="deploy/compose/.env.before-upgrade is a copy of .env from before this run."

# check_clean: tracked files without local changes, so that switching
# versions replaces nothing of yours and the image gets a clean version.
check_clean() {
  changed=$(git status --porcelain --untracked-files=no | cut -c4-)
  [ -n "$changed" ] || return 0
  first=$(printf '%s\n' "$changed" | head -n 1)
  list=$(printf '%s\n' "$changed" | paste -sd ' ' -)
  stop "Your clone has local changes to files that a version switch replaces: $list" \
    "Keep a copy and undo the change, for example:" \
    "  cp $first ../$(basename "$first").mine && git restore $first" \
    "Carry the change over again afterwards (a Compose change better into deploy/compose/compose.override.yaml, which no version replaces), then run this command again."
}

# check_installation: everything the upgrade and the way back need before
# they talk to Docker.
check_installation() {
  find_root
  [ -f "$env_file" ] || stop "deploy/compose/.env is missing." \
    "This command upgrades an installation that runs with Docker Compose in deploy/compose, set up as docs/getting-started.md describes."
  [ -w "$env_file" ] || stop "deploy/compose/.env is not writable for you." \
    "Run this command as the user who manages the installation."
  current_image=$(env_image)
  [ -n "$current_image" ] || stop "deploy/compose/.env has no SCANOPSIS_IMAGE line." \
    "Add the image that runs now, for example SCANOPSIS_IMAGE=scanopsis:v$min_version, then run this command again."
  is_image "$current_image" || stop "SCANOPSIS_IMAGE in deploy/compose/.env is not an image name: $current_image" \
    "Set it to the image that runs now, for example SCANOPSIS_IMAGE=scanopsis:v$min_version, then run this command again."
  check_clean
  docker compose version >/dev/null 2>&1 || stop "docker compose does not work here." \
    "This command needs Docker with the Compose plugin, as the installation does, and access to the Docker daemon."
}

# switch_back <commit> <version>: put the clone back on the version branch
# when it is still at that commit, else on the commit itself.
switch_back() {
  if [ "$(git rev-parse -q --verify "refs/heads/release/$2" 2>/dev/null)" = "$1" ]; then
    git switch -q "release/$2"
  else
    git switch -q --detach "$1"
  fi
}

# put_back: the old version was never stopped. Put .env and the clone back
# on it and forget the upgrade. Only for cases where the new version provably
# never started: otherwise the backup must be restored.
put_back() {
  if ! set_env_image "$s_from_image" || ! switch_back "$s_from_ref" "$s_from_version"; then
    stop "Could not put deploy/compose/.env and the clone back on $s_from_version." \
      "The output above shows why. Set SCANOPSIS_IMAGE=$s_from_image in deploy/compose/.env and run git switch release/$s_from_version, then delete $state_rel." \
      "$env_hint"
  fi
  rm -f "$state_file"
}

# stop_not_loading: docker compose up -d failed because the Compose files of
# the new version do not load here (docker compose printed why), so the new
# version never started and the old one was never stopped.
stop_not_loading() {
  put_back
  phase=
  stop "The Compose files of $s_to_version do not load here (the Compose error is above), so $s_to_version never started and $s_from_version was not stopped." \
    "Nothing was changed: deploy/compose/.env and the clone are back on $s_from_version." \
    "Add the setting the error names to deploy/compose/.env, or compare deploy/compose with the new version (git diff HEAD v$s_to_version -- deploy/compose), then run this command again."
}

# stop_cannot_load: the Compose files stopped loading after the new version
# may have started. Change nothing and keep the state file: the way back
# still has to restore the backup.
stop_cannot_load() {
  stop "docker compose cannot load the files of $s_to_version now (the error is above)." \
    "Nothing was changed by the way back yet. Fix that in deploy/compose/.env, for example add the setting the error names, then run: scripts/upgrade.sh rollback"
}

# ----------------------------------------------------------------- Docker

compose() { (cd "$compose_dir" && docker compose "$@"); }

# admin_run <image> <admin arguments...>: a one-off container of <image> with
# the installation's secrets and folders. The image's entrypoint is the
# scanopsis binary, so the command starts with "admin".
admin_run() {
  run_image=$1
  shift
  (cd "$compose_dir" && SCANOPSIS_IMAGE=$run_image docker compose run --rm --no-deps -T scanopsis admin "$@")
}

# container_state: the state of the server's own container. docker compose
# ps also lists one-off containers of docker compose run (named
# <project>-scanopsis-run-<id>), for example one left by an interrupted
# backup; they are skipped.
container_state() {
  compose ps --all --format '{{.Name}} {{.State}}' scanopsis 2>/dev/null |
    awk '$1 !~ /-run-/ { print $2; exit }'
}

is_healthy() {
  compose exec -T scanopsis /scanopsis healthcheck >/dev/null 2>&1
}

# probe_version: the version tag of the running server, such as v0.5.0, or
# nothing.
probe_version() {
  compose exec -T scanopsis /scanopsis -version 2>/dev/null |
    sed -n 's/^scanopsis \(v[^ ]*\) .*/\1/p' | head -n 1
}

show_last_log() {
  say "" "The last lines of the Scanopsis log:"
  compose logs --no-log-prefix --tail 30 scanopsis 2>&1 || true
  say ""
}

# show_migrations: print the migration log lines that arrived since the last
# call.
show_migrations() {
  lines=$(compose logs --no-log-prefix --since "$since" scanopsis 2>/dev/null |
    grep -E 'applying migration|applied migration') || lines=
  [ -n "$lines" ] || return 0
  count=$(printf '%s\n' "$lines" | wc -l | tr -d ' ')
  if [ "$count" -gt "$shown" ]; then
    printf '%s\n' "$lines" | sed -n "$((shown + 1)),\$p"
    shown=$count
  fi
}

# wait_ready <version>: wait until the server answers its health check. A
# stopped or restarting container fails at once; migrations run before the
# server listens, so Docker's own health status is no guide. Sets
# wait_problem when it fails.
wait_ready() {
  wait_problem=
  shown=0
  deadline=$(($(date +%s) + timeout))
  say "Waiting for Scanopsis $1 to answer, for up to $(duration "$timeout"). Database changes run first; their log lines show here."
  while :; do
    if is_healthy; then
      show_migrations
      return 0
    fi
    show_migrations
    st=$(container_state)
    case $st in exited | restarting | dead)
      wait_problem="its container is $st."
      return 1
      ;;
    esac
    if [ "$(date +%s)" -ge "$deadline" ]; then
      wait_problem="it did not answer within $(duration "$timeout")."
      return 1
    fi
    sleep 5
  done
}

# check_version <version>: the running server reports v<version>.
check_version() {
  tag=$(probe_version)
  [ "$tag" = "v$1" ] && return 0
  wait_problem="it reports ${tag:-no version} instead of v$1."
  return 1
}

# make_backup <image> <note>: a backup like Back up now, made by a one-off
# container of <image>. Sets backup_name.
make_backup() {
  backup_out=$(admin_run "$1" backup --note "$2") || return 1
  backup_name=$(printf '%s\n' "$backup_out" | sed -n 's/^Backup written: //p' | tail -n 1)
  is_backup_name "$backup_name" && return 0
  say "$backup_out"
  return 1
}

# ------------------------------------------------------------ state file

write_state() {
  (
    umask 077
    cat >"$state_file.tmp" <<EOF
FROM_VERSION=$s_from_version
FROM_IMAGE=$s_from_image
FROM_REF=$s_from_ref
TO_VERSION=$s_to_version
TO_IMAGE=$s_to_image
BACKUP=$s_backup
STARTED_AT=$s_started_at
EOF
  ) && chmod 600 "$state_file.tmp" && mv "$state_file.tmp" "$state_file"
}

# read_state: KEY=value lines, read as text, never run.
read_state() {
  s_from_version='' s_from_image='' s_from_ref='' s_to_version='' s_to_image='' s_backup='' s_started_at=''
  while IFS= read -r line || [ -n "$line" ]; do
    case $line in
    FROM_VERSION=*) s_from_version=${line#*=} ;;
    FROM_IMAGE=*) s_from_image=${line#*=} ;;
    FROM_REF=*) s_from_ref=${line#*=} ;;
    TO_VERSION=*) s_to_version=${line#*=} ;;
    TO_IMAGE=*) s_to_image=${line#*=} ;;
    BACKUP=*) s_backup=${line#*=} ;;
    STARTED_AT=*) s_started_at=${line#*=} ;;
    esac
  done <"$state_file"
  if ! is_version "$s_from_version" || ! is_version "$s_to_version" ||
    ! is_image "$s_from_image" || ! is_image "$s_to_image" ||
    ! is_commit "$s_from_ref" || ! is_backup_name "$s_backup"; then
    stop "$state_rel is incomplete or damaged." \
      "Go back by hand, as docs/versions.md describes under \"Roll back to the previous version\", then delete the file."
  fi
}

# ------------------------------------------------------------- interrupts

phase=
# shellcheck disable=SC2329 # called by the trap in main
on_interrupt() {
  trap - INT TERM HUP
  # A closed terminal makes every write fail; the clean-up below must run
  # anyway, so no failure ends the handler early.
  set +e
  # The signal may arrive during a call whose output goes to /dev/null, such
  # as is_healthy: that redirection is still in effect here. Go back to the
  # output the script started with (saved in main) before saying anything.
  exec 1>&8 2>&9
  printf '\n' >&2 2>/dev/null || :
  case $phase in
  trial)
    if set_env_image "$trial_image" && end_trial; then
      stop "Interrupted. deploy/compose/.env and the clone are back as they were, on $s_to_version; nothing else was changed." \
        "To go back to $s_from_version, run: scripts/upgrade.sh rollback"
    fi
    stop "Interrupted. deploy/compose/.env or the clone could not be put back on $s_to_version." \
      "Set SCANOPSIS_IMAGE=$trial_image in deploy/compose/.env and run git switch release/$s_to_version, then run: scripts/upgrade.sh rollback" \
      "$env_hint"
    ;;
  switched | state)
    if [ "$phase" = state ]; then
      [ "$(env_image)" = "$s_from_image" ] || set_env_image "$s_from_image" || true
      rm -f "$state_file"
    fi
    if switch_back "$s_from_ref" "$s_from_version"; then
      stop "Interrupted. Nothing was changed: the clone is back on $s_from_version and Scanopsis $s_from_version still runs."
    fi
    stop "Interrupted. Scanopsis $s_from_version still runs, but the clone could not be switched back." \
      "Switch it with: git switch release/$s_from_version"
    ;;
  started)
    stop "Interrupted while Scanopsis $s_to_version starts." \
      "To go back to $s_from_version, run: scripts/upgrade.sh rollback"
    ;;
  going_back)
    stop "Interrupted during the way back to $s_from_version." \
      "To finish it, run: scripts/upgrade.sh rollback"
    ;;
  back)
    rm -f "$state_file"
    stop "Interrupted while Scanopsis $s_from_version starts after the way back." \
      "The data, deploy/compose/.env and the clone are back on $s_from_version. Start it in deploy/compose with docker compose up -d."
    ;;
  *) stop "Interrupted. Nothing was changed." ;;
  esac
}

# ------------------------------------------------------------ the way back

# go_back: stop, restore the backup at its schema with the new image, set the
# old image, switch the clone back, start and check the old version.
go_back() {
  phase=going_back
  say "Stopping Scanopsis."
  if ! compose stop scanopsis; then
    compose config -q || stop_cannot_load
    stop "Could not stop Scanopsis." \
      "Stop it in deploy/compose with docker compose stop scanopsis, then run: scripts/upgrade.sh rollback"
  fi
  say "Restoring $s_backup at the database schema of $s_from_version."
  if ! restore_out=$(admin_run "$s_to_image" restore --at-backup-schema "$s_backup") ||
    ! printf '%s\n' "$restore_out" | grep -q '^Restored '; then
    [ -z "${restore_out:-}" ] || say "$restore_out"
    stop "The way back stopped: the backup $s_backup could not be restored." \
      "The output above shows why. Scanopsis is stopped, and deploy/compose/.env and the clone are still on $s_to_version." \
      "Fix the cause, then run: scripts/upgrade.sh rollback"
  fi
  say "$restore_out"
  set_env_image "$s_from_image" || stop "Could not set SCANOPSIS_IMAGE=$s_from_image in deploy/compose/.env." \
    "The data is restored and Scanopsis is stopped. Fix the file's permissions or free disk space, then run: scripts/upgrade.sh rollback" \
    "$env_hint"
  switch_back "$s_from_ref" "$s_from_version" || stop "Could not switch the clone back to $s_from_version." \
    "The data is restored and deploy/compose/.env names $s_from_image. The output above shows why the switch failed." \
    "Switch it with git switch release/$s_from_version, then start Scanopsis in deploy/compose with docker compose up -d."
  phase=back
  rm -f "$state_file"
  say "Starting Scanopsis $s_from_version."
  since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  wait_problem=
  if ! compose up -d || ! wait_ready "$s_from_version" || ! check_version "$s_from_version"; then
    show_last_log
    stop "Scanopsis $s_from_version did not start after the way back: ${wait_problem:-docker compose up -d failed.}" \
      "The data of the backup is restored, and deploy/compose/.env and the clone are back on $s_from_version." \
      "The log above shows why; docker compose logs scanopsis in deploy/compose shows more."
  fi
  phase=
  say "" "Scanopsis $s_from_version runs again, with the data of the backup from $(backup_time "$s_backup")."
  say "Please tell us what went wrong: $repo_url/issues"
}

# fail_upgrade <problem>: the new version did not start or is not the
# expected one. Ask, or go back at once when nobody can answer.
fail_upgrade() {
  printf 'scanopsis upgrade: Scanopsis %s did not start: %s\n' "$s_to_version" "$1" >&2
  show_last_log
  if [ "$unattended" = 1 ]; then
    say "Going back to $s_from_version, because nobody can answer here."
  elif ! ask_default_yes "Go back to $s_from_version now?"; then
    phase=
    stop "Scanopsis $s_to_version is left as it is." \
      "To go back to $s_from_version later, run: scripts/upgrade.sh rollback"
  fi
  go_back
  exit 1
}

# ----------------------------------------------------------------- upgrade

# check_unfinished: a state file whose new version does not run is left by
# an upgrade that did not finish. A finished one is replaced.
check_unfinished() {
  [ -f "$state_file" ] || return 0
  read_state
  [ "$running_version" != "$s_to_version" ] || return 0
  stop "An earlier upgrade to $s_to_version did not finish ($state_rel)." \
    "Go back to $s_from_version first with scripts/upgrade.sh rollback, then run this command again."
}

check_running() {
  hint=
  [ ! -f "$state_file" ] ||
    hint="If an upgrade with this command did not finish, go back with scripts/upgrade.sh rollback instead."
  st=$(container_state)
  [ "$st" = running ] || stop "Scanopsis is not running${st:+ (its container is $st)}." \
    "Start it in deploy/compose with docker compose up -d, wait until docker compose ps shows it as healthy, then run this command again." \
    ${hint:+"$hint"}
  is_healthy || stop "Scanopsis runs but does not answer its health check." \
    "docker compose logs scanopsis in deploy/compose shows why. Fix that first: the upgrade starts with a backup of a working installation." \
    ${hint:+"$hint"}
  tag=$(probe_version)
  [ -n "$tag" ] || stop "Could not read the version of the running Scanopsis." \
    "docker compose exec scanopsis /scanopsis -version in deploy/compose prints it; check that it works."
  running_version=${tag#v}
  is_version "$running_version" || stop "Scanopsis runs a development build ($tag), not a published version." \
    "This command upgrades installations of a published version only."
}

check_target() {
  if [ "$(version_cmp "$running_version" "$min_version")" -lt 0 ]; then
    stop "Scanopsis $running_version runs here. This command upgrades from $min_version or later." \
      "Upgrade to $min_version by hand first, as docs/versions.md describes, then run this command."
  fi
  case $(version_cmp "$target" "$running_version") in
  0) stop "Scanopsis $target is already running." ;;
  -1) stop "Scanopsis $target is older than the running $running_version." \
    "This command does not go back to older versions. To undo the last upgrade, run: scripts/upgrade.sh rollback" ;;
  esac
  to_image=scanopsis:v$target
  [ "$current_image" != "$to_image" ] || stop "deploy/compose/.env already names $to_image, but Scanopsis $running_version runs." \
    "Set SCANOPSIS_IMAGE to the image that runs now, then run this command again."
  docker image inspect "$current_image" >/dev/null 2>&1 || stop "The image in deploy/compose/.env, $current_image, is not on this host, so there would be no way back." \
    "Set SCANOPSIS_IMAGE to the image that runs now, or build it again as docs/versions.md describes, then run this command again."
}

# find_from_ref: the commit of the running version, where every way back puts
# the clone. The clone itself may be elsewhere, for example after an
# interrupted run, so the tag decides, not HEAD.
find_from_ref() {
  from_ref=$(git rev-parse -q --verify "refs/tags/v$running_version^{commit}" 2>/dev/null) || from_ref=
  [ -n "$from_ref" ] || stop "The clone has no tag v$running_version, the version that runs, so a way back would not know where to put the clone." \
    "Fetch the tag with git fetch --depth 1 origin tag v$running_version, then run this command again."
}

fetch_version() {
  remote=${SCANOPSIS_UPGRADE_REMOTE:-origin}
  say "Fetching version $target from $remote."
  set -- "$remote"
  [ "$(git rev-parse --is-shallow-repository)" = true ] && set -- --depth 1 "$@"
  if [ "$(git symbolic-ref -q --short HEAD || true)" != "release/$target" ]; then
    set -- "$@" "release/$target:release/$target"
  fi
  git fetch "$@" tag "v$target" || stop "Could not fetch version $target from $remote." \
    "Check that the version exists ($repo_url/branches) and that this host reaches it, then run this command again. Nothing was changed."
}

# hand_over: run the new version's script, unless this is that script.
hand_over() {
  next=$(mktemp "${TMPDIR:-/tmp}/scanopsis-upgrade.XXXXXX") || stop "Could not create a temporary file."
  if ! git show "v$target:scripts/upgrade.sh" >"$next" 2>/dev/null; then
    rm -f "$next"
    stop "Version $target has no upgrade command." \
      "Upgrade by hand, as docs/versions.md describes. Nothing was changed."
  fi
  if cmp -s "$next" "$0"; then
    rm -f "$next"
    return 0
  fi
  say "Handing over to the upgrade command of version $target."
  if [ "$yes" = 1 ]; then
    exec sh "$next" --handover --yes "$target"
  fi
  exec sh "$next" --handover "$target"
}

show_changes() {
  say "" "Changes to the Compose files from $running_version to $target (lines with + are new):"
  if git diff --quiet "$from_ref" "v$target" -- "$compose_rel"; then
    say "(none)"
  else
    git --no-pager diff "$from_ref" "v$target" -- "$compose_rel"
  fi
  say "" "Add the new settings you need to deploy/compose/.env; .env, the secrets and the data stay as they are." \
    "Read what changes from $running_version first: $repo_url/blob/release/$target/docs/versions.md#from-$(printf '%s' "$running_version" | tr -d .)" ""
}

upgrade_main() {
  check_installation
  check_running
  check_unfinished
  check_target
  find_from_ref
  if [ "$handover" = 0 ]; then
    fetch_version
    hand_over
  fi
  git rev-parse -q --verify "refs/tags/v$target" >/dev/null || stop "Version $target is not in this clone." \
    "Run scripts/upgrade.sh $target without --handover."

  say "Scanopsis $running_version runs here. Upgrading to $target."
  show_changes
  if [ "$unattended" = 0 ] && ! ask "Upgrade to $target now? Scanopsis $running_version keeps running while the image builds and the backup is made."; then
    stop "Stopped. Nothing was changed."
  fi

  s_from_version=$running_version s_from_image=$current_image s_from_ref=$from_ref
  s_to_version=$target s_to_image=$to_image

  phase=switched
  say "Switching the clone to release/$target."
  git switch -q "release/$target" || {
    phase=
    stop "Could not switch the clone to release/$target." "The output above shows why. Nothing was changed."
  }
  if [ "$(git rev-parse HEAD)" != "$(git rev-parse "v$target^{commit}")" ]; then
    switch_back "$s_from_ref" "$s_from_version"
    phase=
    stop "The branch release/$target in this clone is not at the tag v$target." \
      "Delete the branch with git branch -D release/$target, then run this command again. Nothing was changed."
  fi

  say "Building the image $to_image. This takes a few minutes."
  if ! make image "IMAGE=$to_image"; then
    switch_back "$s_from_ref" "$s_from_version"
    phase=
    stop "The image $to_image did not build." \
      "The output above shows why. Nothing was changed: the clone is back on $s_from_version and Scanopsis $s_from_version still runs."
  fi

  say "Backing up the database with $to_image while $s_from_version still runs."
  if ! make_backup "$to_image" "before the upgrade to $target"; then
    switch_back "$s_from_ref" "$s_from_version"
    phase=
    stop "The backup before the upgrade failed." \
      "The output above shows why. Nothing was changed: the clone is back on $s_from_version and Scanopsis $s_from_version still runs."
  fi
  s_backup=$backup_name
  say "Backup written: $s_backup (in deploy/compose/backups, also listed on the Backups page)."

  s_started_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  phase=state
  if ! write_state; then
    rm -f "$state_file.tmp"
    switch_back "$s_from_ref" "$s_from_version"
    phase=
    stop "Could not write $state_rel." \
      "Nothing was changed: the clone is back on $s_from_version and Scanopsis $s_from_version still runs."
  fi
  if ! set_env_image "$to_image"; then
    rm -f "$state_file"
    switch_back "$s_from_ref" "$s_from_version"
    phase=
    stop "Could not set SCANOPSIS_IMAGE=$to_image in deploy/compose/.env." \
      "Nothing was changed: the clone is back on $s_from_version and Scanopsis $s_from_version still runs." \
      "$env_hint"
  fi
  phase=started

  say "Starting Scanopsis $target."
  since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  if ! compose up -d; then
    compose config -q || stop_not_loading
    fail_upgrade "docker compose up -d failed."
  fi
  wait_ready "$target" || fail_upgrade "$wait_problem"
  check_version "$target" || fail_upgrade "$wait_problem"
  phase=

  say "" "Scanopsis $target runs." \
    "The clone is on release/$target and deploy/compose/.env names $to_image." \
    "The backup from before the upgrade is $s_backup in deploy/compose/backups." \
    "The image $s_from_image stays on this host as the way back. To go back to $s_from_version with that backup, run:" \
    "  scripts/upgrade.sh rollback"
}

# ---------------------------------------------------------------- rollback

# try_old_version: the Compose files of the new version do not load. If the
# upgrade stopped before the new version started, the old one still runs:
# point .env and the clone at it on trial, and keep that only when the old
# version answers. Otherwise put both back as they were, keep the state file
# and stop, because the way back has to restore the backup.
# end_trial: the clone back where try_old_version found it.
end_trial() {
  if [ -n "$trial_branch" ]; then
    git switch -q "$trial_branch"
  else
    git switch -q --detach "$trial_ref"
  fi
}

try_old_version() {
  trial_image=$(env_image)
  trial_ref=$(git rev-parse HEAD)
  trial_branch=$(git symbolic-ref -q --short HEAD || true)
  phase=trial
  if set_env_image "$s_from_image" && switch_back "$s_from_ref" "$s_from_version" &&
    is_healthy && [ "$(probe_version)" = "v$s_from_version" ]; then
    rm -f "$state_file"
    phase=
    say "The Compose files of $s_to_version do not load here (the error is above), and $s_from_version answers."
    old_still_runs
    exit 0
  fi
  if ! set_env_image "$trial_image" || ! end_trial; then
    phase=
    stop "Could not put deploy/compose/.env and the clone back on $s_to_version." \
      "The output above shows why. Set SCANOPSIS_IMAGE=$trial_image in deploy/compose/.env and run git switch release/$s_to_version, then fix the Compose error and run: scripts/upgrade.sh rollback" \
      "$env_hint"
  fi
  phase=
  stop_cannot_load
}

old_still_runs() {
  say "Scanopsis $s_from_version, the version from before the upgrade, still runs, so there is nothing to restore." \
    "deploy/compose/.env and the clone are back on $s_from_version, and the upgrade is forgotten."
}

rollback_main() {
  check_installation
  [ -f "$state_file" ] || stop "There is no upgrade to go back from: $state_rel does not exist." \
    "An upgrade with this command writes it, and a finished way back removes it. To go back by hand, see docs/versions.md."
  read_state
  docker image inspect "$s_from_image" >/dev/null 2>&1 || stop "The image $s_from_image is not on this host any more, so there is no way back." \
    "Build it again as docs/versions.md describes under \"Roll back to the previous version\", then run this command again."
  docker image inspect "$s_to_image" >/dev/null 2>&1 || stop "The image $s_to_image is not on this host any more; the way back restores the backup with it." \
    "Build it again in the clone, on release/$s_to_version, with make image IMAGE=$s_to_image, then run this command again."

  if ! compose config -q; then
    try_old_version
  fi

  tag=
  if is_healthy; then
    tag=$(probe_version)
    if [ "$tag" = "v$s_from_version" ]; then
      put_back
      old_still_runs
      return 0
    fi
    [ "$tag" = "v$s_to_version" ] || stop "The running Scanopsis reports ${tag:-no version}, not v$s_to_version from the last upgrade ($state_rel)." \
      "If you changed the version by hand since, go back by hand as docs/versions.md describes, and delete $state_rel."
  fi

  # Whatever runs, keep a copy of the data first: the way back restores the
  # backup from before the upgrade, and everything since would be lost.
  kept=
  say "Backing up the current data first, so that nothing since the upgrade is lost."
  if make_backup "$s_to_image" "before going back to $s_from_version"; then
    kept=$backup_name
    say "Backup written: $kept (in deploy/compose/backups)."
  elif [ "$unattended" = 1 ]; then
    stop "The backup of the current data failed." \
      "The output above shows why. Nothing was changed. Fix the cause, then run: scripts/upgrade.sh rollback" \
      "If the database is stopped, start it first: docker compose up -d db in deploy/compose, or your own PostgreSQL."
  elif ! ask "The backup of the current data failed (the output above shows why). Go back to $s_from_version anyway, losing the changes since the upgrade?"; then
    stop "Stopped. Nothing was changed." \
      "Fix the cause of the failed backup, then run: scripts/upgrade.sh rollback"
  fi

  say "" "This goes back to Scanopsis $s_from_version with the backup from $(backup_time "$s_backup") ($s_backup), made before the upgrade to $s_to_version."
  if [ -n "$kept" ]; then
    say "Scans and changes since then are not in it; they stay in the backup $kept."
  else
    say "Scans and changes since then are not in it, and there is no copy of them."
  fi
  if [ "$unattended" = 0 ] && ! ask "Go back to $s_from_version now?"; then
    stop "Stopped. Nothing was changed${kept:+ apart from the new backup}."
  fi
  go_back
}

# -------------------------------------------------------------------- main

main() {
  yes=0 handover=0 target='' have_target=0 env_copied=
  for arg in "$@"; do
    case $arg in
    --help | -h)
      usage
      return 0
      ;;
    --yes) yes=1 ;;
    --handover) handover=1 ;;
    -*) usage_error "Unknown option $arg." ;;
    *)
      [ "$have_target" = 0 ] || usage_error "Give one version, for example 0.6.0."
      target=$arg have_target=1
      ;;
    esac
  done
  if [ "$target" != rollback ] && ! is_version "$target"; then
    usage_error "Give the version as three numbers, for example 0.6.0."
  fi

  # A temporary copy that an older version's script handed over to.
  if [ "$handover" = 1 ]; then
    case $0 in */scanopsis-upgrade.??????) rm -f "$0" ;; esac
  fi

  timeout=${SCANOPSIS_UPGRADE_TIMEOUT:-900}
  case $timeout in '' | *[!0-9]* | 0*) usage_error "SCANOPSIS_UPGRADE_TIMEOUT must be a whole number of seconds from 1, without leading zeros, got \"$timeout\"." ;; esac
  [ ${#timeout} -le 7 ] || usage_error "SCANOPSIS_UPGRADE_TIMEOUT must be at most 9999999 seconds, got \"$timeout\"."

  unattended=0
  if [ "$yes" = 1 ] || [ ! -t 0 ]; then unattended=1; fi

  # Only .env decides the image of the installation.
  unset SCANOPSIS_IMAGE

  exec 8>&1 9>&2
  trap on_interrupt INT TERM HUP
  if [ "$target" = rollback ]; then
    rollback_main
  else
    upgrade_main
  fi
}

main "$@"; exit
