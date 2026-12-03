#!/usr/bin/env bats
# test/helpers/isolate.bash: a test never sees the user's own git or mise setup.

bats_require_minimum_version 1.5.0

load helpers/isolate

@test "isolate: git config handed over through the environment is dropped" {
  command -v git >/dev/null || skip "git not installed"
  export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/nonexistent
  export GIT_CONFIG_PARAMETERS="'user.name=leak'"
  [ "$(git config --get core.hooksPath)" = /nonexistent ]
  isolate_user_config "$BATS_TEST_TMPDIR/home"
  run git config --get core.hooksPath
  [ "$status" -eq 1 ]
  run git config --get user.name
  [ "$status" -eq 1 ]
}

@test "isolate: the temp HOME's own ~/.gitconfig is still read" {
  command -v git >/dev/null || skip "git not installed"
  isolate_user_config "$BATS_TEST_TMPDIR/home"
  printf '[user]\n\tname = fixture\n' >"$HOME/.gitconfig"
  [ "$(git config --get user.name)" = fixture ]
}

@test "isolate: HOME, the cwd and mise stay inside the temp dir" {
  export MISE_CONFIG_DIR=/elsewhere
  isolate_user_config "$BATS_TEST_TMPDIR/home"
  [ "$HOME" = "$BATS_TEST_TMPDIR/home" ]
  [ "$PWD" = "$(cd "$HOME" && pwd)" ]
  [ "$MISE_CONFIG_DIR" = "$HOME/.config/mise" ]
}
