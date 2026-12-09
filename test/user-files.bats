#!/usr/bin/env bats
# Files the user owns (~/.zshrc, ~/.ssh/config, ~/.gitconfig, the git, tmux and
# ghostty configs and more): `athome files sync` keeps one marked include line or
# block in each, and the themed configs are written once when missing (create_).
# The include and legacy-drop rules are unit tests in internal/files; what stays
# here needs real tools (ssh, git, ghostty). Sync runs the built binary against a
# temp HOME, and templates are rendered with chezmoi, never applied.

bats_require_minimum_version 1.5.0

setup_file() {
  ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  export ATHOME_BIN=
  if command -v go >/dev/null; then
    (cd "$ROOT" && go build -o "$BATS_FILE_TMPDIR/athome" ./cmd/athome)
    ATHOME_BIN="$BATS_FILE_TMPDIR/athome"
  fi
}

setup() {
  unset TMUX GROFE ATHOME_CI ATHOME_BACKUP_DIR
  ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  command -v chezmoi >/dev/null || skip "chezmoi not installed"
  TMP="$BATS_TEST_TMPDIR"
  DEST="$TMP/home"
  mkdir -p "$DEST/.ssh"
  for t in personal work; do
    printf '[data]\n  machineType = "%s"\n' "$t" >"$TMP/$t.toml"
  done
  printf '[data]\n  machineType = "remote"\n  machineName = "box"\n  scope = "work/x"\n' >"$TMP/remote.toml"
}

# seed_legacy: the old bodies chezmoi renders for the sync to drop.
seed_legacy() {
  local v d="$DEST/.config/athome/files/legacy"
  mkdir -p "$d/zshrc" "$d/ssh"
  for v in "$ROOT"/home/.chezmoitemplates/legacy/zshrc/v*; do cp "$v" "$d/zshrc/"; done
  for v in "$ROOT"/home/.chezmoitemplates/legacy/ssh-config/v*; do
    chezmoi --source "$ROOT/home" --config "$TMP/personal.toml" execute-template <"$v" >"$d/ssh/$(basename "$v")"
  done
}

# sync_files: `athome files sync` against $DEST, with every XDG dir inside it.
sync_files() {
  [ -n "$ATHOME_BIN" ] || skip "go not installed"
  seed_legacy
  HOME="$DEST" XDG_CONFIG_HOME="$DEST/.config" XDG_STATE_HOME="$DEST/.local/state" \
    "$ATHOME_BIN" files sync --non-interactive
}

# old_ssh: what athome used to render as the whole ~/.ssh/config.
# The old ssh file is base.conf's body under the old header (templates.bats
# checks that against test/fixtures/ssh-config), rendered for this host.
old_ssh() {
  printf '# ~/.ssh/config \xe2\x80\x94 managed by chezmoi\n\n'
  chezmoi --source "$ROOT/home" --config "$TMP/${1:-personal}.toml" execute-template \
    <"$ROOT/home/private_dot_ssh/private_athome/private_base.conf.tmpl" | tail -n +8 |
    perl -pe 's{see ~/.config/git/config includeIf}{see ~/.gitconfig includeIf}'
}

# ── ~/.ssh/config ────────────────────────────────────────────────────────────

@test "ssh config: ssh resolves athome's github.com and the user's config.d hosts through the chain" {
  command -v ssh >/dev/null || skip "ssh not installed"
  mkdir -p "$DEST/.ssh/athome" "$DEST/.ssh/config.d"
  perl -pe 's/\.chezmoi\.hostname/"fixture"/g' "$ROOT/home/private_dot_ssh/private_athome/private_base.conf.tmpl" |
    chezmoi --source "$ROOT/home" --config "$TMP/personal.toml" execute-template >"$DEST/.ssh/athome/base.conf"
  printf 'Host acme-dev\n    HostName dev.acme.example\n' >"$DEST/.ssh/athome/config"
  printf 'Host mybox\n    HostName mybox.example\n' >"$DEST/.ssh/config.d/mine"
  { old_ssh; printf '\nHost *\n    Include config.d/*\n'; } >"$DEST/.ssh/config"
  sync_files
  # Relative Includes resolve against the config file's own ~/.ssh: HOME for ssh alone.
  ssh_g() { HOME="$DEST" ssh -G -F "$DEST/.ssh/config" "$1"; }
  run ssh_g github.com
  [[ "$output" == *$'\nidentitiesonly yes\n'* ]]
  echo "$output" | grep -q '^identityfile .*/.ssh/fixture_ed25519$'
  run ssh_g acme-dev
  echo "$output" | grep -qx 'hostname dev.acme.example'
  run ssh_g mybox
  echo "$output" | grep -qx 'hostname mybox.example'
}

# ── git ──────────────────────────────────────────────────────────────────────

@test "git: athome's settings render into athome.gitconfig on both OSes" {
  for t in personal work; do
    for os in darwin linux; do
      printf '[data]\n  machineType = "%s"\n  name_personal = "P"\n  email_personal = "p@example.org"\n' "$t" >"$TMP/g.toml"
      perl -pe "s/\.chezmoi\.os/\"$os\"/g" "$ROOT/home/dot_config/git/athome.gitconfig.tmpl" |
        chezmoi --source "$ROOT/home" --config "$TMP/g.toml" execute-template >"$TMP/gitconfig"
      [ "$(git config -f "$TMP/gitconfig" url.git@github.com:.pushInsteadOf)" = "https://github.com/" ]
    done
  done
  # The per-directory identities come from ~/.gitconfig, which sync fills.
  rm -f "$DEST/.gitconfig"
  sync_files
  # shellcheck disable=SC2088 # the literal value git stores
  [ "$(git config -f "$DEST/.gitconfig" includeIf.gitdir:~/work/.path)" = "~/.gitconfig-work" ]
}

