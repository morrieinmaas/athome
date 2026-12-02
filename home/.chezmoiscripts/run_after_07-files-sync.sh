#!/bin/sh
# Keeps athome's lines in the files you own (~/.zshrc, ~/.ssh/config, ...) after
# a plain `chezmoi apply`. `athome init` and `athome update` run the same sync
# themselves and set ATHOME_FILES_DRIVEN=1, so this does nothing there. It never
# fails the apply: a missing binary or a failing sync only prints a notice.
[ "${ATHOME_FILES_DRIVEN:-}" = 1 ] && exit 0

bin="$(command -v athome 2>/dev/null || true)"
if [ -z "$bin" ] && [ -x "$HOME/.local/bin/athome" ]; then
  bin="$HOME/.local/bin/athome"
fi
if [ -z "$bin" ]; then
  echo 'athome not on PATH: run "athome files sync" to update your config files'
  exit 0
fi

"$bin" files sync --non-interactive </dev/null || echo "athome files sync exited $?: run it again"
exit 0
