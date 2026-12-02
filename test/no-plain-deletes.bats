#!/usr/bin/env bats
# A config target under $HOME is never deleted outright: it moves to the run's
# backup folder. Every rm -rf, rm -f, os.Remove and os.RemoveAll in the chezmoi
# scripts and in non-test internal/ code must match an entry of
# test/fixtures/allowed-deletes.txt ("<file>:<ERE matched against the line>").

bats_require_minimum_version 1.5.0

setup() {
  ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  ALLOWED="$ROOT/test/fixtures/allowed-deletes.txt"
}

# scan <root>: print file:line:text of every delete the fixture does not allow.
scan() {
  local root="$1" hit rel line text entry f p ok
  grep -rnE '(^|[^a-zA-Z_])rm +-[a-zA-Z]*[rf]|os\.Remove(All)?\(' "$root/home/.chezmoiscripts" "$root/internal" |
    grep -v '_test\.go:' | while IFS= read -r hit; do
      rel="${hit%%:*}"
      rel="${rel#"$root"/}"
      line="${hit#*:}"
      text="${line#*:}"
      line="${line%%:*}"
      case "$(printf '%s' "$text" | tr -d ' \t')" in '#'* | '//'*) continue ;; esac
      ok=
      while IFS= read -r entry; do
        case "$entry" in '' | '#'*) continue ;; esac
        f="${entry%%:*}"
        p="${entry#*:}"
        if [ "$f" = "$rel" ] && printf '%s' "$text" | grep -qE -- "$p"; then
          ok=1
          break
        fi
      done <"$ALLOWED"
      [ -n "$ok" ] || printf '%s:%s:%s\n' "$rel" "$line" "$text"
    done
}

@test "plain deletes: every delete of a config target is on the allowed list" {
  [ -f "$ALLOWED" ]
  violations="$(scan "$ROOT")"
  [ -z "$violations" ] || {
    printf 'not on the allowed list:\n%s\n' "$violations" >&2
    return 1
  }
}

@test "plain deletes: .chezmoiremove is gone, run_before_04 retires the targets" {
  [ ! -e "$ROOT/home/.chezmoiremove" ]
  [ -e "$ROOT/home/.chezmoiscripts/run_before_04-retire-targets.sh" ] ||
    [ -e "$ROOT/home/.chezmoiscripts/run_before_04-retire-targets.sh.tmpl" ]
}

@test "plain deletes: a new rm -rf of a config path is caught and named" {
  mkdir -p "$BATS_TEST_TMPDIR/copy/home"
  cp -R "$ROOT/home/.chezmoiscripts" "$BATS_TEST_TMPDIR/copy/home/"
  cp -R "$ROOT/internal" "$BATS_TEST_TMPDIR/copy/internal"
  script="$BATS_TEST_TMPDIR/copy/home/.chezmoiscripts/run_03-setup-project-dirs.sh.tmpl"
  printf '%s\n' 'rm -rf "$HOME/.config/foo"' >>"$script"
  n="$(wc -l <"$script" | tr -d ' ')"
  run scan "$BATS_TEST_TMPDIR/copy"
  [[ "$output" == *"home/.chezmoiscripts/run_03-setup-project-dirs.sh.tmpl:$n:rm -rf \"\$HOME/.config/foo\""* ]]
}
