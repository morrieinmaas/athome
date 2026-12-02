#!/usr/bin/env bash
# Asserts `athome teardown --all` wiped the athome TOOL LAYER while leaving USER DATA
# untouched. Runs in the e2e scenario right after teardown. The user-data checks
# are the SAFETY GUARD: a teardown that ever deleted ~/.secrets (env files) or a
# project/context dir would be destructive — these must catch that regression.
# Canaries are seeded by test/e2e/scenario.sh before teardown runs.
set -uo pipefail

export PATH="$HOME/.local/bin:$HOME/.local/share/mise/shims:/opt/nanobrew/prefix/bin:$PATH"

fail=0
check()  { local d="$1"; shift; if "$@" >/dev/null 2>&1; then printf '  \033[32m✓\033[0m %s\n' "$d"; else printf '  \033[31m✗\033[0m %s\n' "$d"; fail=1; fi; }
refute() { local d="$1"; shift; if "$@" >/dev/null 2>&1; then printf '  \033[31m✗\033[0m %s\n' "$d"; fail=1; else printf '  \033[32m✓\033[0m %s\n' "$d"; fi; }

echo "== teardown assertions (after teardown --all --execute) =="

# in_backup <path relative to $HOME>: teardown moved it to a backup folder, it did not delete it.
in_backup() { compgen -G "$HOME/.local/state/athome/backup/*/$1" >/dev/null; }

# ── Tool layer + managed dotfiles must be GONE (athome-owned paths and created stubs moved to backup) ──
refute "athome binary removed"           test -e "$HOME/.local/bin/athome"
refute "managed athome.zsh removed"         test -f "$HOME/.zsh/athome.zsh"
check  "managed athome.zsh is in backup"    in_backup .zsh/athome.zsh
refute "created git config stub removed"    test -f "$HOME/.config/git/config"
check  "created git config stub in backup"  in_backup .config/git/config
refute "generated chezmoi config removed"   test -d "$HOME/.config/chezmoi"
refute "mise data removed"                  test -d "$HOME/.local/share/mise"
refute "mise tools gone (direnv off PATH)"  command -v direnv
refute "zinit external removed"             test -d "$HOME/.local/share/zinit"
refute "tmux plugins removed"               test -d "$HOME/.config/tmux/plugins"

# ── USER DATA must SURVIVE (the safety guard) ──
check  "your .zshrc kept, or its created stub is in backup"      bash -c 'test -f "$HOME/.zshrc" || compgen -G "$HOME/.local/state/athome/backup/*/.zshrc"'
check  "your .gitconfig kept, or its created stub is in backup"  bash -c 'test -f "$HOME/.gitconfig" || compgen -G "$HOME/.local/state/athome/backup/*/.gitconfig"'
check  "secrets .env file preserved"        test -f "$HOME/.secrets/canary/.env"
check  "project-dir file preserved"         test -f "$HOME/personal/canary-repo/keepme"
check  "source repo preserved"              test -f "$HOME/athome/scripts/bootstrap.sh"

echo
if [ "$fail" -eq 0 ]; then
  echo -e "\033[32m✓ TEARDOWN OK — tool layer wiped, user data intact\033[0m"
else
  echo -e "\033[31m✗ TEARDOWN CHECKS FAILED\033[0m"
fi
exit "$fail"
