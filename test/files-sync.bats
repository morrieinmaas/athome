#!/usr/bin/env bats
# The chezmoi side of non-destructive config: the run_after sync hook, the
# retire script, the nvim ignore rule and the backup helper. Scripts run with
# HOME set to a temp dir; templates are rendered, never applied.

bats_require_minimum_version 1.5.0

setup() {
  unset TMUX GROFE ATHOME_CI ATHOME_FILES_DRIVEN ATHOME_BACKUP_DIR
  ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  command -v chezmoi >/dev/null || skip "chezmoi not installed"
  TMP="$BATS_TEST_TMPDIR"
  H="$TMP/home"
  mkdir -p "$H" "$TMP/bin"
  printf '[data]\n  machineType = "personal"\n' >"$TMP/personal.toml"
  CALLS="$TMP/calls"
}

# render_script <name>: the script as chezmoi would run it, printed as a path.
render_script() {
  local base="$ROOT/home/.chezmoiscripts/$1" out="$TMP/$1.rendered"
  if [ -f "$base.tmpl" ]; then
    HOME="$H" chezmoi --source "$ROOT/home" --config "$TMP/personal.toml" execute-template <"$base.tmpl" >"$out"
  elif [ -f "$base" ]; then
    cp "$base" "$out"
  else
    echo "missing script home/.chezmoiscripts/$1" >&2
    return 1
  fi
  chmod 0755 "$out"
  printf '%s' "$out"
}

# stub_athome <dir> [exit code]: an athome that records its arguments.
stub_athome() {
  mkdir -p "$1"
  printf '#!/bin/sh\nprintf "%%s\\n" "$*" >>"%s"\nexit %s\n' "$CALLS" "${2:-0}" >"$1/athome"
  chmod 0755 "$1/athome"
}

# succeeded: the last `run` exited 0; its output is shown when it did not.
succeeded() {
  [ "$status" -eq 0 ] || {
    printf '%s\n' "$output" >&2
    return 1
  }
}

# hook [VAR=value...]: run the sync hook; HOOK_PATH is its PATH, by default one with no athome.
hook() {
  local script
  script="$(render_script run_after_07-files-sync.sh)" || return 1
  env HOME="$H" PATH="${HOOK_PATH:-/usr/bin:/bin}" "$@" "$script"
}

@test "files sync hook: an athome on PATH is run as files sync --non-interactive" {
  stub_athome "$TMP/bin"
  HOOK_PATH="$TMP/bin:/usr/bin:/bin" run hook
  succeeded
  [ "$(cat "$CALLS")" = "files sync --non-interactive" ]
}

@test "files sync hook: an athome only in ~/.local/bin is found" {
  stub_athome "$H/.local/bin"
  run ! sh -c 'PATH=/usr/bin:/bin command -v athome'
  run hook
  succeeded
  [ "$(cat "$CALLS")" = "files sync --non-interactive" ]
}

@test "files sync hook: ATHOME_FILES_DRIVEN=1 skips the sync" {
  stub_athome "$TMP/bin"
  HOOK_PATH="$TMP/bin:/usr/bin:/bin" run hook ATHOME_FILES_DRIVEN=1
  succeeded
  [ ! -e "$CALLS" ]
}

@test "files sync hook: with no athome it says so and still exits 0" {
  run hook
  succeeded
  [[ "$output" == *'athome not on PATH: run "athome files sync" to update your config files'* ]]
}

@test "files sync hook: a failing sync (75) is reported and still exits 0" {
  stub_athome "$TMP/bin" 75
  HOOK_PATH="$TMP/bin:/usr/bin:/bin" run hook
  succeeded
  [[ "$output" == *'athome files sync exited 75: run it again'* ]]
}

@test "retire script: ~/.config/yazi moves to the run's backup folder" {
  mkdir -p "$H/.config/yazi"
  printf 'y\n' >"$H/.config/yazi/x"
  script="$(render_script run_before_04-retire-targets.sh)"
  HOME="$H" PATH=/usr/bin:/bin ATHOME_BACKUP_DIR="$TMP/b" "$script"
  [ "$(cat "$TMP/b/.config/yazi/x")" = "y" ]
  [ ! -e "$H/.config/yazi" ]
}

