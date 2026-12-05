# AGENTS.md — operational runbook for future Claude / LLM agents working in this repo

This file captures the *non-obvious* operational knowledge an agent needs to safely modify the `morrieinmaas/athome` chezmoi setup without breaking the user's running machines. It complements `README.md` (which is for humans setting things up the first time).

**Read this BEFORE running `chezmoi apply --force`, before touching anything under `home/dot_config/niri/`, and before bumping a tag.**

---

## The most important rule: capture user state BEFORE apply --force

`chezmoi apply --force` overwrites destination files from the source tree. It does NOT uninstall packages. It does NOT touch files chezmoi has never managed.

Before running `apply --force` on a user's machine, ALWAYS:

```bash
# 1. PREVIEW. Shows every diff between source and destination. No writes.
chezmoi diff

# 2. For any file with user-tuned local state you want to preserve, capture FIRST:
chezmoi add <path>
# e.g. copy keys from ~/.local/state/noctalia/settings.toml into home/dot_config/noctalia/athome.toml
#      chezmoi add ~/.config/some-tool/      # any other tool the user has configured

# 3. Verify the capture landed in chezmoi source:
chezmoi cd && git status && git diff HEAD home/dot_config/<thing>/ | head

# 4. Commit captured state so future installs reproduce it:
git add . && git commit -m "feat(<scope>): capture <user-tuned config>"
git push

# 5. NOW apply is safe — destination matches source for captured paths.
chezmoi apply --force
```

