#!/usr/bin/env bats
# run_after_33-lifecycle-plugin: clone, register and install the lifecycle plugin
# once, with fake claude and git on PATH that log their arguments.

bats_require_minimum_version 1.5.0

load helpers/isolate

render() {
  cat >"$TMP/cfg.toml" <<TOML
[data]
  machineType    = "personal"
  include_agents = $1
  agents_repo    = "example/agents"
TOML
  chezmoi --source "$ROOT/home" --config "$TMP/cfg.toml" execute-template \
    <"$ROOT/home/.chezmoiscripts/run_after_33-lifecycle-plugin.sh.tmpl" >"$TMP/lifecycle.sh"
}

setup() {
  unset ATHOME_CI ATHOME_FOLLOWUP_LOG
  ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  command -v chezmoi >/dev/null || skip "chezmoi not installed"
  TMP="$BATS_TEST_TMPDIR"
  CHEZMOI="$(command -v chezmoi)"
  render true
  isolate_user_config "$TMP/home"
  bin="$HOME/.local/bin"
  mkdir -p "$bin"
  cat >"$bin/claude" <<'SH'
#!/usr/bin/env bash
echo "claude $*" >>"$HOME/calls.log"
case "$*" in
  "plugin list --json") cat "$HOME/installed" 2>/dev/null || echo "[]" ;;
  "plugin marketplace list") cat "$HOME/markets" 2>/dev/null || true ;;
esac
SH
  cat >"$bin/git" <<'SH'
#!/usr/bin/env bash
echo "git $*" >>"$HOME/calls.log"
[ "$1" = clone ] && mkdir -p "${@: -1}/.git"
SH
  chmod +x "$bin/claude" "$bin/git"
  export PATH="/usr/bin:/bin"
}

@test "lifecycle plugin: clones, adds the marketplace and installs on a fresh machine" {
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  [ -d "$HOME/personal/lifecycle/.git" ]
  grep -qx "git clone -q git@github.com:morrieinmaas/lifecycle.git $HOME/personal/lifecycle" "$HOME/calls.log"
  grep -qx "claude plugin marketplace add $HOME/personal/lifecycle" "$HOME/calls.log"
  grep -qx "claude plugin install lifecycle@lifecycle-local" "$HOME/calls.log"
}

@test "lifecycle plugin: does nothing once it is installed" {
  echo '[{"id": "lifecycle@lifecycle-local"}]' >"$HOME/installed"
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  [ "$(cat "$HOME/calls.log")" = "claude plugin list --json" ]
}

@test "lifecycle plugin: keeps an existing clone and marketplace" {
  mkdir -p "$HOME/personal/lifecycle/.git"
  echo "  ❯ lifecycle-local" >"$HOME/markets"
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  run ! grep -qE "^git |marketplace add" "$HOME/calls.log"
  grep -qx "claude plugin install lifecycle@lifecycle-local" "$HOME/calls.log"
}

@test "lifecycle plugin: no-op without the claude CLI" {
  rm "$HOME/.local/bin/claude"
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  [ ! -e "$HOME/calls.log" ]
}

@test "lifecycle plugin: --no-agents renders a script that does nothing" {
  PATH="$(dirname "$CHEZMOI"):$PATH" render false
  run bash "$TMP/lifecycle.sh"
  [ "$status" -eq 0 ]
  [ ! -e "$HOME/calls.log" ]
}
