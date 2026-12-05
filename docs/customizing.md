# Customizing & day-to-day

How to add packages, add config values, and keep your live machine in sync with
the repo without losing edits.

## The two phases (bootstrap vs apply)

- **`mise run bootstrap`** = *baseline*: chezmoi, mise, ssh keys, the package
  **manager**, `gh` + `rbw`, project dirs, and your config **files**. It does NOT
  install the full package set (it runs `chezmoi init --apply --exclude=scripts`).
- **`mise run apply`** = *convergence*: installs the full package set and runs
  the desktop/setup scripts. **Run it once after bootstrap, and any time after.**
  It's idempotent — re-running converges and is a fast no-op when nothing changed.

So a fresh machine is: `./scripts/install-mise.sh` → `mise run bootstrap` →
`mise run apply`.

## Interactive vs non-interactive bootstrap

On a terminal `athome init` shows a full-screen form first; pass `--plain` (or set
`ATHOME_PLAIN=1`) for the line prompts described below. Your answers are stored in the
`[data]` table of `~/.config/chezmoi/chezmoi.toml` (private, never in the repo). To change
them, rerun `athome init`: the form starts from what is stored there, and the rest of the
run skips what is already done.

`mise run bootstrap` is **interactive by default** — it asks about the choices
below. Add **`--non-interactive`** (or `-y`), or just run without a TTY (CI,
pipes), to skip all prompts and take the defaults — which a `bootstrap.toml`
(`--config`) or `ATHOME_*` env var can override:

| Prompt | `bootstrap.toml` key | Default |
|---|---|---|
| Use Bitwarden for secrets? | `useBitwarden` | `true` (`false` = local-only) |
| SSH key found — use / generate / reupload? | `sshKeyAction` | `use` |
| No SSH key — create one? | `generateSshKey` | `true` |

So the same script runs three ways: `./scripts/bootstrap.sh` (interactive),
`--non-interactive` (defaults), or `--non-interactive --config bootstrap.toml`
(custom, hands-off — what the e2e uses).

**Bitwarden is never a gate.** Declining it (or `useBitwarden=false`) gives a
*complete* local setup: `~/.secrets/` is created, ready for hand-populated
`<repo>/.env` files; run `bw-setup` anytime later to sync from Bitwarden.

## Adding a package

Packages live in `home/.chezmoidata/packages.yaml`, split by OS. The dividing
line (see `AGENTS.md`): **portable single-binary CLIs go in mise**
(`home/dot_config/mise/conf.d/athome.toml` `[tools]`); **GUI apps, fonts, libraries,
system/desktop packages, and anything needed outside an interactive shell go in
`packages.yaml`**.

1. Pick the right section in `packages.yaml`:
   - `common` — same package name on Homebrew **and** pacman/AUR (installed on
     macOS via `nb`, on Arch via `yay`).
   - `darwin.brew_formulae` / `darwin.brew_casks` — macOS-only (CLI / GUI app).
   - `linux.pacman` (official repo) / `linux.aur` — Arch. The split is an
     organizational hint; both install through `yay`.
   - `fedora.dnf` / `fedora.copr` — Fedora is self-contained (does **not** layer
     `common`), so add Fedora names here explicitly.
2. Add the canonical package name (e.g. `gh` on brew/dnf is `github-cli` on Arch).
3. `mise run apply`. chezmoi re-hashes `packages.yaml`, so
   `run_onchange_02-install-packages.sh.tmpl` re-runs and installs it.

> Portable tool instead? Add it to `home/dot_config/mise/conf.d/athome.toml` `[tools]`
> and `mise run apply` (or `mise install`).

### Extra packages without editing `packages.yaml` (overlay / BYO)

To add packages on a single machine, or in a fork that keeps these dotfiles as
the default, use either overlay — both install on every `mise run apply` via the
OS's PM, idempotently (`run_after_05-install-extra-packages.sh`):

