#!/usr/bin/env bash
# Asserts non-destructive config end to end: athome only adds marked lines to the
# files you own and moves what it replaces to the run's backup folder. Runs INSIDE
# the e2e container (arch and fedora), called once from scenario.sh phase 1.
# Each scenario runs `athome init` in its own temp HOME, so nothing leaks between
# them and the container's own home is never touched.
set -uo pipefail

cd "$(dirname "$0")/../.." || exit 1 # repo root
export PATH="$HOME/.local/bin:$HOME/.local/share/mise/shims:/opt/nanobrew/prefix/bin:$PATH"
ROOT="$PWD"
BASE_PATH="$PATH"
ORIG_HOME="$HOME"
export ORIG_HOME

fail=0
ok() { printf '  \033[32m✓\033[0m %s\n' "$1"; }
bad() {
  printf '  \033[31m✗\033[0m %s\n' "$1"
  fail=1
}
check() {
  local d="$1"
  shift
  if "$@" >/dev/null 2>&1; then ok "$d"; else bad "$d"; fi
}
# check_show <desc> <cmd>...: like check, and the command's output when it fails.
check_show() {
  local d="$1" out
  shift
  if out="$("$@" 2>&1)"; then ok "$d"; else
    bad "$d"
    printf '%s\n' "$out" | head -n 8
  fi
}
refute() {
  local d="$1"
  shift
  if "$@" >/dev/null 2>&1; then bad "$d"; else ok "$d"; fi
}
same() { # same <desc> <got> <want>
  if [ "$2" = "$3" ]; then ok "$1"; else bad "$1: got [$2], want [$3]"; fi
}

# ── helpers ──────────────────────────────────────────────────────────────────

# use_home <dir>: every following command runs against this home, with its own mise shims.
# with_tools <cmd>...: run a mise tool of the main scenario against this home's config.
with_tools() { (cd "$HOME" && MISE_DATA_DIR="$ORIG_HOME/.local/share/mise" "$@"); }
use_home() {
  export HOME="$1" XDG_CONFIG_HOME="$1/.config" XDG_STATE_HOME="$1/.local/state" XDG_DATA_HOME="$1/.local/share"
  export PATH="$HOME/.local/bin:$HOME/.local/share/mise/shims:$BASE_PATH"
}
leave_home() {
  unset XDG_CONFIG_HOME XDG_STATE_HOME XDG_DATA_HOME
  export HOME="$ORIG_HOME" PATH="$BASE_PATH"
}
fresh_home() {
  local d
  d="$(mktemp -d)"
  use_home "$d"
  mkdir -p "$d/.local/share"
  [ ! -d "$ORIG_HOME/.local/share/canopy" ] || ln -s "$ORIG_HOME/.local/share/canopy" "$d/.local/share/canopy"
}

init_home() {
  athome init --config "$ROOT/test/e2e/bootstrap.toml" --machine personal --non-interactive >"$HOME/init.log" 2>&1 || {
    bad "athome init failed, see $HOME/init.log"
    tail -n 20 "$HOME/init.log"
  }
  grep -a -i "warning" "$HOME/init.log" | head -n 5
}

# pair <include line>: the marker line plus the include line.
pair() { printf '# athome\n%s\n' "$1"; }
ZSH_HOOK='[[ -f "$HOME/.zsh/athome.zsh" ]] && source "$HOME/.zsh/athome.zsh"'
ZSHENV_HOOK='[[ -f "$HOME/.zsh/athome-env.zsh" ]] && source "$HOME/.zsh/athome-env.zsh"'

seed() {
  mkdir -p "$(dirname "$HOME/$1")"
  printf -- "$2" >"$HOME/$1"
} # $2 is a printf format

# subseq <seed file> <result file>: every seed line is in the result, in order.
subseq() { awk 'NR == FNR { s[++n] = $0; next } i < n && $0 == s[i + 1] { i++ } END { exit i < n }' "$1" "$2"; }

