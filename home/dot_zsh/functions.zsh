# ~/.zsh/functions.zsh — managed by chezmoi
# Sourced from ~/.zshrc after aliases.zsh.

# superfile (spf): cd into the dir you quit from. With cd_on_quit=true in the
# config, ANY quit (q or Q) writes the last dir to a state file — as a `cd '…'`
# shell command (superfile single-quote-escapes the path), so we SOURCE it rather
# than read it as a path. -c points at the chezmoi-managed config (superfile
# defaults to ~/Library/… on macOS). The state-file path is OS-specific → ask spf.
spf() {
  # Sync superfile's theme to the active `theme` pick + OS dark/light first
  # (superfile reads its theme fresh per launch; the generated 'athome' theme
  # tracks ghostty/nvim — see ~/.config/themes/apply-superfile.sh).
  [ -x "$HOME/.config/themes/apply-superfile.sh" ] && "$HOME/.config/themes/apply-superfile.sh" 2>/dev/null
  command spf -c "$HOME/.config/superfile/config.toml" "$@"
  local ldfile
  ldfile="$(command spf path-list --lastdir-file 2>/dev/null)"
  if [[ -n "$ldfile" && -r "$ldfile" ]]; then
    builtin source "$ldfile"          # contains: cd '/path/you/quit/from'
    command rm -f -- "$ldfile"
  fi
}
alias y='spf'   # muscle memory from the old yazi y() wrapper

# lazydocker talks to the podman socket directly (it doesn't go through the
# docker→podman shim), so lazy-start the podman VM first on macOS. podman-up is a
# fast no-op when the socket is already up, and a no-op entirely on Linux.
lazydocker() {
  command -v podman-up >/dev/null 2>&1 && podman-up
  command lazydocker "$@"
}

# mkcd: make a dir and cd into it
mkcd() {
  mkdir -p "$1" && cd "$1"
}

# extract: dispatch any archive type to the right tool
extract() {
  if [[ -f "$1" ]]; then
    case "$1" in
      *.tar.bz2|*.tbz2) tar xjf "$1"   ;;
      *.tar.gz|*.tgz)   tar xzf "$1"   ;;
      *.tar.xz|*.txz)   tar xJf "$1"   ;;
      *.tar.zst)        tar --zstd -xf "$1" ;;
      *.tar)            tar xf "$1"    ;;
      *.bz2)            bunzip2 "$1"   ;;
      *.gz)             gunzip "$1"    ;;
      *.zip)            unzip "$1"     ;;
      *.Z)              uncompress "$1";;
      *.7z)             7z x "$1"      ;;
      *.rar)            unrar x "$1"   ;;
      *.zst)            unzstd "$1"    ;;
      *)                echo "extract: unknown archive '$1'" >&2; return 1 ;;
    esac
  else
    echo "extract: '$1' is not a file" >&2
    return 1
  fi
}

# pyproject: scaffold a new uv-managed Python project in cwd
pyproject() {
  local name="${1:-${PWD##*/}}"
  local pyver="${2:-3.13}"
  uv init --name "$name" --python "$pyver"
  uv add --dev pytest ruff ty
  echo "$pyver" > .python-version
  echo "==> uv project '$name' ready (python $pyver)"
}

# repo: cd to a project — exits at the first existing match
# Searches the per-context roots only; ~/Code is gone (see commit notes
# in dot_config/git/athome.gitconfig.tmpl). Personal → ~/personal, work → ~/work, sidebiz
# → ~/sidebiz. Single tree per context.
repo() {
  for base in ~/personal ~/work ~/sidebiz; do
    if [[ -d "$base/$1" ]]; then
      cd "$base/$1"; return
    fi
    # Fuzzy: find dir matching the name 2 levels deep
    local match
    match="$(fd --type d --max-depth 2 "^${1}$" "$base" 2>/dev/null | head -1)"
    if [[ -n "$match" ]]; then
      cd "$match"; return
    fi
  done
  # No local project: a remote one (written by athome machine add / project clone),
  # tab-separated <repo> <machine> <scope> <path>. Attach to its grofe session on the box.
  local remote_file="$HOME/.local/state/athome/remote-projects" machine rpath
  if [[ -r $remote_file ]]; then
    IFS=$'\t' read -r machine rpath < <(awk -F'\t' -v r="$1" '$1 == r { print $2 "\t" $4; exit }' "$remote_file")
    local grofe_bin
    grofe_bin=${commands[grofe]:-$HOME/.local/lib/grofe/grofe}
    if [[ -n $machine && -n $rpath && -x $grofe_bin ]]; then
      "$grofe_bin" -r "$machine" new-session -A -s "$1" -c "$rpath"; return
    fi
  fi
  echo "repo: no project '$1' under ~/personal, ~/work, ~/sidebiz" >&2
  return 1
}

# weather: quick wttr.in lookup (default = Amsterdam)
weather() {
  curl -s "wttr.in/${1:-Amsterdam}?format=v2"
}

# ff: fuzzy-find file under cwd with bat preview, open the pick in nvim
ff() {
  local file
  file="$(fd --type f --hidden --follow --exclude .git \
    | fzf --reverse --height=80% --preview='bat --color=always --style=numbers --line-range=:300 {}')"
  [[ -n "$file" ]] && command nvim "$file"
}