- **Per-machine file** (recommended): `~/.config/athome/extra-packages`, one
  package per line (`#` comments allowed). Never tracked; edits take effect on
  the next `mise run apply`.
  ```
  # ~/.config/athome/extra-packages
  htop
  lazygit
  ```
- **Bootstrap config / data key**: set `extraPackages = "htop lazygit"` in your
  `bootstrap.toml` (see `examples/bootstrap.toml.example`) or answer the
  `extraPackages` prompt — stored in chezmoi `[data].extra_packages`.

Names are **your responsibility per-OS** (the curated cross-OS set stays in
`packages.yaml`).

## Adding a config value (chezmoi data key)

Per-machine values (names, emails, URLs, flags) live in chezmoi `[data]`.

1. Add a prompt in `home/.chezmoi.toml.tmpl` (the `promptStringOnce` block) and a
   line in `[data]`, e.g. `my_key = {{ $myKey | quote }}`.
2. Reference it in any template as `{{ .my_key }}`.
3. Optionally add it to `examples/bootstrap.toml.example` so it can be
   pre-answered non-interactively.

Values are cached in `~/.config/chezmoi/chezmoi.toml` after first run. To change
one later, edit that file directly (it's your private cache, not tracked).

## Context colours and the remote prompt

Each context has one colour, an ANSI colour name, in `home/.chezmoidata/contextColors.toml`:

```toml
[contextColors]
    work     = "yellow"
    personal = "green"
    sidebiz  = "magenta"
```

ANSI colours come from your terminal's palette, so they follow your terminal theme. On a
[remote machine](remote-machines.md) the starship prompt's host segment becomes
`<machine> · <scope>` in the scope's context colour; on the laptop the prompt is unchanged.

## Headless packages

A [remote machine](remote-machines.md) skips GUI packages. In `packages.yaml`, a GUI app or a
piece of the desktop stack in a shared list is written as a map instead of a plain name:

```yaml
  - {name: ghostty, gui: true}
```

Remote machines skip those entries and every macOS cask; everything else installs as usual.

## Bumping grofe or canopy

One edit: change `grofe` (a release tag such as `v0.3.1`) or `canopy` (a tag or commit) in
`home/.chezmoidata/pins.toml`. The install scripts render the pins, so the next `chezmoi apply`
(or `athome update`) reinstalls the tool; `athome status` compares what is installed with the pin.

`pins.athome` is different: it is a floor, not a version to bump with every release.
`run_14-install-athome` installs it only where athome is missing, older, or its `athome version`
fails, so raise it
only when every machine must have at least that athome; `athome update` does the rest.

## What athome owns vs what you own

Some files in your home folder are yours, and tools append to them too (an
installer adds its completion line to `~/.zshrc`, `git config --global` writes
`~/.gitconfig`). athome never overwrites or deletes those. chezmoi writes only
files athome owns; `athome files sync` (run by `athome init`, `athome update` and
a plain `chezmoi apply`) adds athome's settings to yours in one of three ways (the tools' configs below wait for `athome update` or `athome files sync` when a plain `chezmoi apply` is the first thing to run on an install, since athome cannot ask chezmoi from inside it):

- one include line under a `# athome` marker, at the top of your file (in `ssh`,
  above the first `Host` or `Match` line), which pulls in athome's own file;
- marked `includeIf` blocks appended to `~/.gitconfig`;
- add-only keys in `~/.aws/config`: a missing section or key is added, an
  existing value is never touched.

Anything athome has to move out of the way goes to
`~/.local/state/athome/backup/<UTC timestamp>/`, under its path relative to
`$HOME`. athome never restores a backup by itself.

