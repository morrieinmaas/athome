#!/usr/bin/env bash
# tui.sh: drives the athome home screen in a real terminal (tmux, private socket,
# temp HOME) and checks the frames against test/e2e/testdata/home_not_set_up.golden.
#
#   launch athome            -> the pane equals the home golden
#   j enter                  -> machines opens (empty inventory)
#   esc                      -> the pane equals the home golden again (one frame)
#   q                        -> athome exits 0
#
# ATHOME_BIN overrides the binary (default: athome on PATH).
set -euo pipefail

cd "$(dirname "$0")/../.."
root="$PWD"
bin="${ATHOME_BIN:-$(command -v athome)}"
command -v tmux >/dev/null || { echo "FAIL: tmux is not installed" >&2; exit 1; }

tmp="$(mktemp -d)"
sock="athome-e2e-tui-$$"
tm() { tmux -L "$sock" "$@"; }
cleanup() { tm kill-server >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT

version="$("$bin" version | awk 'NR==1 {print $2}')"
sed "s/@VERSION@/$version/" "$root/test/e2e/testdata/home_not_set_up.golden" >"$tmp/home.golden"

mkdir -p "$tmp/home" "$tmp/work"
cat >"$tmp/run.sh" <<RUN
#!/bin/sh
cd "$tmp/work"
HOME="$tmp/home" XDG_CONFIG_HOME="$tmp/home/.config" TERM=xterm-256color \
  ATHOME_REPO= ATHOME_PLAIN= ATHOME_ACCESSIBLE= NO_COLOR= "$bin"
echo \$? >"$tmp/code"
sleep 30
RUN
chmod +x "$tmp/run.sh"

tm new-session -d -s tui -x 80 -y 24 "$tmp/run.sh"

pane() { tm capture-pane -p -t tui | sed 's/[[:space:]]*$//'; }
golden() { sed 's/[[:space:]]*$//' "$tmp/home.golden"; }

# wait_for <description> <command...>: poll up to 10 s.
wait_for() {
  local what="$1"
  shift
  for _ in $(seq 50); do
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 0.2
  done
  echo "FAIL: timed out waiting for $what" >&2
  echo "--- pane" >&2
  pane >&2
  echo "--- want" >&2
  golden >&2
  exit 1
}

is_home() { [ "$(pane)" = "$(golden)" ]; }
is_machines() { pane | grep -q 'no machines yet'; }
has_code() { [ -s "$tmp/code" ]; }

wait_for "the home screen" is_home
echo "ok: the home frame matches the golden"

tm send-keys -t tui j
tm send-keys -t tui Enter
wait_for "the machines screen" is_machines
echo "ok: machines opens"

tm send-keys -t tui Escape
wait_for "home again with only the home frame" is_home
echo "ok: esc returns to a pane equal to the home golden"

tm send-keys -t tui q
wait_for "athome to exit" has_code
code="$(cat "$tmp/code")"
if [ "$code" != 0 ]; then
  echo "FAIL: q exits $code, want 0" >&2
  exit 1
fi
echo "ok: q exits 0"
