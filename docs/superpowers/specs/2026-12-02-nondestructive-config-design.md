# Non-destructive config provisioning

Status: draft, 2026-12-02. Issue: to be linked.

## Goal

- athome never overwrites or deletes a config file the user or one of their tools owns; it keeps its settings in athome-named files and reaches the user's file only through one marked include line or a tracked key merge.

## Decisions

- athome owns only athome-named files (`athome.*`, `athome/`, `NN-athome.*`, `conf.d/athome.*`).
- A user file gets one marked include line at its top, so the user's own lines win in last-wins tools (git, tmux, zsh, kitty, ghostty).
- ssh is first-wins: `Include athome/*.conf` stays above the first `Host`/`Match`, and the user's overrides keep their place in `~/.ssh/config.local`, which athome's `base.conf` reads before its `Host *` defaults (today's design, kept).
- A missing user file is created holding only the include line.
- Tools that read a whole directory get an athome drop-in and no user-file edit: mise `conf.d`, jj `conf.d`, fish `conf.d`, podman `containers.conf.d`, direnv `lib/`, grofe `conf.d`, sudoers.d, sshd_config.d.
- Tools with no include use a 3-way key merge:
  - athome lists the keys it wants;
  - a missing key is added;
  - a key still holding athome's last-written value is updated;
  - a key the user changed is kept and reported by `athome status`;
  - keys athome never wrote are never touched;
  - the file is backed up before athome's first edit.
- `~/.aws/config` is add-only: athome adds missing profiles and keys and never changes or removes an existing value, `[default]` included.
- When athome's include line is missing on a later run:
  - interactive athome (init, update, TUI) asks "add it back? [Y/n]", default yes;
  - a "no" is remembered per file and not asked again;
  - `--yes` re-adds without asking;
  - a plain non-interactive `chezmoi apply` does not re-add, and `athome status` reports it.
- Deletes move the target to `~/.local/state/athome/backup/<UTC timestamp>/<path relative to $HOME>` instead of `rm -rf`.
- `athome teardown --dotfiles` removes only athome-named files and athome's marked lines, restores backups, and deletes a default file only if athome created it and it still holds only the include line.
- The global git hooks in `~/.config/git/hooks` run the repo's own `.git/hooks/<name>` after their own checks.
- Migration: on the first apply after upgrade, a file whose content equals what athome last rendered (chezmoi's recorded state) becomes the include stub; a file the user changed is kept as is and gets the include line.

## Inventory and target mechanism

| Target | Today | Mechanism after |
| --- | --- | --- |
| `~/.zshrc`, `~/.ssh/config`, `~/.gitconfig` | modify_ with include (done) | unchanged, plus the re-add rule |
| `~/.zshenv` | full overwrite | include line, athome body in `~/.zsh/athome-env.zsh` |
| `~/.config/git/config` | full overwrite | athome body in `~/.config/git/athome.gitconfig`; `~/.config/git/config` gets `[include] path = athome.gitconfig` at the top |
| `~/.gitconfig-{personal,work,sidebiz}` | full overwrite | renamed `~/.config/git/athome-{scope}.gitconfig`, includeIf paths updated |
| `~/.gitignore_global`, `allowed_signers`, git hooks | full overwrite | moved under athome-named paths (`~/.config/git/athome-ignore`, `athome-allowed_signers`); hooks chain to repo hooks |
| `~/.config/tmux/tmux.conf` | full overwrite (stub) | include line `source-file -q ~/.config/tmux/athome.conf` |
| `~/.config/ghostty/config` | full overwrite | include line `config-file = ?athome` at top; athome body in `~/.config/ghostty/athome` |
| `~/.config/canopy/user.conf` | full overwrite | athome body in `~/.config/canopy/athome.conf`; user.conf gets `source-file -q` line at top |
| `~/.config/grofe/config.toml`, `user.toml` | full overwrite | athome body in `~/.config/grofe/conf.d/50-athome.toml`; user files untouched |
| `~/.config/mise/config.toml` | full overwrite | `~/.config/mise/conf.d/athome.toml` |
| `~/.config/jj/config.toml` | full overwrite | `~/.config/jj/conf.d/athome.toml` |
| `~/.config/containers/containers.conf` | full overwrite | `~/.config/containers/containers.conf.d/athome.conf` |
| `~/.config/direnv/direnvrc` | full overwrite | `~/.config/direnv/lib/athome.sh`; `direnv.toml` by key merge |
| `~/.aws/config` | full overwrite | add-only key merge |
| starship, gh, bat, bottom, btm, lazygit, lazydocker, zed settings and keymap, opencode, superfile, worktrunk, opensessions, fastfetch, glow, md2pdf, matterhorn, smug | full overwrite | 3-way key merge (TOML, YAML, JSON/JSONC, INI) |
| `~/.config/nvim/**` | full overwrite of the tree | `NVIM_APPNAME=athome` tree at `~/.config/athome-nvim`; `~/.config/nvim` untouched; the shell sets `NVIM_APPNAME` only when `~/.config/nvim` does not exist |
| `.chezmoiremove` (`~/.config/yazi`, nvim lazy files) | delete | move to backup |
| `run_once_after_22`, `run_before_20` (`~/.claude/*`) | `rm -rf` | move to backup |
| `/etc/greetd/config.toml`, Zen `policies.json` | full overwrite | back up the existing file once before the first write |

## Acceptance criteria

1. On a home where every target in the inventory already exists with user content, `athome init` followed by `chezmoi apply` leaves every byte of user content in place (only the include line or athome-tracked keys are added).
2. On an empty home, every user file athome needs is created holding only its include line, and the tool loads athome's settings.
3. Each include line carries the marker comment `athome` and appears exactly once, at the top (ssh: above the first `Host`/`Match`).
4. In a last-wins tool, a setting the user writes below the include line overrides athome's (checked for git, tmux, zsh, ghostty).
5. For a key-merged file, a key the user changed survives an apply in which athome's desired value changed, and `athome status` lists it as `kept your value`.
6. For a key-merged file, a key still at athome's last-written value is updated when athome's desired value changes.
7. For a key-merged file, keys athome never wrote and their comments are kept byte-for-byte.
8. In `~/.aws/config`, an existing `[default] region` stays unchanged after apply, and missing athome profiles are added.
9. When a user deletes an include line, interactive `athome update` asks once; "n" is remembered and not asked again; `athome update --yes` re-adds it; non-interactive `chezmoi apply` does not re-add it and `athome status` reports `include removed`.
10. No athome code path runs `rm -rf` or `rm -f` on a path outside athome-named files; every such delete goes to the backup folder.
11. `athome teardown --dotfiles --execute --yes` leaves each user file byte-identical to its pre-athome content when athome added only an include line, and restores backed-up files.
12. A repo with its own `.git/hooks/pre-commit` still runs it when athome's global hooks are active.
13. On a machine upgraded from v0.6.0 whose files still match athome's last render, the first apply turns each into the include stub without losing content.
14. On a machine upgraded from v0.6.0 where the user edited such a file, the first apply keeps the edit and adds the include line.
15. When a target is a symlink, athome edits the link's target and keeps the link.
16. When a target is managed by a second chezmoi source of the user, athome does not edit it and reports it in `athome status`.

## Edge cases

- Empty user file: the include line becomes its only content.
- User file without a trailing newline: a newline is added before the include line, never glued to the last line.
- The same include present twice: duplicates are removed, one kept at the top.
- Include line present but moved by the user (not at top): left where it is, not duplicated.
- `~` versus `$HOME` versus absolute path spellings of the same include: treated as the same line.
- File mode: `~/.ssh/config` and `~/.aws/config` stay 0600; other files keep their mode.
- CRLF line endings: kept.
- Unicode in user content (comments, host names, paths): passes through unchanged.
- Key-merged file that fails to parse: athome leaves it untouched, reports `could not parse`, and exits non-zero only under `--strict`.
- JSONC with comments and trailing commas (Zed): comments kept.
- Very large user files (1 MB): handled without truncation.
- Two athome runs at once: the athome lock serialises them; the second waits or exits with the lock message.
- Backup collision within the same second: the timestamp folder gets a `-N` suffix.
- Re-add answer store missing or corrupt: treated as "never asked".

## Test list

- unit `include.Ensure`: empty input gives exactly the include line plus newline.
- unit `include.Ensure`: user content with no trailing newline gets one before the include.
- unit `include.Ensure`: two copies of the include give one, at the top.
- unit `include.Ensure`: include present lower in the file stays, no duplicate.
- unit `include.Ensure`: `~/.x`, `$HOME/.x` and `/Users/u/.x` count as the same include.
- unit `include.Ensure`: CRLF file keeps CRLF.
- unit `include.Ensure`: unicode comment line passes through byte-identical.
- unit `include.Remove`: removes only the marked line; the rest is byte-identical.
- unit `merge.TOML`: missing key added.
- unit `merge.TOML`: key at last-written value updated to the new desired value.
- unit `merge.TOML`: user-changed key kept and reported.
- unit `merge.TOML`: unknown keys and comments byte-identical.
- unit `merge.YAML`, `merge.JSONC`, `merge.INI`: the same four cases each.
- unit `merge.INI` add-only: existing `[default] region = us-east-1` stays when athome wants `eu-west-1`.
- unit `merge`: unparsable input returned unchanged with a `could not parse` report.
- unit `merge`: a 1 MB input round-trips unchanged when athome wants nothing new.
- unit `readd`: missing include with no stored answer and a TTY asks; "n" stores `declined`; the next run does not ask.
- unit `readd`: `--yes` re-adds even with a stored "no".
- unit `readd`: no TTY, no `--yes`: not re-added, status reports `include removed`.
- unit `readd`: corrupt answer store treated as empty.
- unit `backup.Move`: moves to `backup/<ts>/<rel path>`, keeps mode; collision gets `-1`.
- unit `teardown`: restores a backed-up file; removes a default file only when it holds only the include.
- unit `symlink`: editing a symlinked user file changes the target and keeps the link.
- unit `status`: lists `kept your value`, `include removed`, `could not parse`, `managed elsewhere`.
- e2e (test/e2e, arch and fedora containers): a pre-seeded home with user content in every inventory target; `athome init --config` then `chezmoi apply`; every user line still present (diff check per file).
- e2e: empty home; every user file is the include stub and `git config --get`, `tmux show -g` (private socket), `ghostty +show-config`-equivalent check or file check, and `zsh -ic` see athome's values.
- e2e: user override below the include wins for git (`git config --get core.editor`) and zsh (`echo $EDITOR`).
- e2e: `~/.aws/config` with `[default] region = us-east-1` keeps it after apply.
- e2e: delete the `.zshrc` include, run `athome update --yes`, include is back; run with no TTY and no `--yes`, not back, status reports it.
- e2e: repo with its own `.git/hooks/pre-commit` that writes a marker file; `git commit` runs it.
- e2e: upgrade path: apply v0.6.0, then the new version; unchanged files become stubs, an edited `~/.zshenv` keeps its edit plus the include.
- e2e: `athome teardown --dotfiles --execute --yes` after init on a pre-seeded home leaves user files byte-identical to the seed.
- e2e: grep check in CI: no `rm -rf`/`rm -f` in `home/.chezmoiscripts` or `internal/` outside athome-named paths and the backup helper.

## Out of scope

- Changing what athome's settings are (values, themes, keymaps).
- System package state, gsettings, nmcli, nordvpn settings and `chsh`: they are settings stores, not files, and stay as they are.
- athome-named scripts in `~/.local/bin`; a rename of generic names such as `docker` or `theme` is a separate issue.
- Windows.