@test "git: a value in ~/.gitconfig wins over athome's, and git config --global writes there" {
  mkdir -p "$DEST/.config/git"
  printf '[pull]\n\trebase = true\n' >"$DEST/.config/git/athome.gitconfig"
  rm -f "$DEST/.gitconfig"
  sync_files
  HOME="$DEST" XDG_CONFIG_HOME="$DEST/.config" git config --global pull.rebase false
  grep -q 'rebase = false' "$DEST/.gitconfig"
  run ! grep -q 'rebase = false' "$DEST/.config/git/athome.gitconfig"
  [ "$(HOME="$DEST" XDG_CONFIG_HOME="$DEST/.config" git config pull.rebase)" = "false" ]
}

# ── ghostty ──────────────────────────────────────────────────────────────────

# ghostty_athome: athome's own ghostty file, rendered when it is a template.
ghostty_athome() {
  local src="$ROOT/home/dot_config/ghostty/athome"
  if [ -f "$src.tmpl" ]; then
    chezmoi --source "$ROOT/home" --config "$TMP/personal.toml" execute-template <"$src.tmpl"
  else
    cat "$src"
  fi
}

@test "ghostty: config holds the include alone, athome ends with ?theme and ?local" {
  rm -f "$DEST/.config/ghostty/config"
  sync_files
  [ "$(cat "$DEST/.config/ghostty/config")" = "$(printf '# athome\nconfig-file = ?athome')" ]
  [ "$(ghostty_athome | tail -n 2)" = "$(printf 'config-file = ?theme\nconfig-file = ?local')" ]
}

@test "ghostty: a setting in local beats athome's" {
  command -v ghostty >/dev/null || skip "ghostty not installed"
  mkdir -p "$DEST/.config/ghostty"
  ghostty_athome >"$DEST/.config/ghostty/athome"
  printf 'font-size = 20\n' >"$DEST/.config/ghostty/local"
  sync_files
  run env HOME="$DEST" XDG_CONFIG_HOME="$DEST/.config" ghostty +show-config
  [ "$status" -eq 0 ]
  grep -qx 'font-size = 20' <<<"$output"
}

# ── themed configs ───────────────────────────────────────────────────────────

@test "themed configs: create_ only, so apply never resets a theme pick" {
  for f in gh-dash/config.yml slk/config.toml niri/config.kdl; do
    d="$ROOT/home/dot_config/${f%/*}"
    [ -f "$d/create_${f#*/}.tmpl" ]
    [ -z "$(ls "$d"/modify_* 2>/dev/null)" ]
  done
  mkdir -p "$DEST/.config/slk" "$DEST/.config/gh-dash"
  printf 'theme = "Everforest Light"\n' >"$DEST/.config/slk/config.toml"
  printf 'theme: mine\n' >"$DEST/.config/gh-dash/config.yml"
  chezmoi --source "$ROOT/home" --config "$TMP/personal.toml" --destination "$DEST" \
    --persistent-state "$TMP/state.db" status "$DEST/.config/slk/config.toml" "$DEST/.config/gh-dash/config.yml" >"$TMP/status"
  [ ! -s "$TMP/status" ]
}

@test "themed configs: a missing file gets the repo's version" {
  for t in personal work; do
    for f in gh-dash/config.yml niri/config.kdl; do
      chezmoi --source "$ROOT/home" --config "$TMP/$t.toml" execute-template <"$ROOT/home/dot_config/${f%/*}/create_${f#*/}.tmpl" >"$TMP/out"
      cmp "$TMP/out" "$ROOT/home/.chezmoitemplates/$f"
    done
    { cat "$TMP/$t.toml"; printf '  slack_default_workspace = ""\n  slack_team_id = ""\n'; } >"$TMP/slk.toml"
    chezmoi --source "$ROOT/home" --config "$TMP/slk.toml" execute-template <"$ROOT/home/dot_config/slk/create_config.toml.tmpl" | grep -q '^theme *= '
  done
}

# ── containers ───────────────────────────────────────────────────────────────

@test "containers: athome's registry settings are a drop-in, registries.conf stays the user's" {
  [ -f "$ROOT/home/dot_config/containers/registries.conf.d/athome.conf" ]
  [ ! -e "$ROOT/home/dot_config/containers/registries.conf" ]
  grep -qx 'unqualified-search-registries = \["docker.io"\]' "$ROOT/home/dot_config/containers/registries.conf.d/athome.conf"
}

@test "containers: the podman VM runs amd64 images under Rosetta, not QEMU" {
  conf="$ROOT/home/dot_config/containers/containers.conf.d/athome.conf"
  awk '/^\[/{s=$0} s=="[machine]" && /^rosetta = true$/{f=1} END{exit !f}' "$conf"
  grep -q "softwareupdate --install-rosetta" "$ROOT/home/.chezmoiscripts/run_once_10-setup-podman.sh.tmpl"
}

# ── review follow-ups: lines athome never wrote survive migration ───────────