@test "retire script: nvim's lazy files move only when the tree carries .athome" {
  mkdir -p "$H/.config/nvim/lua/config"
  : >"$H/.config/nvim/lua/config/lazy.lua"
  : >"$H/.config/nvim/lazy-lock.json"
  script="$(render_script run_before_04-retire-targets.sh)"
  HOME="$H" PATH=/usr/bin:/bin ATHOME_BACKUP_DIR="$TMP/b" "$script"
  [ -e "$H/.config/nvim/lazy-lock.json" ]
  : >"$H/.config/nvim/.athome"
  HOME="$H" PATH=/usr/bin:/bin ATHOME_BACKUP_DIR="$TMP/b" "$script"
  [ ! -e "$H/.config/nvim/lazy-lock.json" ]
  [ -e "$TMP/b/.config/nvim/lazy-lock.json" ]
  [ -e "$TMP/b/.config/nvim/lua/config/lazy.lua" ]
}

nvim_ignored() {
  HOME="$H" chezmoi --source "$ROOT/home" --config "$TMP/personal.toml" execute-template \
    <"$ROOT/home/.chezmoiignore" | grep -qxF '.config/nvim/**'
}

@test "nvim: a foreign ~/.config/nvim is ignored, a marked or absent one is not" {
  [ -e "$ROOT/home/dot_config/nvim/empty_dot_athome" ]
  mkdir -p "$H/.config/nvim"
  printf -- '-- mine\n' >"$H/.config/nvim/init.lua"
  nvim_ignored
  : >"$H/.config/nvim/.athome"
  ! nvim_ignored
  rm -rf "$H/.config/nvim"
  ! nvim_ignored
}

@test "athome_backup: two calls in one script share one folder and keep the relative path" {
  mkdir -p "$H/.config"
  printf 'x\n' >"$H/.config/x"
  printf 'y\n' >"$H/.config/y"
  run env HOME="$H" PATH=/usr/bin:/bin sh -c '. "$1"; athome_backup "$HOME/.config/x"; athome_backup "$HOME/.config/y"' sh "$ROOT/home/.chezmoitemplates/backup.sh"
  succeeded
  dirs=("$H"/.local/state/athome/backup/*)
  [ "${#dirs[@]}" -eq 1 ]
  [[ "$(basename "${dirs[0]}")" =~ ^[0-9]{8}T[0-9]{6}Z(-[0-9]+)?$ ]]
  [ "$(cat "${dirs[0]}/.config/x")" = "x" ]
  [ "$(cat "${dirs[0]}/.config/y")" = "y" ]
  [ ! -e "$H/.config/x" ]
}

@test "athome_backup: nothing to move makes no folder" {
  run env HOME="$H" PATH=/usr/bin:/bin sh -c '. "$1"; athome_backup "$HOME/.config/none"' sh "$ROOT/home/.chezmoitemplates/backup.sh"
  succeeded
  [ ! -e "$H/.local/state/athome/backup" ]
}

@test "athome_backup_copy: keeps the file, never overwrites an earlier backup" {
  mkdir -p "$H/etc"
  printf 'one\n' >"$H/etc/conf"
  run env HOME="$H" PATH=/usr/bin:/bin ATHOME_BACKUP_DIR="$TMP/b" sh -c \
    '. "$1"; athome_backup_copy "$HOME/etc/conf"; printf "two\n" >"$HOME/etc/conf"; athome_backup_copy "$HOME/etc/conf"' sh "$ROOT/home/.chezmoitemplates/backup.sh"
  succeeded
  [ "$(cat "$H/etc/conf")" = "two" ]
  [ "$(cat "$TMP/b/etc/conf")" = "one" ]
  [ "$(cat "$TMP/b/etc/conf.1")" = "two" ]
}

@test "athome_backup_copy: a failed copy returns non-zero" {
  printf 'x\n' >"$H/f"
  run env HOME="$H" PATH=/usr/bin:/bin ATHOME_BACKUP_DIR=/dev/null/b sh -c '. "$1"; athome_backup_copy "$HOME/f"' sh "$ROOT/home/.chezmoitemplates/backup.sh"
  [ "$status" -ne 0 ]
}

@test "athome_backup: an unwritable backup base fails instead of looping" {
  [ "$(id -u)" -ne 0 ] || skip "root can write anywhere"
  mkdir -p "$H/.local/state/athome/backup" "$H/.config"
  printf 'x\n' >"$H/.config/x"
  chmod 0500 "$H/.local/state/athome/backup"
  run timeout 10 env HOME="$H" PATH=/usr/bin:/bin:/usr/local/bin sh -c '. "$1"; athome_backup "$HOME/.config/x"' sh "$ROOT/home/.chezmoitemplates/backup.sh"
  chmod 0700 "$H/.local/state/athome/backup"
  [ "$status" -ne 0 ] && [ "$status" -ne 124 ]
  [ -e "$H/.config/x" ]
}