# backed_up_eq <rel> <want>: some backup folder holds rel with exactly this content.
backed_up_eq() { # backed_up_eq <rel> <want content>
  local d
  for d in "$HOME"/.local/state/athome/backup/*/; do
    [ -f "$d$1" ] && [ "$(cat "$d$1")" = "$2" ] && return 0
  done
  return 1
}

USER_SEEDS=(
  ".zshrc|export SEED=zshrc\n"
  ".zshenv|. \"\$HOME/.cargo/env\"\n"
  ".ssh/config|Host seed\n    HostName seed.example\n"
  ".gitconfig|[credential \"https://github.com\"]\n\thelper = !gh auth git-credential\n"
  ".config/git/config|[pull]\n\trebase = false\n"
  ".config/tmux/tmux.conf|set -g mouse on\n"
  ".config/ghostty/config|font-size = 14\n"
  ".config/canopy/user.conf|set -g @seed 1\n"
  ".aws/config|[default]\nregion = us-east-1\n"
  ".config/grofe/config.toml|# seed grofe config\n"
  ".config/grofe/user.toml|# seed grofe user\n"
  ".config/mise/config.toml|[settings]\nexperimental = true\n"
  ".config/jj/config.toml|[user]\nname = \"Seed\"\n"
  ".config/containers/containers.conf|[containers]\nlog_driver = \"k8s-file\"\n"
  ".config/direnv/direnvrc|# seed direnvrc\n"
)
OWNED_SEEDS=(
  ".config/starship.toml|# seed starship\n"
  ".zsh/athome.zsh|# seed athome.zsh\n"
  ".gitignore_global|# seed ignore\n"
  ".config/md2pdf/github.typ|// seed typ\n"
)
seed_all() {
  local e
  for e in "${USER_SEEDS[@]}" "${OWNED_SEEDS[@]}"; do seed "${e%%|*}" "${e#*|}"; done
}

# ── AC1, AC8, AC19 (foreign nvim), AC10: a home with content in every row ───
echo "== a home that holds user content in every user-file row =="
fresh_home
seed_all
mkdir -p "$HOME/seeds"
for e in "${USER_SEEDS[@]}"; do printf -- "${e#*|}" >"$HOME/seeds/$(printf '%s' "${e%%|*}" | tr / _)"; done
seed .config/nvim/init.lua '-- mine\n'
init_home
for e in "${USER_SEEDS[@]}"; do
  rel="${e%%|*}"
  check "AC1 $rel keeps every seed line" subseq "$HOME/seeds/$(printf '%s' "$rel" | tr / _)" "$HOME/$rel"
done
for e in "${OWNED_SEEDS[@]}"; do
  rel="${e%%|*}"
  check "AC1 owned $rel is byte-identical in the backup folder" backed_up_eq "$rel" "$(printf "${e#*|}")"
done
check "AC8 an existing aws value stays" grep -qx 'region = us-east-1' "$HOME/.aws/config"
same "AC19 a foreign nvim config stays" "$(cat "$HOME/.config/nvim/init.lua")" '-- mine'
refute "AC19 and gets no .athome marker" test -e "$HOME/.config/nvim/.athome"
check "AC14 status lists the backed up edits" bash -c 'athome status 2>&1 | grep -q "backed up your edit: .config/starship.toml"'
check "AC15 status reports the foreign nvim" bash -c 'athome status 2>&1 | grep -q "nvim: your own config, athome.s not installed"'
athome teardown --dotfiles --execute --yes >"$HOME/teardown.log" 2>&1 || bad "teardown failed: $(tail -n 5 "$HOME/teardown.log")"
for e in "${USER_SEEDS[@]}"; do
  rel="${e%%|*}"
  same "AC10 $rel is byte-identical after teardown" "$(cat "$HOME/$rel" 2>/dev/null)" "$(printf "${e#*|}")"
done
leave_home

# ── AC2, AC3, AC4, AC5, AC11, AC19 (own tree), AC20: an empty home ──────────
echo "== an empty home =="
fresh_home
init_home
same "AC2 .zshrc is the pair" "$(cat "$HOME/.zshrc")" "$(pair "$ZSH_HOOK")"
same "AC2 .zshenv is the pair" "$(cat "$HOME/.zshenv")" "$(pair "$ZSHENV_HOOK")"
same "AC2 git config is the pair" "$(cat "$HOME/.config/git/config")" "$(printf '# athome\n[include]\n\tpath = athome.gitconfig')"
same "AC2 tmux.conf is the pair" "$(cat "$HOME/.config/tmux/tmux.conf")" "$(pair 'source-file -q ~/.config/tmux/athome.conf')"
same "AC2 ghostty config is the pair" "$(cat "$HOME/.config/ghostty/config")" "$(pair 'config-file = ?athome')"
same "AC2 canopy user.conf is the pair" "$(cat "$HOME/.config/canopy/user.conf")" "$(pair 'source-file -q ~/.config/canopy/athome.conf')"
same "AC2 git pushInsteadOf comes from athome" "$(git config --get url.git@github.com:.pushInsteadOf)" "https://github.com/"
same "AC2 zsh loads athome's theme command" "$(zsh -ic 'whence -w theme' 2>/dev/null | tr -d '\r' | tail -n 1)" "theme: command"
sock="e2e-$$"
same "AC2 tmux loads athome's settings" \
  "$(tmux -L "$sock" -f "$HOME/.config/tmux/tmux.conf" new-session -d \; show-environment -g CANOPY_STORE 2>&1)" \
  "CANOPY_STORE=$HOME/.local/share/canopy"
tmux -L "$sock" kill-server 2>/dev/null
check_show "AC2 jj reads the drop-in" with_tools jj config list --user
check "AC2 podman has its drop-in" test -f "$HOME/.config/containers/containers.conf.d/athome.conf"
printf 'declare -F use_rbw >/dev/null && export PROBE=ok\n' >"$HOME/.envrc"
(cd "$HOME" && direnv allow . 2>/dev/null)
same "AC2 direnv loads athome's lib" "$(cd "$HOME" && direnv exec . printenv PROBE 2>/dev/null)" "ok"
same "AC2 grofe conf.d starts with the environment" "$(ls "$HOME/.config/grofe/conf.d" | head -n 1)" "00-athome-env.toml"
same "AC2 grofe conf.d ends with 99-athome" "$(ls "$HOME/.config/grofe/conf.d" | tail -n 1)" "99-athome.toml"
GROFE="$ORIG_HOME/.local/lib/grofe/grofe"
cp "$ORIG_HOME"/.config/grofe/conf.d/*canopy* "$HOME/.config/grofe/conf.d/" 2>/dev/null || echo "no canopy fragments in $ORIG_HOME/.config/grofe/conf.d"
gsock="e2e-g-$$"
grofe_start="$("$GROFE" -L "$gsock" new-session -d 2>&1)"
# canopy's status source loads from its fragments and finds its store through the
# [environment] table of 00-athome-env.toml, which grofe applies before them.
grofe_status() {
  local env opt
  env="$("$GROFE" -L "$gsock" show-environment -g CANOPY_STORE 2>&1)"
  opt="$("$GROFE" -L "$gsock" show -gv @canopy_status_net 2>&1)"
  [ "$env" = "CANOPY_STORE=$HOME/.local/share/canopy" ] && [ "$opt" = "on" ] && return 0
  echo "start: [$grofe_start] env: [$env] status option: [$opt]"
  return 1
}
check_show "AC2 grofe status source read the environment" grofe_status
"$GROFE" -L "$gsock" kill-server 2>/dev/null
check "AC19 an absent nvim gets athome's tree" test -f "$HOME/.config/nvim/init.lua"
check "AC19 and the .athome marker" test -e "$HOME/.config/nvim/.athome"
mise_tools_installed() {
  local tools installed t
  tools="$(awk '/^\[tools\]/ { on = 1; next } /^\[/ { on = 0 } on && /=/ && !/^[ \t]*#/ { gsub(/[" ]/, "", $1); print $1 }' "$HOME/.config/mise/conf.d/athome.toml")"
  [ -n "$tools" ] || { echo "no tools in conf.d/athome.toml"; return 1; }
  installed="$(with_tools mise ls --installed)" || { echo "$installed"; return 1; }
  for t in $tools; do grep -qF "${t#*:}" <<<"$installed" || { echo "not installed: $t"; return 1; }; done
}
check_show "AC20 mise installs every tool of conf.d/athome.toml" mise_tools_installed

echo "-- a setting below the include beats athome's (AC4)"
printf '[core]\n\teditor = vi\n' >>"$HOME/.config/git/config"
same "AC4 git: core.editor = vi wins" "$(git config core.editor)" "vi"
printf 'set -g status-position top\n' >>"$HOME/.config/tmux/tmux.conf"
same "AC4 tmux: status-position top wins" \
  "$(tmux -L "$sock" -f "$HOME/.config/tmux/tmux.conf" new-session -d \; show -g status-position 2>&1)" "status-position top"
tmux -L "$sock" kill-server 2>/dev/null
printf 'export EDITOR=nano\n' >>"$HOME/.zshrc"
same "AC4 zsh: EDITOR=nano wins" "$(zsh -ic 'print -r -- $EDITOR' 2>/dev/null | tr -d '\r' | tail -n 1)" "nano"

echo "-- a removed include comes back only where athome may ask (AC5)"
printf 'export X=1\n' >"$HOME/.zshrc"
athome files sync --yes >"$HOME/update.log" 2>&1 </dev/null || bad "athome files sync failed: $(tail -n 5 "$HOME/update.log")"
check "AC5 athome files sync --yes restores the include" grep -qxF "$ZSH_HOOK" "$HOME/.zshrc"
printf 'export X=1\n' >"$HOME/.zshrc"
mkdir -p "$HOME/.local/bin" && cp "$(command -v athome)" "$HOME/.local/bin/athome"
ATHOME_SKIP_MISE=1 timeout 600 chezmoi apply </dev/null >"$HOME/apply.log" 2>&1 || bad "chezmoi apply failed or timed out: $(tail -n 5 "$HOME/apply.log")"
refute "AC5 chezmoi apply with no TTY does not" grep -qxF "$ZSH_HOOK" "$HOME/.zshrc"
status_out="$(athome status 2>&1)"
if grep -qx "include removed: .zshrc" <<<"$status_out"; then ok "AC5 athome status reports it"; else
  bad "AC5 athome status reports it"
  printf '%s\n' "$status_out" | head -n 12
  grep -a -i "athome" "$HOME/apply.log" | head -n 8
fi

echo "-- the repo's own hook runs next to athome's (AC11)"
mkdir -p "$HOME/hookrepo"
git -C "$HOME/hookrepo" init -q
printf '#!/bin/sh\necho ran >>"%s/marker"\n' "$HOME" >"$HOME/hookrepo/.git/hooks/pre-commit"
chmod 0755 "$HOME/hookrepo/.git/hooks/pre-commit"
printf 'a\n' >"$HOME/hookrepo/f"
git -C "$HOME/hookrepo" add f
git -C "$HOME/hookrepo" -c user.name=t -c user.email=t@example.org commit -q -m "feat: one"
same "AC11 plain clone: one hook run" "$(wc -l <"$HOME/marker" | tr -d ' ')" "1"
git -C "$HOME/hookrepo" worktree add -q -b other "$HOME/hookwt"
printf 'b\n' >"$HOME/hookwt/f"
git -C "$HOME/hookwt" add f
git -C "$HOME/hookwt" -c user.name=t -c user.email=t@example.org commit -q -m "feat: two"
same "AC11 worktree: a second hook run" "$(wc -l <"$HOME/marker" | tr -d ' ')" "2"
leave_home

# ── AC16: a symlinked user file ──────────────────────────────────────────────
echo "== a symlinked ~/.zshrc =="
fresh_home
mkdir -p "$HOME/dotfiles"
printf 'export LINKED=1\n' >"$HOME/dotfiles/zshrc"
ln -s "$HOME/dotfiles/zshrc" "$HOME/.zshrc"
init_home
check "AC16 ~/.zshrc is still a link" test -L "$HOME/.zshrc"
same "AC16 the target holds the pair" "$(head -n 2 "$HOME/dotfiles/zshrc")" "$(pair "$ZSH_HOOK")"
check "AC16 and the user's line" grep -qx 'export LINKED=1' "$HOME/dotfiles/zshrc"
leave_home

# ── AC12, AC13: from v0.6.0 ──────────────────────────────────────────────────
echo "== a v0.6.0 home with an edited ~/.zshenv =="
git fetch --tags --quiet 2>/dev/null
if git rev-parse -q --verify refs/tags/v0.6.0 >/dev/null; then
  fresh_home
  init_home # seeds ~/.config/chezmoi and the tools
  old="$HOME/v060"
  git worktree add --detach "$old" v0.6.0 >/dev/null 2>&1 || bad "cannot check out v0.6.0"
  # What v0.6.0 left behind: its whole-file bodies, with chezmoi's state recording them.
  chezmoi apply --force --exclude=scripts --source "$old/home" >/dev/null 2>&1 || bad "v0.6.0 apply failed"
  printf 'export MINE=1\n' >>"$HOME/.zshenv"
  rm -f "$HOME/.local/state/athome/files/state.json" # a v0.6.0 home never ran this athome
  init_home
  same "AC12 .config/git/config is a stub" "$(cat "$HOME/.config/git/config")" "$(printf '# athome\n[include]\n\tpath = athome.gitconfig')"
  same "AC12 tmux.conf is a stub" "$(cat "$HOME/.config/tmux/tmux.conf")" "$(pair 'source-file -q ~/.config/tmux/athome.conf')"
  same "AC12 ghostty config is a stub" "$(cat "$HOME/.config/ghostty/config")" "$(pair 'config-file = ?athome')"
  same "AC13 the edited .zshenv gains the include on top" "$(head -n 2 "$HOME/.zshenv")" "$(pair "$ZSHENV_HOOK")"
  same "AC13 and keeps its edit" "$(tail -n 1 "$HOME/.zshenv")" "export MINE=1"
  check "AC13 and the old body it already had" grep -q "managed by chezmoi" "$HOME/.zshenv"
  check "AC12 the old mise config.toml is in the backup folder" bash -c 'compgen -G "$HOME/.local/state/athome/backup/*/.config/mise/config.toml"'
  check "AC12 the untouched nvim tree is marked" test -e "$HOME/.config/nvim/.athome"
  git worktree remove --force "$old" >/dev/null 2>&1
  leave_home
else
  bad "the v0.6.0 tag is not available, AC12 and AC13 cannot run"
fi

# ── A2 key merge, AC3 and AC9: from v0.7.0 ───────────────────────────────────
echo "== a v0.7.0 home with an edited and an untouched merge target =="
if git rev-parse -q --verify refs/tags/v0.7.0 >/dev/null; then
  fresh_home
  init_home # seeds ~/.config/chezmoi and the tools
  old="$HOME/v070"
  git worktree add --detach "$old" v0.7.0 >/dev/null 2>&1 || bad "cannot check out v0.7.0"
  # What v0.7.0 left behind: whole-file tool configs, with chezmoi's state recording them.
  chezmoi apply --force --exclude=scripts --source "$old/home" >/dev/null 2>&1 || bad "v0.7.0 apply failed"
  /usr/bin/sed -i.bak 's/^add_newline = true/add_newline = false/' "$HOME/.config/starship.toml"
  printf '# mine\nmy_key = 1\n' >>"$HOME/.config/starship.toml"
  rm -f "$HOME/.local/state/athome/files/state.json" "$HOME/.config/starship.toml.bak"
  init_home
  check "AC9 the edited value stays" grep -qx 'add_newline = false' "$HOME/.config/starship.toml"
  check "AC6 and the user's own key and comment" grep -qx 'my_key = 1' "$HOME/.config/starship.toml"
  check "AC3 status lists kept your value" bash -c 'athome status 2>&1 | grep -q "kept your value: /add_newline"'
  check "AC9 the untouched gh config is still there" grep -q '^git_protocol: ssh' "$HOME/.config/gh/config.yml"
  git worktree remove --force "$old" >/dev/null 2>&1
  leave_home
else
  bad "the v0.7.0 tag is not available, the A2 checks cannot run"
fi

echo
if [ "$fail" -eq 0 ]; then
  echo -e "\033[32m✓ USER FILES OK\033[0m"
else
  echo -e "\033[31m✗ USER FILE CHECKS FAILED\033[0m"
fi
exit "$fail"
