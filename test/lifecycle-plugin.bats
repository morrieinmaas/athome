#!/usr/bin/env bats
# run_after_33-lifecycle-plugin: clone, register and install the lifecycle plugin
# once, with fake claude, git and gh on PATH that log their arguments.

bats_require_minimum_version 1.5.0

load helpers/isolate

# render <include_agents> <lifecycle_repo>
render() {
  cat >"$TMP/cfg.toml" <<TOML
[data]
  machineType    = "personal"
  include_agents = $1
  lifecycle_repo = "$2"
TOML
  "$CHEZMOI" --source "$ROOT/home" --config "$TMP/cfg.toml" execute-template \
    <"$ROOT/home/.chezmoiscripts/run_after_33-lifecycle-plugin.sh.tmpl" >"$TMP/lifecycle.sh"
}

fake() {
  printf '#!/usr/bin/env bash\necho "%s $*" >>"$HOME/calls.log"\n%s\n' "$1" "$2" >"$bin/$1"
  chmod +x "$bin/$1"
}

setup() {
  unset ATHOME_CI
  ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  CHEZMOI="$(command -v chezmoi)" || skip "chezmoi not installed"
  TMP="$BATS_TEST_TMPDIR"
  render true example/lifecycle
  isolate_user_config "$TMP/home"
  export ATHOME_FOLLOWUP_LOG="$HOME/followup.log"
  dir="$HOME/.local/share/lifecycle"
  bin="$HOME/.local/bin"
  mkdir -p "$bin"
  fake claude 'case "$*" in
  "plugin list --json") cat "$HOME/installed" 2>/dev/null || echo "[]" ;;
  "plugin marketplace list") cat "$HOME/markets" 2>/dev/null || true ;;
  "plugin marketplace add"*) [ ! -e "$HOME/add-fails" ] ;;
esac'
  fake git 'case "$1" in
  clone) [ ! -e "$HOME/clone-fails" ] && mkdir -p "${@: -1}/.git" ;;
  config) exit 1 ;;
esac'
  export PATH="/usr/bin:/bin"
}

@test "lifecycle plugin: clones over ssh, adds the marketplace and installs" {
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  [ -d "$dir/.git" ]
  grep -qx "git clone -q git@github.com:example/lifecycle.git $dir" "$HOME/calls.log"
  grep -qx "claude plugin marketplace add $dir" "$HOME/calls.log"
  grep -qx "claude plugin install lifecycle@lifecycle-local" "$HOME/calls.log"
  [[ "$output" == *"installed from $dir"* ]]
}

@test "lifecycle plugin: with gh logged in, clones over https with gh as credential helper" {
  fake gh 'true'
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  grep -qx "gh auth setup-git" "$HOME/calls.log"
  grep -qx "git clone -q https://github.com/example/lifecycle.git $dir" "$HOME/calls.log"
}

@test "lifecycle plugin: does nothing once it is installed" {
  echo '[{"id": "lifecycle@lifecycle-local"}]' >"$HOME/installed"
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  [ "$(cat "$HOME/calls.log")" = "claude plugin list --json" ]
}

@test "lifecycle plugin: keeps an existing clone and marketplace" {
  mkdir -p "$dir/.git"
  echo "  ❯ lifecycle-local" >"$HOME/markets"
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  run ! grep -qE "^git |marketplace add" "$HOME/calls.log"
  grep -qx "claude plugin install lifecycle@lifecycle-local" "$HOME/calls.log"
}

@test "lifecycle plugin: a failed clone is a follow-up, not a failed apply" {
  touch "$HOME/clone-fails"
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  grep -q "couldn't clone example/lifecycle" "$ATHOME_FOLLOWUP_LOG"
  run ! grep -q "marketplace add\|plugin install" "$HOME/calls.log"
}

@test "lifecycle plugin: a failed marketplace add is a follow-up and skips the install" {
  touch "$HOME/add-fails"
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  grep -q "couldn't add $dir as a marketplace" "$ATHOME_FOLLOWUP_LOG"
  run ! grep -q "plugin install" "$HOME/calls.log"
}

@test "lifecycle plugin: no-op without the claude CLI" {
  rm "$bin/claude"
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  [ ! -e "$HOME/calls.log" ]
}

@test "lifecycle plugin: --no-agents renders a script that does nothing" {
  render false example/lifecycle
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  [ ! -e "$HOME/calls.log" ]
}

@test "lifecycle plugin: agents on with an empty lifecycleRepo does nothing" {
  render true ""
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  [ ! -e "$HOME/calls.log" ]
}
