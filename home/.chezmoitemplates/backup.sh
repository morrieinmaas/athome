# shellcheck shell=sh
# athome_backup <path>...: move config targets under $HOME into the run's backup
# folder instead of deleting them. The folder is $ATHOME_BACKUP_DIR (exported by
# athome) or, when unset, a fresh ~/.local/state/athome/backup/<UTC timestamp>
# (-N when that name is taken) made by the first call and reused by the rest.
# The layout matches internal/files: the path relative to $HOME below the folder.
athome_backup() {
  if [ -z "${ATHOME_BACKUP_DIR:-}" ]; then
    _ab_base="$HOME/.local/state/athome/backup"
    _ab_name="$(date -u +%Y%m%dT%H%M%SZ)"
    mkdir -p "$_ab_base"
    _ab_dir="$_ab_base/$_ab_name"
    _ab_n=0
    until mkdir "$_ab_dir" 2>/dev/null; do
      _ab_n=$((_ab_n + 1))
      _ab_dir="$_ab_base/$_ab_name-$_ab_n"
    done
    ATHOME_BACKUP_DIR="$_ab_dir"
    export ATHOME_BACKUP_DIR
  fi
  for _ab_path in "$@"; do
    [ -e "$_ab_path" ] || [ -L "$_ab_path" ] || continue
    _ab_rel="${_ab_path#"$HOME"/}"
    _ab_dest="$ATHOME_BACKUP_DIR/$_ab_rel"
    _ab_n=0
    while [ -e "$_ab_dest" ] || [ -L "$_ab_dest" ]; do
      _ab_n=$((_ab_n + 1))
      _ab_dest="$ATHOME_BACKUP_DIR/$_ab_rel.$_ab_n"
    done
    mkdir -p "$(dirname "$_ab_dest")"
    mv "$_ab_path" "$_ab_dest"
  done
}