**Why this matters**: the user spends real time configuring tools via their UIs (Noctalia's wallpaper picker, theme tuning, etc.). Those tools write to `~/.config/<tool>/`. Until you `chezmoi add` those paths, chezmoi doesn't know they exist and `apply --force` won't clobber them — but it also won't re-create them on a fresh install. The capture step is what makes a setup truly reproducible.

## Files chezmoi DOES manage vs LEAVES ALONE

`chezmoi apply` only touches paths that exist in the source tree under `home/` (per `.chezmoiroot`). Anything else is invisible to chezmoi.

| Path on disk | Managed by chezmoi? |
| --- | --- |
| `~/.zsh/athome.zsh`, `~/.config/git/athome.gitconfig`, `~/.ssh/athome/base.conf`, `~/.config/ghostty/athome`, `~/.config/tmux/athome.conf`, etc. | Yes — sources are under `home/dot_*` |
| `~/.zshrc`, `~/.zshenv`, `~/.ssh/config`, `~/.gitconfig`, `~/.aws/config`, `~/.config/{git,tmux,ghostty,canopy}/…`, `~/.config/{gh-dash,slk,niri}/…` | The user's. `athome files sync` (internal/files) keeps one marked include line, marked gitconfig blocks or add-only aws keys in them; the themed configs are written once when missing (`create_`); see docs/customizing.md |
| `~/Pictures/Wallpapers/` | Yes — ships a plain black default (`black.png`); the user drops their own images in and picks via Noctalia's UI |
| `~/.config/noctalia/athome.toml` | Yes — athome's Noctalia defaults (builtin scheme, dark, gtk/qt templates, bar). Noctalia merges every `*.toml` there |
| `~/.local/state/noctalia/settings.toml` | **No** — Noctalia's settings window and `noctalia msg` write it, and it loads LAST, so the user's choices win over `athome.toml`. Never ship it (athome once did, `create_`-once, and its `[theme]` blocked every later default) |
| `~/.local/state/*`, `~/.cache/*` | No — runtime state, never tracked |
| Secrets | **Two models** (see `docs/secrets.md`). **Default/preferred = B**: mise + plaintext `~/.secrets/<repo>/.env`, Bitwarden as backup (works offline, no unlock to use; via `athome secrets backup`/`athome secrets restore`). **Exception = A**: direnv `use_rbw` — pulled from Bitwarden at runtime, nothing on disk (high-sensitivity/shared machines). Neither path is chezmoi-managed — `~/.secrets/<repo>/.env` is restored by `athome secrets restore`, never `chezmoi apply`. The dedicated `~/.secrets/` tree keeps secrets out of `~/.config` so the dotfiles repo can manage `~/.config/*` cleanly. |

Use `.chezmoiignore` to gate OS-specific **paths**: a file that has no meaning at
all on the other OS, like the Wayland-shell configs the existing block at
`home/.chezmoiignore` already filters off macOS. **Add to that block** when
shipping new Linux-only config of that kind.

Gate on the OS *inside* a file instead when the file ships everywhere and only
some of its contents differ. Two ways, and which one depends on who reads it:

- **A chezmoi template conditional**, `{{ if eq .chezmoi.os "darwin" }}`, when
  the value is decided at apply time and the reader is a plain config file.
  `dot_zsh/path.zsh.tmpl` and `dot_zsh/exports.zsh.tmpl` do this.
- **A runtime conditional in the shell itself**, `case "$OSTYPE"`, when the
  reader is a shell that already knows which OS it is on. `dot_zsh/athome.zsh`
  picks between `dot_zsh/aliases-darwin.zsh` and `dot_zsh/aliases-linux.zsh`
  that way, and both files ship to both machines.

The reason to prefer the last one where it applies: a file that is absent and a
file that `.chezmoiignore` filtered out look identical on disk and are very
different problems, so shipping both and letting the shell choose keeps
`chezmoi diff` showing the whole picture on either machine.

## Files the user owns: one marked line, or written once

`~/.zshrc`, `~/.zshenv`, `~/.ssh/config`, `~/.gitconfig`, `~/.aws/config`, the git,
tmux, ghostty and canopy configs, and the mise, jj, podman, direnv and grofe configs
belong to the user and to the tools that append to them. chezmoi never writes them:
athome's content lives in files it owns (`~/.zsh/athome.zsh`,
`~/.ssh/athome/base.conf`, `~/.config/git/athome.gitconfig`, the `conf.d` drop-ins).
Only the Go package `internal/files` edits a user file, through `athome files sync`:
one `# athome` marker plus include line at the top (above the first `Host` in
ssh), marked `includeIf` blocks appended to `~/.gitconfig`, and add-only keys in
`~/.aws/config`. It also drops the old whole-file bodies older versions wrote.
Anything athome moves out of the way goes to the run's backup folder
(`~/.local/state/athome/backup/<UTC timestamp>/`, `files.Backup` in Go,
`athome_backup` from `home/.chezmoitemplates/backup.sh` in scripts); a plain delete
of a config target under `$HOME` fails `test/no-plain-deletes.bats` unless it is on
`test/fixtures/allowed-deletes.txt`. Never turn these back into plain managed files
or `modify_` scripts. The table in `docs/customizing.md` ("What athome owns vs what
you own") is the contract; keep it current when a file moves between the two.

## Theme-aware configs are `create_` files

`~/.config/niri/config.kdl`, `~/.config/slk/config.toml` and
`~/.config/gh-dash/config.yml` are recoloured at runtime by `theme`. Their real
content lives in `home/.chezmoitemplates/{niri,slk,gh-dash}/`; the files under
`home/dot_config/` are `create_*.tmpl`, written only when the target is missing,
so apply never resets a theme pick or a user edit. The cost: repo changes reach
new installs only. Edit the `.chezmoitemplates` copy. Don't turn them back into
plain managed files, and don't `chezmoi add` them: that brings back the
apply-vs-theme fight. Ghostty uses an unmanaged `~/.config/ghostty/theme`
include instead.

## Tag discipline

`scripts/bootstrap.sh` defaults `--ref` to the latest git tag (via `git describe --tags --abbrev=0`). **Stale tags = old behavior on every new install.**

Whenever you commit a fix that should be the default for new installs, **push a tag**:

```bash
git tag -a v<X.Y.Z> -m "<one-line summary of what's new since prior tag>"
git push origin v<X.Y.Z>
```

Semver discipline (loose):

- **patch** (`vX.Y.z`): bugfix, no behavior change for happy-path users (e.g., missing package added; race fixed).
- **minor** (`vX.y.0`): user-visible feature shift (e.g., a shell-stack swap; layout reorg).
- **major** (`vX.0.0`): would require a manual migration step from a user on a prior tag.

> History note: the public repo starts at `v0.1.0` — the git history was squashed
> to a single root commit to drop accumulated PII before open-sourcing. There are
> no older tags or commit SHAs; don't reference them.

## Drift detection workflow (the loop you'll run a lot)

```bash
# On any user machine after time has passed:
cd ~/.local/share/chezmoi
git fetch origin
git log HEAD..origin/main --oneline      # what's new upstream
chezmoi diff                              # what would change locally

# Triage the diff:
#   - upstream changes to files I don't care about → just apply
#   - upstream changes to files where I have local edits → either:
#       (a) capture local first: chezmoi add <path>; merge upstream in
#       (b) discard local: chezmoi apply --force <path>
#       (c) merge interactively: chezmoi merge <path>

# Apply once you've decided:
git pull
chezmoi apply --force        # if you've already captured anything precious
# OR
chezmoi apply --interactive  # prompts per file
```

## Known pitfalls

Failure modes we hit and fixed — kept as operational knowledge (commit SHAs are
gone after the history squash; the fixes live in the current tree).

| Symptom | Root cause | Fix (current behavior) |
| --- | --- | --- |
| `git pull` in `~/.local/share/chezmoi` fails with "Could not resolve hostname github-personal" | gitconfig's `url.insteadOf` rewrote to an SSH alias that wasn't in `~/.ssh/config` yet | bootstrap.sh AND chezmoi `run_before_00` seed the SSH host aliases first |
| niri config silently doesn't apply (no Mod keys, no rounded corners, the shell reports "failed to parse config file") | niri config has a parse error — cascade affects every customization at once | keep `home/.chezmoitemplates/niri/config.kdl` valid against the current niri schema |
| `chezmoi apply` hangs on file-modified prompt with broken TTY input in tmux | Default `chezmoi apply` prompts when destination diverges from source; the prompt input is flaky in tmux | bootstrap passes `--force` to `chezmoi init --apply` |
| Bootstrap uploads a work SSH key to GitHub on a personal machine | SSH keygen + upload looped over all three identities regardless of `--machine` | gate by the `IDENTITIES` array |
| First boot lands in TTY not a graphical login | archinstall's Niri profile pins lightdm, our setup expects greetd | `run_once_11` replaces only GDM or no DM (with greetd + noctalia-greeter, else GDM); any other DM is left alone |
| Login is GDM's GNOME look while the lock screen is Noctalia's | GDM was the DM | Arch: greetd + `noctalia-greeter`, niri default via `/var/lib/noctalia-greeter/greeter.toml`, GNOME in its session picker; GDM stays installed but disabled as a fallback |
| Screen freezes on the login or lock screen after resume from hibernate (Intel laptop) | i915 panel self refresh (PSR) | `run_once_28` writes `/etc/modprobe.d/athome-i915.conf` (`enable_psr=0`) and rebuilds the initramfs; after a reboot `cat /sys/module/i915/parameters/enable_psr` prints 0 |
| zsh's Ctrl+A prints literal `^A` | `$EDITOR=nvim` triggers zsh's vi-mode auto-detect (substring match on "vi") | force `bindkey -e` |
| Git push / ssh auth | GPG/gpg-agent retired (Phase 5). SSH keys are passphrase-less (`ssh-keygen -N ""`) and pinned per-host via `IdentityFile` + `IdentitiesOnly`, so ssh + SSH commit signing read the key files directly — **no agent needed**. Don't re-introduce an `SSH_AUTH_SOCK` override pointing at a gpg/ssh agent. | Phase 5 design |
| Noctalia bar says "wifi disabled" but `nmcli` works | Noctalia shells out to `nmcli` (not D-Bus); needs to be RESTARTED after switching backend so `nmcli -t monitor` re-attaches | `networkmanager` is pinned; recover with `pkill -x noctalia && noctalia -d` |
| Noctalia never spawns on niri start | v4 only: `noctalia-shell` was a Quickshell config NAME, not a binary. **v5 ships a real `noctalia` binary** and is launched directly | spawn-at-startup uses `noctalia` |
| Bootstrap installs an outdated shell stack on a fresh box | bootstrap defaulted `--ref` to a stale tag | tag after every shell-stack change |
| `--machine work` / `ATHOME_WORK_EMAIL` ignored; chezmoi prompts for every value on first `init` despite "pre-filled" flags | `chezmoi --promptString KEY=VAL` matches on the prompt's **display text**, not the field name (`promptStringOnce . "machineType" "Machine type …"`) — so `--promptString machineType=…` was silently dropped | bootstrap seeds answers into `~/.config/chezmoi/chezmoi.toml` `[data]` **before** `chezmoi init` (`promptStringOnce` reuses existing data → no prompt), resolved `ATHOME_*` env → `--config` TOML (`examples/bootstrap.toml.example`) → derivation. Don't reintroduce `--promptString field=…`. |

## Things Noctalia replaces — don't double-spawn

Noctalia provides these natively. Do NOT add them to `packages.yaml` or `spawn-at-startup`.
IPC is `noctalia msg <command>` in v5; v4's `qs -c noctalia-shell ipc call <a> <b>` is gone:

- launcher (was fuzzel): `noctalia msg panel-toggle launcher`
- notifications (was mako): built-in; `noctalia msg notification-clear-history`, `notification-dnd-toggle`
- lockscreen (was swaylock): `noctalia msg session lock` (also suspend/logout/reboot/shutdown)
- idle handler (was swayidle): built-in
- clipboard history (was cliphist): `noctalia msg panel-toggle launcher clipboard`
- polkit agent (was polkit-gnome) — Noctalia ships its own
- wallpaper daemon (was swww as primary): `noctalia msg wallpaper-next|-random|-set|-get`
- media/volume/brightness keys: `noctalia msg volume-up|volume-mute|mic-mute|brightness-up|media toggle`

**Login screen: greetd + `noctalia-greeter`** (Arch, docs.noctalia.dev/greeter). greetd runs `/usr/bin/noctalia-greeter-session`, never the `noctalia-greeter` client. `run_once_11` sets niri as the default in `/var/lib/noctalia-greeter/greeter.toml` only when that file does not exist; GNOME is in the session picker (best-effort under this greeter). `[shell.greeter_sync]` in `athome.toml` keeps its look in step with the shell. On Arch GDM stays installed but disabled, as the fallback. On Fedora (no `noctalia-greeter` package yet) GDM remains the active DM, with niri as the AccountsService default and GNOME at the gear. To go back: `sudo systemctl disable greetd && sudo systemctl enable gdm`.

Authoritative IPC verb list: `noctalia msg --help` on the machine (57 verbs in v5.1.0). The old v4 pointer was `Services/Control/IPCService.qml` in the noctalia-shell repo.

## Packaging discipline

**Two installers, one dividing line.** Portable & user-space → **mise**; GUI / OS-integration / library / privileged → the **native PM** (`nb`/brew on macOS, `yay` on Arch).

- **mise** (`home/dot_config/mise/config.toml` `[tools]`) owns ALL portable tooling on both OSes: language runtimes + the modern-CLI set. Bare names resolve via mise's registry (aqua/ubi backend) — `cargo:` prefix only for tools not in the registry (procs, tealdeer, just-lsp). This is what killed the old per-OS name-translation lists. mise itself is curl-bootstrapped (`mise.run`), NOT a brew/pacman package — don't re-add it to `packages.yaml`.
- **`packages.yaml`** is native-only now: casks, the niri/Noctalia desktop stack, fonts, libraries, podman/syncthing, `uv` (Python), and a few OS-integrated CLIs kept native on purpose (ICMP tools needing caps: `bandwhich`/`gping`/`trippy`; npm daemon `prettierd`). **Adding a portable CLI? It goes in mise, not here.**
- **The native-exception rule:** a tool that's invoked OUTSIDE an interactive shell — global git hooks, systemd services, the bootstrap — must be native, NOT mise. mise is only activated in interactive shells (+ shims-on-PATH via `path.zsh`, which those contexts don't source), so a mise shim wouldn't be found and the tool would silently no-op. This is why **`gitleaks`** (global pre-commit hook) and **`rbw`** (used by direnv, but load-bearing for secrets) are in `packages.yaml`, not `[tools]`. Same reasoning applies to anything a hook/service ever shells out to.