| Your file | athome's file (managed, apply replaces edits) | What athome adds to yours |
| --- | --- | --- |
| `~/.zshrc` | `~/.zsh/athome.zsh` | one `source` line for it, at the top |
| `~/.zshenv` | `~/.zsh/athome-env.zsh` | one `source` line for it, at the top |
| `~/.ssh/config` | `~/.ssh/athome/base.conf` (and the generated `~/.ssh/athome/config`) | one `Include athome/*.conf` line above every `Host`/`Match` |
| `~/.gitconfig` | `~/.config/git/athome.gitconfig`, `~/.gitconfig-{personal,work,sidebiz}` | the per-directory `includeIf` blocks (and an empty `[user]`), appended at the end |
| `~/.config/git/config` | `~/.config/git/athome.gitconfig` | an `[include]` of it |
| `~/.config/tmux/tmux.conf` | `~/.config/tmux/athome.conf` | a `source-file -q` line for it |
| `~/.config/ghostty/config` | `~/.config/ghostty/athome` | `config-file = ?athome` |
| `~/.config/canopy/user.conf` | `~/.config/canopy/athome.conf` | a `source-file -q` line for it |
| `~/.aws/config` | none (the wanted profiles are in `~/.config/athome/files/aws/config`) | missing profiles and keys, add-only |
| `~/.config/grofe/config.toml`, `~/.config/grofe/user.toml` | `~/.config/grofe/conf.d/00-athome-env.toml`, `99-athome.toml` | nothing: grofe reads the drop-ins itself |
| `~/.config/mise/config.toml` | `~/.config/mise/conf.d/athome.toml` | nothing: mise reads the drop-in itself |
| `~/.config/jj/config.toml` | `~/.config/jj/conf.d/athome.toml` | nothing: jj reads the drop-in itself |
| `~/.config/containers/containers.conf` | `~/.config/containers/containers.conf.d/athome.conf` | nothing: podman reads the drop-in itself |
| `~/.config/direnv/direnvrc` | `~/.config/direnv/lib/athome.sh` | nothing: direnv loads `lib/*.sh` itself |
| `~/.config/containers/registries.conf` | `~/.config/containers/registries.conf.d/athome.conf` | not managed |
| `~/.zprofile` | none | not managed |

Four more things to know:

- **Created files.** When a file in the table is missing, athome creates it
  holding only its marked lines. `athome teardown --dotfiles` takes the marked
  lines out again and moves such a file to the backup folder when nothing else
  is in it. A file you only added to ends up byte for byte as it was.
- **Removed includes.** If you delete athome's include line, `athome update`
  asks before adding it back (`--yes` says yes). Say no and it stays out; add
  it again with `athome files sync --readd-includes`. A plain `chezmoi apply` or
  a run with no terminal never asks: `athome status` lists `include removed: <file>`.
- **Precedence.** zsh, git, tmux and canopy read top to bottom and the last
  value wins, so a line of yours below the include beats athome's. ghostty loads
  `config-file` includes after your whole file: put overrides in
  `~/.config/ghostty/local` (read last), and `athome status` warns when a key in
  your `config` is overridden. ssh takes the first value it finds, and athome's
  `Host *` defaults come first, so override them per host in
  `~/.ssh/config.local` (read before them), not in a later block. `~/.gitconfig`
  is read after `athome.gitconfig`, and athome keeps the `includeIf` blocks after
  your last `[user]` section, so the per-directory identities for `~/personal`,
  `~/work` and `~/sidebiz` still win inside those trees.
- **Written once.** `~/.config/gh-dash/config.yml`, `~/.config/slk/config.toml`,
  `~/.config/niri/config.kdl` and the qt5ct and qt6ct configs are written when
  missing and never touched again (the `theme` command recolours them). To take
  the repo's current version of one, move yours aside and apply.

Migrating from an older athome, where it owned these files whole: `athome init`
and `athome update` first look at what chezmoi last wrote. An include target you
never touched becomes the include stub (the old body is in the backup folder); one
you edited keeps your edit and gains the include. The old `~/.zshrc` and
`~/.ssh/config` bodies are dropped line by line, keeping every line you or a tool
added in or around them. An old `config.toml` of mise, jj, grofe or podman that you
never touched goes to the backup folder; an edited one stays and is reported, and
note that mise's `config.toml` outranks its `conf.d`. An untouched
`~/.config/nvim` is marked with `.athome`; a config of your own is left alone and
reported (`nvim: your own config, athome's not installed`).