# fcd: same but cd to a directory
fcd() {
  local dir
  dir="$(fd --type d --hidden --follow --exclude .git | fzf --reverse --preview='eza -la --git --icons {}')"
  [[ -n "$dir" ]] && builtin cd -- "$dir"
}

# rg-fzf: ripgrep | fzf, open match at line in nvim
rgf() {
  local file line
  IFS=: read -r file line _ < <(rg --line-number --column --no-heading --smart-case "${1:-.}" \
    | fzf --reverse --delimiter=: --preview='bat --color=always --highlight-line={2} --style=numbers {1}' \
          --preview-window='right,60%,+{2}/2')
  [[ -n "$file" && -n "$line" ]] && command nvim "+${line}" "$file"
}

# ── tmux cockpit: on a fresh interactive shell with NO tmux sessions, offer
# ONCE EVER to bootstrap the 4 context sessions. Two guards keep it from nagging:
#   1. If the context dirs already exist (~/work, ~/personal, ~/sidebiz), the
#      machine is already bootstrapped — there's no point asking, so stay quiet.
#   2. A persistent marker in ~/.local/state (survives reboot, unlike $TMPDIR)
#      means a "no" answer is remembered forever, not just for this boot.
# Re-offer with `rm ${XDG_STATE_HOME:-~/.local/state}/athome/cockpit-asked`.
# Always available manually: the `cockpit` command or tmux `prefix B`.
cockpit_offer() {
  [[ -o interactive ]] || return
  [[ -n "$TMUX" ]] && return
  command -v tmux cockpit >/dev/null 2>&1 || return
  tmux ls >/dev/null 2>&1 && return        # sessions exist → quiet
  # Already bootstrapped (context dirs present) → nothing to offer.
  [[ -d "$HOME/work" || -d "$HOME/personal" || -d "$HOME/sidebiz" ]] && return
  local marker="${XDG_STATE_HOME:-$HOME/.local/state}/athome/cockpit-asked"
  [[ -f "$marker" ]] && return             # already offered (ever) → quiet
  mkdir -p "${marker:h}" 2>/dev/null
  : > "$marker" 2>/dev/null                 # remember, so we never re-ask
  printf "bootstrap cockpit (work/personal/sidebiz/misc)? [y/N] "
  local ans; read -r ans
  [[ "$ans" == [yY]* ]] && { cockpit; tmux attach -t work; }
}
cockpit_offer

# Bare `claude` shows up in ps as just "claude", so tmux-resurrect can only
# bring the pane back as a *new* conversation. Pin a session id at launch and
# the pane is restorable (tmux.conf rewrites --session-id → --resume).
claude() {
  if (( $# )); then
    command claude "$@"
  else
    command claude --session-id "$(uuidgen | tr 'A-Z' 'a-z')"
  fi
}

# ─── Second Claude Code account ────────────────────────────────────────────
# Claude Code has no account switcher. Accounts are kept apart by
# CLAUDE_CONFIG_DIR, which isolates the login as well as the settings: on macOS
# each config dir gets its own Keychain entry, so the two logins do not
# overwrite each other. Verified 2026-10-02: `claude auth status` reported
# loggedIn=true for ~/.claude and loggedIn=false for a second dir, same shell.
#
#   claude      default account   (~/.claude)
#   claude-org  second account    (~/.claude-org)
#   cmo / corg  resume the last conversation under either account
#
# Everything except credentials is shared by symlink, projects/ included, so
# `corg` picks up the very conversation `cmo` left off. See
# ~/.claude-org/README.md for what is shared and how to undo it.
#
# NEVER use the in-session /login to switch. It overwrites the saved login for
# that window's config dir. Quit the window and start the other command:
# CLAUDE_CONFIG_DIR is read once, at process start.
#
# Each mirrors the session-id pinning in `claude` above; without it the pane
# comes back from tmux-resurrect as a new conversation instead of this one.
claude-org() {
  if (( $# )); then
    CLAUDE_CONFIG_DIR="$HOME/.claude-org" command claude "$@"
  else
    CLAUDE_CONFIG_DIR="$HOME/.claude-org" command claude --session-id "$(uuidgen | tr 'A-Z' 'a-z')"
  fi
}

cmo()  { command claude --continue "$@"; }
corg() { CLAUDE_CONFIG_DIR="$HOME/.claude-org" command claude --continue "$@"; }

# A bare `grofe` or `tmux` attaches to the most recently used session, and
# with no server lets grofe start one, which restores the snapshot and attaches
# to the restored session used last. A fresh numbered session per call
# hid the restored ones behind an empty window, and those piled up and came
# back on every restore. Inside a pane a bare `grofe` switches to `home`
# instead, since attaching would draw one grofe inside another. Any arguments
# pass straight through.
grofe() {
  if (( $# )); then command grofe "$@"
  elif [[ -n $TMUX || -n $GROFE_PANE ]]; then
    command grofe has-session -t '=home' 2>/dev/null || command grofe new-session -d -s home
    command grofe switch-client -t '=home'
  else command grofe attach-session 2>/dev/null || command grofe; fi
}
tmux() {
  if (( $# )) || [[ -n $TMUX || -n $GROFE_PANE ]]; then command tmux "$@"
  else command tmux attach-session 2>/dev/null || command tmux; fi
}