Adding a tool, decide: is it a portable single-binary CLI? → mise `[tools]`. Is it a GUI app, font, library, system service, or something needing root/caps? → `packages.yaml`.

All Linux `packages.yaml` entries go through `yay`. The split between `linux.pacman` and `linux.aur` is an organizational hint (which repo it lives in upstream), not a behavioral switch.

`networkmanager` is **required** by Noctalia's NetworkService (shells out to `nmcli`) — pinned in `linux.pacman`. Don't drop it.

mise-managed tools are on PATH via `~/.local/share/mise/shims` (added in `path.zsh.tmpl`) so they resolve in non-interactive shells and in `completions.zsh` BEFORE `mise activate` fires (e.g. `zoxide init`). After changing `[tools]`, a `mise install && mise reshim` (run_once_06 does this) is what makes the new binary appear.

## Authoritative sources for tools we ship

When you need ground truth (rather than my paraphrase), go here:

| Tool | Authoritative source |
| --- | --- |
| niri config grammar | [niri-wm/niri](https://github.com/niri-wm/niri) — `niri-config/src/lib.rs` for the actual struct definitions |
| niri compositor settings for Noctalia | [docs.noctalia.dev/noctalia](https://docs.noctalia.dev/noctalia/) (v5; the v4 docs tree is unmaintained) |
| Noctalia IPC verbs | [`noctalia-dev/noctalia-shell` — `Services/Control/IPCService.qml`](https://github.com/noctalia-dev/noctalia-shell/blob/main/Services/Control/IPCService.qml) |
| opensessions sidebar (tmux) | [`Ataraxy-Labs/opensessions` — `docs/reference/`](https://github.com/Ataraxy-Labs/opensessions/tree/main/docs/reference) — `~/.config/opensessions/config.json` fields, built-in theme names, programmatic API |
| chezmoi `.chezmoiroot`, `chezmoi add --autotemplate`, `chezmoi state` | [chezmoi.io](https://www.chezmoi.io/) — `Reference / Special files and directories` |
| mise `[tools]` backends, registry short-names, `cargo:`/`ubi:`/`aqua:` syntax | [mise.jdx.dev](https://mise.jdx.dev/) — `Dev Tools / Registry` and `Backends`; the registry source is the per-tool `registry/*.toml` files in [jdx/mise](https://github.com/jdx/mise/tree/main/registry) |

## When in doubt: ask for diagnostics before pushing more code

After a sequence of "this should work" → "no it doesn't" cycles, **stop pushing code and ask the user for a diagnostic dump** instead. The pattern that's worked best in this repo:

```bash
{ echo "=== display ==="; ls -la /etc/systemd/system/display-manager.service 2>&1; systemctl is-enabled greetd gdm lightdm ly 2>&1
  echo; echo "=== LUKS ==="; lsblk -f | head -20
  echo; echo "=== noctalia ==="; pacman -Q noctalia-shell 2>&1; pgrep -la qs 2>&1
  echo; echo "=== failing services ==="; systemctl --user --failed --no-pager 2>&1; systemctl --failed --no-pager 2>&1
  echo; echo "=== shell errors ==="; journalctl --user -b 0 2>&1 | grep -iE 'fail|error|missing|refused' | sort -u | head -25
} | gh gist create --filename diag.txt --secret --desc "thinkpad triage"
```

The gist URL is paste-able into a chat for a remote agent to read with `gh gist view <url>`.

---

*Last updated: 2026-09-27. Since the 2026-06-05 entry: tmux handed over to
[canopy](https://github.com/morrieinmaas/canopy), pinned by tag in
`run_onchange_18` rather than tracking its main branch; the zsh alias files
split into a common set plus one per OS. Earlier: the tooling & secrets
migration, mise-primary toolchain, nanobrew on macOS, NetBird mesh,
Bitwarden+rbw (GPG/pass/age retired), Zed by default. `Ideas.md` retired into
`README.md`. Tag after applying on a machine.*
