#!/usr/bin/env bats
# home/dot_zsh/functions.zsh repo(): with no local project it falls back to the
# remote-projects file and attaches via grofe (on PATH, else ~/.local/lib/grofe/grofe).

bats_require_minimum_version 1.5.0

setup() {
  unset TMUX GROFE
  command -v zsh >/dev/null || skip "zsh not installed"
  ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  H="$BATS_TEST_TMPDIR/home"
  mkdir -p "$H/.local/state/athome" "$H/.local/lib/grofe"
  printf 'widget\tacme-dev\twork\t/srv/widget\n' >"$H/.local/state/athome/remote-projects"
  printf '#!/bin/sh\nprintf "%%s\\n" "$@"\n' >"$H/.local/lib/grofe/grofe"
  chmod 0755 "$H/.local/lib/grofe/grofe"
}

@test "repo falls back to ~/.local/lib/grofe/grofe for a remote project" {
  HOME="$H" PATH="/usr/bin:/bin" run zsh -c 'source "$1"; repo widget' _ "$ROOT/home/dot_zsh/functions.zsh"
  [ "$status" -eq 0 ]
  output=$(printf "%s\n" "$output" | tail -n 8)
  [ "$output" = "$(printf -- '-r\nacme-dev\nnew-session\n-A\n-s\nwidget\n-c\n/srv/widget')" ]
}

@test "docs: the ownership table lists exactly the user-file rows, registries.conf and ~/.zprofile" {
  # shellcheck disable=SC2088 # the literal paths of the docs table
  expected='~/.zshrc ~/.zshenv ~/.ssh/config ~/.gitconfig ~/.config/git/config ~/.config/tmux/tmux.conf
~/.config/ghostty/config ~/.config/canopy/user.conf ~/.aws/config ~/.config/grofe/config.toml
~/.config/grofe/user.toml ~/.config/mise/config.toml ~/.config/jj/config.toml
~/.config/containers/containers.conf ~/.config/direnv/direnvrc
~/.config/containers/registries.conf ~/.zprofile'
  # The first column of the table under "What athome owns vs what you own": one backticked path per line.
  got="$(awk '/^## What athome owns vs what you own/ { on = 1; next } on && /^## / { exit }
    on && /^\| / && !/^\| (Your file|---)/ { split($0, c, "|"); print c[2] }' "$ROOT/docs/customizing.md" |
    grep -o '`[^`]*`' | tr -d '`' | sort)"
  want="$(printf '%s\n' $expected | sort)"
  [ "$got" = "$want" ] || {
    diff <(printf '%s\n' "$want") <(printf '%s\n' "$got") >&2
    return 1
  }
}