The tools with no include mechanism (starship, gh, bat, bottom, btm, lazygit,
lazydocker, zed, opencode, opensessions, fastfetch, matterhorn, superfile,
worktrunk and `direnv.toml`) are your files too. athome keeps only the keys it
wants in them, as a three-way merge per key, and edits by splicing bytes, so your
comments, ordering and unknown keys stay as they are:

- A key you never set is added; one at the value athome last wrote follows athome's
  new value.
- A key you changed is kept, and `athome status` lists `kept your value: <key>`. A value you changed before upgrading to this version stays yours and is listed on every sync until athome stops wanting the key, or takes it over once you delete it. If you delete the whole file, the next sync writes it again from athome's fragment, and those notes are gone.
- A key you deleted stays deleted (`removed by you: <key>`).
- A file that does not parse is left alone (`could not parse: <path>`).
- The first edit of a file puts the original in the backup folder.

Zed's `keymap.json` and the smug project files are replaced whole, only while they
are still what athome last wrote; otherwise they are kept and reported. athome's
wanted keys live in `~/.config/athome/files/<tool>/` (source:
`home/dot_config/athome/files/`).

Every other file under `home/` is athome's, whole. If you edit one live, the next
apply replaces it, and a copy of your edit is first moved to the backup folder
(`athome status` lists `backed up your edit: <path>`).

## Managing drift (don't lose live edits!)

chezmoi's source of truth is the **repo** (`home/…`); `apply` renders source →
`$HOME`. If you edit a **managed** file live (e.g. `~/.config/starship.toml`), the
repo does NOT update, and the next `mise run apply` / `czu` replaces your live edit
with the repo's version; the replaced copy is in the backup folder. Two safe workflows:

- **Edit the source** (preferred): `cze ~/.config/starship.toml` (= `chezmoi
  edit`) opens the *source* file and auto-applies on save → then commit + push.
- **Capture a live edit back**: after editing live, run **`mise run save`** (=
  `chezmoi re-add` + diff) to pull it into the source → commit + push.

Useful checks:

```
mise run status   # what's drifted (M = live edit not in the repo)
mise run diff     # exactly what `apply` would change (and would clobber)
```

Always `mise run diff` before `apply` if you suspect uncaptured live edits.

## Conventions (for editing scripts)

- **Scripts that run *from the repo*** (`scripts/bootstrap.sh`)
  share helpers from **`scripts/lib/`** (`ssh.sh`) — source
  them; don't re-inline.
- **chezmoi `run_*` scripts are islands.** They run rendered-standalone in
  chezmoi's apply context and **cannot `source` `scripts/lib/`**. Shared shell
  helpers live in `home/.chezmoitemplates/` and are pulled in at render time
  (the script must be a `.tmpl`):
  - **follow-up note:** `{{ include ".chezmoitemplates/followup.sh" }}`, then `followup "…"`.
    A script whose rerun has side effects keeps its inline copy, since
    switching would rerun it (run_onchange_03, run_once_08, run_once_after_20).
  - **backups:** `{{ include ".chezmoitemplates/backup.sh" }}` (`athome_backup`, `athome_backup_copy`)

  Each one that needs them carries its *own* small copy of two patterns, by
  design, not oversight:
  - **nanobrew on PATH:** `[[ -d /opt/nanobrew/prefix/bin ]] && export PATH="/opt/nanobrew/prefix/bin:$PATH"`
  - and the `ATHOME_CI` skip guard: `if [ -n "${ATHOME_CI:-}" ]; then echo "…skip…"; exit 0; fi`
  Copy these verbatim into new `run_*` scripts. The github ssh-seed in
  `run_before_00` likewise **mirrors** `scripts/lib/ssh.sh` — keep the two in sync.
