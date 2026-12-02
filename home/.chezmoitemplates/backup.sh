# shellcheck shell=sh
# athome_backup <path>...       move config targets into the run's backup folder
# athome_backup_copy <path>...  copy them there (for files that must stay, such as
#                               /etc/greetd/config.toml before it is rewritten)
#
# The folder is $ATHOME_BACKUP_DIR (exported by athome) or, when unset, a fresh
# ~/.local/state/athome/backup/<UTC timestamp> (-N when that name is taken) made
# by the first call that has something to back up and reused by the rest. A path
# under $HOME keeps its path relative to $HOME below the folder (the layout of
# internal/files), any other path its absolute path. A backup never overwrites
# an earlier one: a taken name gets .N. The copy returns non-zero when it fails,
# so a caller can refuse to write.
_athome_backup_slot() {
  if [ -z "${ATHOME_BACKUP_DIR:-}" ]; then
    _ab_base="$HOME/.local/state/athome/backup"
    _ab_name="$(date -u +%Y%m%dT%H%M%SZ)"
    mkdir -p "$_ab_base" || return 1
    _ab_dir="$_ab_base/$_ab_name"
    _ab_n=0
    until mkdir "$_ab_dir" 2>/dev/null; do
      [ -d "$_ab_dir" ] || return 1 # mkdir failed for another reason than the name being taken
      _ab_n=$((_ab_n + 1))
      _ab_dir="$_ab_base/$_ab_name-$_ab_n"
    done
    ATHOME_BACKUP_DIR="$_ab_dir"
    export ATHOME_BACKUP_DIR
  fi
  case "$1" in
    "$HOME"/*) _ab_rel="${1#"$HOME"/}" ;;
    *) _ab_rel="${1#/}" ;;
  esac
  _ab_dest="$ATHOME_BACKUP_DIR/$_ab_rel"
  _ab_n=0
  while [ -e "$_ab_dest" ] || [ -L "$_ab_dest" ]; do
    _ab_n=$((_ab_n + 1))
    _ab_dest="$ATHOME_BACKUP_DIR/$_ab_rel.$_ab_n"
  done
  mkdir -p "$(dirname "$_ab_dest")"
}

athome_backup() {
  for _ab_path in "$@"; do
    [ -e "$_ab_path" ] || [ -L "$_ab_path" ] || continue
    _athome_backup_slot "$_ab_path" && mv "$_ab_path" "$_ab_dest" || return 1
  done
}

athome_backup_copy() {
  for _ab_path in "$@"; do
    [ -e "$_ab_path" ] || continue
    _athome_backup_slot "$_ab_path" && cp -p "$_ab_path" "$_ab_dest" || return 1
  done
}
