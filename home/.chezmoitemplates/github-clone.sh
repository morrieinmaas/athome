# shellcheck shell=bash
# Helpers: fetch an owner/repo from GitHub without ever prompting.
# gh's token reaches a private repo before any SSH key is on GitHub, so with gh
# logged in the URL is https with gh as git's credential helper; otherwise ssh.
export GIT_TERMINAL_PROMPT=0

athome_github_url() {
  if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
    git config --global --get-all credential.https://github.com.helper >/dev/null 2>&1 \
      || gh auth setup-git >/dev/null 2>&1 || true
    echo "https://github.com/$1.git"
  else
    echo "git@github.com:$1.git"
  fi
}

# athome_clone <owner/repo> <dir>: clone unless <dir> is already a git checkout.
athome_clone() {
  [ -d "$2/.git" ] && return 0
  mkdir -p "$(dirname "$2")"
  git clone -q "$(athome_github_url "$1")" "$2"
}
