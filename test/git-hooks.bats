#!/usr/bin/env bats
# athome's global git hooks (core.hooksPath) hand over to the repo's own hook, so
# a repo that ships .git/hooks/pre-commit keeps it. Everything runs in a temp HOME
# with a gitleaks stub on PATH that logs each call.

bats_require_minimum_version 1.5.0

load helpers/isolate

setup() {
  unset TMUX GROFE ATHOME_CI SKIP_GIT_HOOKS
  ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  command -v git >/dev/null || skip "git not installed"
  TMP="$BATS_TEST_TMPDIR"
  isolate_user_config "$TMP/home"
  export MARKER="$TMP/marker" LEAKS_LOG="$TMP/gitleaks.log"
  HOOKS="$HOME/.config/git/hooks"
  mkdir -p "$HOOKS" "$TMP/bin"
  cp "$ROOT/home/dot_config/git/hooks/executable_pre-commit" "$HOOKS/pre-commit"
  cp "$ROOT/home/dot_config/git/hooks/executable_commit-msg" "$HOOKS/commit-msg"
  chmod 0755 "$HOOKS/pre-commit" "$HOOKS/commit-msg"
  printf '#!/bin/sh\necho scan >>"$LEAKS_LOG"\n' >"$TMP/bin/gitleaks"
  chmod 0755 "$TMP/bin/gitleaks"
  PATH="$TMP/bin:$PATH"
  printf '[user]\n\tname = T\n\temail = t@example.org\n[core]\n\thooksPath = %s\n[init]\n\tdefaultBranch = main\n' "$HOOKS" >"$HOME/.gitconfig"
  : >"$MARKER"
  git init -q "$TMP/repo"
}

commit() {
  printf '%s\n' "$2" >"$1/f.txt"
  git -C "$1" add f.txt
  git -C "$1" commit -q -m "feat: $2"
}

@test "git hooks: the repo's own pre-commit runs in a plain clone and in a worktree" {
  printf '#!/bin/sh\necho ran >>"$MARKER"\n' >"$TMP/repo/.git/hooks/pre-commit"
  chmod 0755 "$TMP/repo/.git/hooks/pre-commit"
  commit "$TMP/repo" one
  [ "$(wc -l <"$MARKER" | tr -d ' ')" -eq 1 ]
  git -C "$TMP/repo" worktree add -q -b other "$TMP/wt"
  commit "$TMP/wt" two
  [ "$(wc -l <"$MARKER" | tr -d ' ')" -eq 2 ]
}

@test "git hooks: a repo hook that is athome's own pre-commit does not run it twice" {
  ln -s "$HOOKS/pre-commit" "$TMP/repo/.git/hooks/pre-commit"
  run commit "$TMP/repo" one
  [ "$status" -eq 0 ]
  [ "$(wc -l <"$LEAKS_LOG" | tr -d ' ')" -eq 1 ]
}
