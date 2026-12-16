#!/usr/bin/env bats
# run_onchange_after_34-claude-vim-mode: set "editorMode": "vim" in ~/.claude.json
# only when the key is absent, never overriding a user's choice.

bats_require_minimum_version 1.5.0

load helpers/isolate

setup() {
  unset ATHOME_CI
  ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  CHEZMOI="$(command -v chezmoi)" || skip "chezmoi not installed"
  command -v jq >/dev/null || skip "jq not installed"
  TMP="$BATS_TEST_TMPDIR"
  printf '[data]\n  machineType = "personal"\n  include_agents = true\n' >"$TMP/cfg.toml"
  "$CHEZMOI" --source "$ROOT/home" --config "$TMP/cfg.toml" execute-template \
    <"$ROOT/home/.chezmoiscripts/run_onchange_after_34-claude-vim-mode.sh.tmpl" >"$TMP/vim.sh"
  isolate_user_config "$TMP/home"
}

@test "vim mode: missing file is created with vim" {
  run bash "$TMP/vim.sh"
  [ "$status" -eq 0 ]
  [ "$(jq -c . "$HOME/.claude.json")" = '{"editorMode":"vim"}' ]
}

@test "vim mode: adds the key and keeps the other keys" {
  echo '{"numStartups":7,"projects":{"/x":{"a":1}}}' >"$HOME/.claude.json"
  run bash "$TMP/vim.sh"
  [ "$status" -eq 0 ]
  [ "$(jq -c . "$HOME/.claude.json")" = '{"numStartups":7,"projects":{"/x":{"a":1}},"editorMode":"vim"}' ]
}

@test "vim mode: an existing editorMode is left alone" {
  echo '{"editorMode":"normal"}' >"$HOME/.claude.json"
  run bash "$TMP/vim.sh"
  [ "$status" -eq 0 ]
  [ "$(/bin/cat "$HOME/.claude.json")" = '{"editorMode":"normal"}' ]
}

@test "vim mode: invalid JSON is untouched and warned about" {
  echo '{not json' >"$HOME/.claude.json"
  run bash "$TMP/vim.sh"
  [ "$status" -eq 0 ]
  [ "$(/bin/cat "$HOME/.claude.json")" = '{not json' ]
  [[ "$output" == *"not valid JSON"* ]]
}

@test "vim mode: finds jq through the mise shims dir" {
  mkdir -p "$HOME/.local/share/mise/shims"
  ln -s "$(command -v jq)" "$HOME/.local/share/mise/shims/jq"
  PATH="/usr/bin:/bin" run /bin/sh "$TMP/vim.sh"
  [ "$status" -eq 0 ]
  [ "$(/bin/cat "$HOME/.claude.json")" = '{"editorMode":"vim"}' ]
}
