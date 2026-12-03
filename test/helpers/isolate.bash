# shellcheck shell=bash
# Keeps the user's own git and mise setup out of a test. Load it from setup():
#
#   load helpers/isolate
#   isolate_user_config "$BATS_TEST_TMPDIR/home"
#
# HOME and the XDG dirs move under the given directory, git loses its system
# config and everything it would take from the environment (GIT_CONFIG_COUNT
# and its KEY/VALUE pairs, GIT_CONFIG_PARAMETERS), and mise gets its own dirs.
# ~/.gitconfig of the temp HOME stays readable for tests that write one. The
# test also moves into the temp HOME: mise reads .config/mise/config.toml of
# every parent of the cwd, so a cwd under the real home still finds the user's.

isolate_user_config() {
  local home="$1" v
  mkdir -p "$home"
  export HOME="$home" XDG_CONFIG_HOME="$home/.config" XDG_DATA_HOME="$home/.local/share" \
    XDG_STATE_HOME="$home/.local/state" XDG_CACHE_HOME="$home/.cache"
  cd "$home" || return
  export GIT_CONFIG_SYSTEM=/dev/null GIT_CONFIG_NOSYSTEM=1
  unset GIT_CONFIG_GLOBAL GIT_CONFIG_PARAMETERS GIT_CONFIG_COUNT
  for v in $(compgen -e); do
    case "$v" in GIT_CONFIG_KEY_* | GIT_CONFIG_VALUE_* | MISE_*) unset "$v" ;; esac
  done
  export MISE_CONFIG_DIR="$XDG_CONFIG_HOME/mise" MISE_DATA_DIR="$XDG_DATA_HOME/mise" \
    MISE_STATE_DIR="$XDG_STATE_HOME/mise" MISE_CACHE_DIR="$XDG_CACHE_HOME/mise"
}
