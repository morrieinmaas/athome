# Non-destructive config provisioning (A1)

Status: draft, 2026-12-02. Issue: to be linked. Follow-up: A2, `2026-12-02-key-merge-design.md`, starts after A1 merges.

## Goal

- chezmoi writes only athome-owned paths.
- Every edit of a user file goes through one Go package, `internal/files`: one marked include line, marked gitconfig blocks, or add-only keys in `~/.aws/config`.
- athome never overwrites or deletes user content; anything it must move goes to the run's backup folder.

## Decisions

### Files owned (A1 and the TUI revision build in parallel)

- `internal/steps/update.go`: A1 edits only the step list in `Update()` and the chezmoi `Cmd` env (`ATHOME_FILES_DRIVEN=1`); the TUI revision owns `UpdateOpts` and `update_exec.go`.
- `internal/steps/steps.go`: A1 owns `steps.Setup`, which creates the run's backup folder and exports `ATHOME_BACKUP_DIR`.
- `internal/cli/cli.go`: A1 adds exactly one dispatch line, `case "files": return runFiles(args[1:], stdout, stderr)`, and one usage line; everything else there belongs to the TUI revision.
- `internal/cli/files.go` (new, holds `runFiles`): A1.
- `test/e2e/scenario.sh`: A1 owns only its one phase-1 line that calls `verify-user-files.sh`.
- The second branch to merge resolves the trivial conflict with `git merge origin/main`.


### Ownership and the sync command

- A user file is any config file not on the athome-owned list below; no chezmoi source entry targets one.
- `internal/files` owns every user-file edit and runs as `athome files sync`.
- `athome init` and `athome update` run it as the step `files-sync`, right after `chezmoi apply`, and export `ATHOME_FILES_DRIVEN=1` to that apply.
- The new chezmoi script `run_after_07-files-sync.sh`:
  - exits 0 at once when `ATHOME_FILES_DRIVEN=1`;
  - otherwise looks for `athome` on `PATH`, then at `$HOME/.local/bin/athome`, and runs `athome files sync --non-interactive`;
  - with no binary, prints `athome not on PATH: run "athome files sync" to update your config files`;
  - when sync exits non-zero (75 included), prints `athome files sync exited <n>: run it again`;
  - always exits 0, so it never fails the apply.
- Flags: `--non-interactive`, `--yes`, `--readd-includes`. With no TTY on stdin, sync runs as `--non-interactive`.
- Exit codes: 0 done, 75 lock timeout, 1 any other error.
- `files-migrate` and `files-sync` each have a Check that skips the step when nothing would change, so a second `athome init` still reports `applied 0`.
- A symlinked user file is resolved with `filepath.EvalSymlinks`; the target is edited and the link stays.
- Writes are atomic (temp file in the same directory, then rename) and keep the file's mode; a created file gets 0600 under `~/.ssh` and `~/.aws`, else 0644.
- Exemptions from "only `internal/files` edits user files":
  - the user-invoked theme scripts `apply-ghdash`, `apply-slk` and `apply-niri`, which recolour create-once files;
  - tool-driven writes in `run_before_20`: `git config --global` and `gh auth setup-git`.

### Tools without an include mechanism

- starship, gh, bat, bottom, btm, lazygit, lazydocker, zed, opencode, opensessions, fastfetch, matterhorn, smug, superfile, worktrunk and `direnv.toml` stay plain chezmoi-managed files in A1.
- They are athome-owned until A2: a user edit is moved to backup and reported by the safety net before apply.
- `~/.aws/config` is the one key merge in A1 (add-only, below).

### Athome-owned paths

- athome-named: `athome.*`, `athome/`, `NN-athome*`, `conf.d/athome.*`, `~/.config/athome/**`.
- zsh fragments: `~/.zsh/*.zsh`, `athome-env.zsh` included.
- tmux: `~/.config/tmux/athome.conf` and the scripts `~/.config/tmux/*.sh`.
- ghostty: `~/.config/ghostty/athome`, `~/.config/ghostty/theme`, `~/.config/ghostty/themes/**`.
- themes: `~/.config/themes/**`, `~/.config/glow/styles/**`, `~/.claude/themes/**`.
- git: `~/.gitconfig-{personal,work,sidebiz}`, `~/.gitignore_global`, `~/.config/git/allowed_signers`, `~/.config/git/athome.gitconfig`, `~/.config/git/hooks/**`.
- ssh: `~/.ssh/athome/**`.
- units and agents: the athome units in `~/.config/systemd/user/`, `~/.config/autostart/nm-applet.desktop`, `~/Library/LaunchAgents/com.local.caps-to-control.plist`.
- greetd: `~/.config/greetd/config.toml` (the home copy).
- agents: `~/.config/agents/skills/laya-integration/SKILL.md`.
- wallpaper: `~/Pictures/Wallpapers/black.png`.
- scripts: the athome scripts in `~/.local/bin/`, `~/.config/swiftbar/vpn.10s.sh`.
- symlinks: `~/.claude/skills`, `~/.config/opencode/skills`.
- single-user tool configs: `~/.config/md2pdf/github.typ`.
- nvim: `~/.config/nvim/**`, only while it is absent or carries `~/.config/nvim/.athome`.
- drop-ins: mise `conf.d/athome.toml`, jj `conf.d/athome.toml`, `containers.conf.d/athome.conf`, `registries.conf.d/athome.conf`, direnv `lib/athome.sh`, grofe `conf.d/00-athome-env.toml` and `conf.d/99-athome.toml`, `noctalia/athome.toml`, `environment.d/athome.conf`.
- the tools without an include mechanism, until A2.
- create-once files (`create_`: gh-dash, slk, niri, qt5ct, qt6ct): written only when missing, then the user's.

### State, reports and lock

- State lives in `~/.local/state/athome/files/state.json`:
  ```json
  {"version": 1,
   "targets": {
     ".zshrc": {"include": "added", "created": false},
     ".gitconfig": {"created": false, "userAdded": true,
                    "includeIf": {"personal": "added", "work": "added", "sidebiz": "legacy"}},
     ".aws/config": {"created": false, "added": ["profile work/region", "profile work/output"]}},
   "reports": ["include removed: .zshrc"]}
  ```
- Target names are paths relative to `$HOME`.
- `include` and each `includeIf` entry is `never`, `added`, `declined` or `legacy` (an unmarked athome line found in place); a missing entry counts as `never`.
- `created` is true when athome created the file; `userAdded` is true when athome added the empty `[user]`.
- `added` lists the `section/key` lines athome added to `~/.aws/config`.
- `reports` is the list `athome status` prints. Each entry carries its source (`migrate` or `sync`, kept in `sources`), and a step replaces only its own source's entries on every run, so sync never erases the warnings migrate wrote in the same run.
- `athome status` derives `backed up your edit: <path>` by listing the newest backup folder.
- A missing state file is treated as empty, with no warning.
- A corrupt state file is treated as empty and moved to backup, and the run reports `files state was unreadable and was reset`.
- The lock file `~/.local/state/athome/files/lock` (flock) serialises runs; a held lock is waited on for up to 10s, then the run exits 75 with `another athome files run holds the lock`.

### Include lines

| Target | Include line |
| --- | --- |
| `~/.zshrc` | `[[ -f "$HOME/.zsh/athome.zsh" ]] && source "$HOME/.zsh/athome.zsh"` |
| `~/.zshenv` | `[[ -f "$HOME/.zsh/athome-env.zsh" ]] && source "$HOME/.zsh/athome-env.zsh"` |
| `~/.ssh/config` | `Include athome/*.conf` |
| `~/.config/git/config` | `[include]` / `\tpath = athome.gitconfig` |
| `~/.config/tmux/tmux.conf` | `source-file -q ~/.config/tmux/athome.conf` |
| `~/.config/ghostty/config` | `config-file = ?athome` |
| `~/.config/canopy/user.conf` | `source-file -q ~/.config/canopy/athome.conf` |

- The include goes at the top of the user file, under a marker line `# athome`; ssh puts the pair above the first `Host` or `Match` line (`Host=x` counts).
- Exception: when a legacy old body is dropped, the pair takes the old body's place.
- A missing user file is created holding only the pair, and gets `created: true`.
- An unquoted `~`, `$HOME` and the absolute path count as the same include; a quoted `"~/..."` does not, since the shell does not expand it.
- Legacy unmarked lines count as athome's (`legacy`), stay where they are, and are never duplicated; an unguarded zsh hook gets the `[[ -f ]]` guard, so teardown can remove the line and the fragment safely:
  - the zsh hook above, or `source ~/.zsh/athome.zsh`, anywhere in the file;
  - `Include athome/*.conf` in any case, above every `Host`/`Match`;
  - unmarked `[includeIf "gitdir:~/<scope>/"]` blocks with `path = ~/.gitconfig-<scope>` after the `[user]` section.
- Dedupe:
  - of several unmarked legacy zsh hooks, the first stays and later ones go;
  - an ssh `Include athome/*.conf` below a `Host`/`Match` line goes, and the include is ensured above the first `Host`/`Match`;
  - an include the user moved lower (E4) stays only in zsh, git and tmux.
- A commented-out hook and a line that only names `athome.zsh` (e.g. `alias ea='nvim ~/.zsh/athome.zsh'`) do not count.

### Legacy drop

- Sync removes what older athome versions wrote into a user file:
  - the old whole-file `~/.zshrc` and `~/.ssh/config` bodies;
  - the `# athome: pre-bootstrap stopgap` line in `~/.zshrc`;
  - the `run_before_00` and bootstrap seed blocks in `~/.ssh/config`: the comment line `# === chezmoi run_before_00 seed ...` or `# === seeded by scripts/lib/ssh.sh ...` and the `Host github.com` block under it.
- The old-body range starts at the old header (the `# ~/.zshrc` or `# ~/.ssh/config` line that says `managed by chezmoi`, with a shebang just above it) and ends at the old `.zshrc.local` line or the end of the file.
- Inside the range, lines are matched in order against each old body (longest common subsequence, as `legacy/lcs.awk` does today, ported to Go); matched lines go, every other line stays.
- A user `Host` block inside the range keeps its `Host` line and all its options; a user option under an old athome `Host` keeps that `Host` line.
- chezmoi renders the old bodies from `.chezmoitemplates/legacy/` to `~/.config/athome/files/legacy/{zshrc,ssh}/v<N>`; `internal/files` reads them there.

### Re-add per include state

- `never`: added on any run without a prompt; becomes `added`.
- `legacy` but missing: treated as `added`.
- `added` but missing, interactive: asks `<path>: athome's include line is gone. Add it back? [Y/n]`, default yes; "n" sets `declined`.
- `added` but missing, non-interactive: not added; the run reports `include removed: <path>`.
- `declined`: never added, except by `athome files sync --readd-includes`.
- `--yes` answers prompts with their default and never overrides `declined`.

### Precedence per tool

- zsh, git, tmux and canopy are last-wins: a user line below the include wins.
- ghostty loads `config-file` includes after the whole file:
  - the user's `config` gets `config-file = ?athome` at the top;
  - athome's `athome` file ends with `config-file = ?theme` and then `config-file = ?local`;
  - user overrides go in `~/.config/ghostty/local`;
  - when the user's `config` sets a key that `athome` also sets, the run reports `ghostty: <key> in config is overridden by athome; move it to ~/.config/ghostty/local`.
- ssh is first-wins: overrides go in `~/.ssh/config.local`, which `base.conf` reads before its `Host *` defaults (unchanged).

### gitconfig blocks

- Sync appends to `~/.gitconfig`, after a newline if the file does not end in one, exactly:
  ```
  \n[user]\n                                   (only when the file has no [user])
  \n# athome\n[includeIf "gitdir:~/personal/"]\n\tpath = ~/.gitconfig-personal\n
  \n# athome\n[includeIf "gitdir:~/work/"]\n\tpath = ~/.gitconfig-work\n
  \n# athome\n[includeIf "gitdir:~/sidebiz/"]\n\tpath = ~/.gitconfig-sidebiz\n
  ```
- A block is appended only when its state is `never` and no block for that scope sits after the `[user]` section.
- A missing `~/.gitconfig` gets only these bytes, without the leading newline, and `created: true`.
- Appending at the end keeps the per-directory identity above a global `user.email`.

### aws (add-only)

- athome's wanted profiles come from the fragment `~/.config/athome/files/aws/config`.
- A missing section is appended at the end of the file, after one blank line.
- A missing key is inserted after the last key line of its section.
- An existing value is never touched, `[default]` included.
- Each added key is recorded in `added`.

### Migration (pre-apply)

- The step `files-migrate` runs in `athome init` and `athome update` directly before chezmoi's apply step, never inside a chezmoi script.
- It reads last-render hashes from `chezmoi state dump` (bucket `entryState`, field `contentsSHA256`), taken before apply.
- Include target (`~/.zshenv`, `~/.config/git/config`, tmux.conf, ghostty config, canopy user.conf):
  - hash equals the last render: the old body moves to backup and the file becomes the include stub;
  - otherwise: the file is kept, and sync adds the include.
- Drop-in tool (mise, jj, direnv, podman, grofe): the old athome-written file (`mise/config.toml`, `jj/config.toml`, `direnv/direnvrc`, `containers/containers.conf`, `grofe/config.toml`, `grofe/user.toml`) moves to backup when its hash matches.
- When it does not match, it stays, and the run reports `<path> overrides athome's drop-in`; mise's `config.toml` outranks `conf.d`.
- nvim: when every file of the tree matches its last render, the step writes `~/.config/nvim/.athome`.
- A second run changes nothing.

### Safety net (pre-apply)

- In the same step, one call to `chezmoi status --exclude=scripts` lists the targets that differ.
- `MM` (edited since athome's last write): the target moves to backup before apply.
- ` M` with no `entryState` record (never written by chezmoi, and different): the target moves to backup before apply.
- ` M` with a record is athome's own update and is left to apply.
- `create_` targets are skipped.

### Backups

- One folder per run: `~/.local/state/athome/backup/<UTC timestamp>/`, holding `<path relative to $HOME>`.
- athome creates it at the start of a run and exports it as `ATHOME_BACKUP_DIR` to the shell helper and to chezmoi scripts.
- A run that finds the folder name already taken adds `-N` (`-1`, `-2`, ...).
- Go uses `files.Backup`; shell scripts use `athome_backup` from `.chezmoitemplates/backup.sh`, which creates its own folder the same way when `ATHOME_BACKUP_DIR` is unset.
- The shell helper exists because `run_before_20` can run before the binary is installed; both are tested against the same layout.

### Deletes

- A delete of a config target under `$HOME` is a move to the run's backup folder.
- `.chezmoiremove` is replaced by `run_before_04-retire-targets.sh`, which moves `~/.config/yazi`, and when the nvim tree carries `.athome`, `~/.config/nvim/lua/config/lazy.lua` and `~/.config/nvim/lazy-lock.json`, to backup.
- `run_once_after_22` and `run_before_20` move the `~/.claude/*` targets to backup instead of `rm -rf`.
- `run_once_after_22` runs once more on existing machines because its content changes; that is harmless, since every target is already a symlink and nothing moves.
- `/etc/greetd/config.toml` and Zen `policies.json` stay athome-written; the existing file is backed up once before the first write.
- Allowed plain deletes:
  - `mktemp` paths;
  - the tool layers `athome teardown --all` removes (binary, mise data, zinit, tmux plugins, generated chezmoi config);
  - files `athome secrets` rekey writes itself;
  - the revoked laptop keys `<key>.old` and `<key>.old.pub` (`internal/keys/laptop.go:238`);
  - stale skill symlinks in `run_before_20:107`;
  - the legacy-marker deletes in `run_once_15-setup-wifi-backend` and `run_onchange_after_24-enable-canopy-tmux-service`;
  - athome's own state markers and pending files (`internal/steps/finish.go:152,180`, `internal/steps/sshkey.go:399,411`, `internal/steps/github.go:299`, `internal/machines/pending.go:81`);
  - athome's own temporary worktree (`internal/steps/prepare.go:150,163`);
  - a `.git` athome just created, on rollback (`run_before_20-agent-skills.sh.tmpl:48,56`);
  - tool install prefixes (`run_onchange_17-install-grofe.sh.tmpl:108`, `bin/tmux`);
  - paths outside `$HOME` (`run_onchange_after_30-remote-box.sh.tmpl:49`).

### Teardown

- `athome teardown --dotfiles` moves athome-owned paths and created stubs to the run's backup folder; it never deletes them.
- In user files it removes every `# athome` pair and block, the `[user]` athome added while it is still empty, and the aws keys in `added` still at athome's value (a section left empty goes too).
- A user file athome only added to is then byte-identical to its pre-athome content.

### Per-tool rules

- nvim: no `NVIM_APPNAME`.
  - the source ships `home/dot_config/nvim/empty_dot_athome`;
  - `.chezmoiignore` skips `.config/nvim/**` when `~/.config/nvim` exists without `.athome`;
  - a foreign tree is left alone, and the run reports `nvim: your own config, athome's not installed`.
- git: `~/.config/git/config` becomes a user file; the body moves to `athome.gitconfig`.
- git hooks: each global hook in `~/.config/git/hooks` runs the repo's own hook after its checks, resolved as `"$(git rev-parse --git-common-dir)/hooks/<name>"` (not `--git-path`, which follows athome's global hooks path), so worktrees work; it is skipped when it is the same file as `$0`.
- grofe: `conf.d/00-athome-env.toml` holds the `[environment]` table, so it loads before every canopy fragment (`20-canopy-*`) that reads those paths; `99-athome.toml` holds `compat-identity` and the rest.
- grofe: `config.toml` and `user.toml` follow the drop-in migration rule.
- mise: `run_after_06-setup-mise.sh` checks `~/.config/mise/conf.d/athome.toml` and runs `mise trust` on it.
- fish, kitty and sudoers.d are not managed.

### Docs

- `docs/customizing.md` is rewritten where it describes ownership: lines 49, 65, the table at 139-154, 156-186 and 188-198.
- The ownership table lists the user-file rows of the inventory; the rows for `registries.conf` and `~/.zprofile` (not managed) remain.

## Inventory

| Target | Today | After |
| --- | --- | --- |
| `~/.zshrc` | modify_ hook | user file; include (sync); legacy drop |
| `~/.zshenv` | full overwrite | user file; include; body in `~/.zsh/athome-env.zsh` |
| `~/.ssh/config` | modify_ Include | user file; include above the first `Host`/`Match`; legacy drop |
| `~/.gitconfig` | modify_ appends includeIf | user file; marked blocks appended |
| `~/.config/git/config` | full overwrite | user file; include; body in `athome.gitconfig` |
| `~/.config/tmux/tmux.conf` | full overwrite (stub) | user file; include |
| `~/.config/ghostty/config` | full overwrite | user file; include; `athome` ends with `?theme`, `?local` |
| `~/.config/canopy/user.conf` | full overwrite | user file; include |
| `~/.aws/config` | full overwrite | user file; add-only keys |
| `~/.config/grofe/config.toml`, `user.toml` | full overwrite | user files; `conf.d/00-athome-env.toml` + `conf.d/99-athome.toml`; old files migrated |
| `~/.config/mise/config.toml` | full overwrite | user file; `conf.d/athome.toml`; old file migrated |
| `~/.config/jj/config.toml` | full overwrite | user file; `conf.d/athome.toml`; old file migrated |
| `~/.config/containers/containers.conf` | full overwrite | user file; `containers.conf.d/athome.conf`; old file migrated |
| `~/.config/direnv/direnvrc` | full overwrite | user file; `lib/athome.sh`; old file migrated |
| `~/.gitconfig-{scope}`, `~/.gitignore_global`, `allowed_signers`, git hooks | full overwrite | owned, same names; hooks chain |
| tools without an include (see above) | full overwrite | owned until A2; safety net |
| `~/.config/md2pdf/github.typ`, glow styles, ghostty `theme` | full overwrite | owned |
| `~/.config/nvim/**` | full overwrite of the tree | owned only when absent or marked `.athome` |
| `.chezmoiremove` targets | delete | moved to backup |
| `~/.claude/*` in `run_once_after_22`, `run_before_20` | `rm -rf` | moved to backup |
| `/etc/greetd/config.toml`, Zen `policies.json` | full overwrite | backed up once before the first write |

## Acceptance criteria

1. On a home where every user-file row holds user content, `athome init` keeps every user line; only `# athome` pairs, marked blocks and aws keys are added. For owned rows, the seed bytes are under `backup/<ts>/`.
2. On an empty home, each include target holds only the pair, and git, tmux, zsh, ghostty and the drop-ins mise, jj, podman, direnv and grofe load athome's settings.
3. Each include sits under one `# athome` marker, exactly once, at the top (or in place of a dropped old body); in ssh above the first `Host`/`Match`.
4. A setting the user writes below the include beats athome's in git, tmux and zsh; in ghostty, a setting in `local` beats athome's.
5. Re-add follows the include state: `never` adds silently, `added` asks interactively and only reports non-interactively, `declined` adds only with `--readd-includes`, and `--yes` never overrides `declined`.
6. Legacy unmarked lines and blocks are recognised and not duplicated, and old bodies, the stopgap line and the seed blocks are dropped while every user line stays.
7. `~/.gitconfig` gains exactly the documented bytes, and teardown removes exactly them.
8. In `~/.aws/config`, existing values stay; a missing section is appended at the end; a missing key goes after the last key of its section.
9. Every delete of a config target under `$HOME` goes to the run's backup folder, except the listed allowed deletes; one run uses one folder.
10. After `athome teardown --dotfiles --execute --yes`, a user file athome only added to is byte-identical to its pre-athome content, and owned paths and created stubs are under `backup/<ts>/`.
11. A repo's own `pre-commit` hook, resolved through `--git-common-dir`, runs in a plain clone and in a worktree while athome's global hooks are active, and athome's hook never runs itself twice.
12. On a v0.6.0 home whose files match the last render, migration turns include targets into stubs, moves old drop-in files to backup, and marks the nvim tree.
13. On a v0.6.0 home with user edits, an edited include target keeps its edit and gains the include, and an edited mise `config.toml` stays with a report.
14. A user edit to an owned path, a no-include tool's config among them, is moved to backup before apply, and `athome status` lists `backed up your edit`.
15. `athome status` prints the last run's reports: `include removed`, the drop-in warning, the nvim line, the ghostty override warning, the state reset, and `backed up your edit`.
16. A symlinked user file has its target edited, and the link stays a link.
17. A corrupt state file is reset with a report; a held lock makes sync exit 75 after 10s.
18. `chezmoi apply` alone runs `athome files sync --non-interactive` (from `PATH` or `~/.local/bin`), skips it under `ATHOME_FILES_DRIVEN=1`, prints a notice without a binary or on failure, and exits 0 in every case.
19. A foreign `~/.config/nvim` is left alone and reported; an absent one gets athome's tree with `.athome`.
20. On an empty home, `mise install` installs the tools in `conf.d/athome.toml`.
21. After apply on a home with `~/.config/yazi`, it is under `backup/<ts>/.config/yazi`.
22. The ownership table in `docs/customizing.md` names exactly the inventory's user-file rows plus `registries.conf` and `~/.zprofile`.
23. A second `athome init` reports `applied 0`.

## Edge cases

1. Empty user file: the pair becomes its only content.
2. User file without a trailing newline: a newline is added before athome's lines.
3. The same marked include twice: one is kept, at the top.
4. The include moved lower by the user in zsh, git or tmux: left where it is, not duplicated.
5. Unquoted `~`, `$HOME` and absolute spellings: the same include; `"~/..."`: not.
6. File mode 0600 on `~/.ssh/config` and `~/.aws/config` stays 0600.
7. CRLF line endings: kept.
8. Unicode in user content: passes through unchanged.
9. A 1 MB user file: no truncation.
10. Two sync runs at once: the second waits on the lock.
11. A new run whose timestamp folder exists: it gets `-1`.
12. Missing state file: treated as empty, no report.
13. A `create_` target the user changed: skipped by the safety net.
14. A migration run twice: the second changes nothing.
15. No TTY on stdin: sync runs non-interactive.

## Test list

Layers: `files`, `status`, `teardown`, `steps` and `cli` are Go unit tests in `internal/<name>`; bats is `test/*.bats`; e2e is `test/e2e` on the arch and fedora images. `<hook>` is the `.zshrc` include line; `<pair>` is `# athome\n` plus the target's include line and `\n`.

### Include lines

- `files` `TestIncludeEmpty` (AC2, E1): `""` and a missing `.zshrc` each give `<pair>`; `.ssh/config` likewise gives `# athome\nInclude athome/*.conf\n`.
- `files` `TestIncludeTop` (AC3): `export A=1\n\n  # indented comment\neval "$(tool init zsh)"\n` gives `<pair>` then the input.
- `files` `TestIncludeSSHAboveHost` (AC3): `# mine\nHost a\n    User me\nMatch all\n` gives `# mine\n# athome\nInclude athome/*.conf\nHost a\n    User me\nMatch all\n`.
- `files` `TestIncludeSSHHostEquals` (AC3): `Host=x\n    User y\n` gives the pair, then the input.
- `files` `TestIncludeNoTrailingNewline` (E2): `export A=1` gives `<pair>export A=1\n`.
- `files` `TestIncludeDuplicate` (E3): `<pair>x\n<pair>` gives `<pair>x\n`.
- `files` `TestIncludeMoved` (E4): `x\n<pair>` is unchanged for `.zshrc`, `.config/git/config` and `tmux.conf`.
- `files` `TestSSHIncludeBelowHost` (AC3): `Host a\n    User me\nInclude athome/*.conf\n` gives `# athome\nInclude athome/*.conf\nHost a\n    User me\n`.
- `files` `TestIncludeSpellings` (E5): `source ~/.zsh/athome.zsh\n`, `source $HOME/.zsh/athome.zsh\n` and `source /home/u/.zsh/athome.zsh\n` are unchanged; `source "~/.zsh/athome.zsh"\n` gets `<pair>` on top.
- `files` `TestIncludeZshenv` (AC2): `""` for `.zshenv` gives `# athome\n[[ -f "$HOME/.zsh/athome-env.zsh" ]] && source "$HOME/.zsh/athome-env.zsh"\n`.
- `files` `TestIncludeCRLF` (E7): `a\r\nb\r\n` gives `# athome\r\n<hook>\r\na\r\nb\r\n`.
- `files` `TestIncludeUnicode` (E8): `# büro-π ✓\n` gives `<pair>` then the same bytes.
- `files` `TestIncludeLarge` (E9): 1 MB of `# x\n` gives `<pair>` plus the input.
- `files` `TestIncludeMode` (E6): `.ssh/config` at 0600 and `.aws/config` at 0600 stay 0600; a 0640 `.zshrc` stays 0640.

### Legacy (ported from `test/user-files.bats`, same inputs)

- `files` `TestLegacyHookAnywhere` (AC6): `export A=1\nsource ~/.zsh/athome.zsh\neval "$(x)"\nsource ~/.zsh/athome.zsh\n` gives `export A=1\nsource ~/.zsh/athome.zsh\neval "$(x)"\n`.
- `files` `TestLegacyCommentedHook` (AC6): `# source ~/.zsh/athome.zsh\n` gives `<pair># source ~/.zsh/athome.zsh\n`.
- `files` `TestLegacyNamesOnly` (AC6): `alias ea='nvim ~/.zsh/athome.zsh'\n` gives `<pair>` then the input; with `source ~/.zsh/athome.zsh\n` after it, the input is unchanged.
- `files` `TestLegacyZshBody` (AC6): the old body plus `\n# Scaleway CLI autocomplete initialization.\neval "$(scw autocomplete script shell=zsh)"\n` gives `<pair>\n# Scaleway CLI autocomplete initialization.\neval "$(scw autocomplete script shell=zsh)"\n`.
- `files` `TestLegacyZshAbove` (AC6): `export EARLY=1\n`, the old body, `alias late=1\n` gives `export EARLY=1\n<pair>alias late=1\n`.
- `files` `TestLegacyZshInside` (AC6): the old body with `export MINE=1` at line 50 gives `<pair>export MINE=1\n`; with `for d in a b; do\n  echo $d\ndone\n` there, it gives `<pair>` plus that block, and `zsh -n` passes.
- `files` `TestLegacyZshOlder` (AC6): the old body without ` ssh-nudge.zsh canopy-theme.zsh`, then a scw line, gives `<pair>` plus the scw line; the first 60 lines plus `alias mine=1\n` give `<pair>alias mine=1\n`.
- `files` `TestLegacyStopgap` (AC6): `eval "$(/usr/bin/mise activate zsh)"   # athome: pre-bootstrap stopgap\neval "$(mise activate zsh)"\n` gives `<pair>eval "$(mise activate zsh)"\n`.
- `files` `TestLegacySSHBody` (AC6): the old ssh body plus `\nHost *\n    Include config.d/*\n` gives `# athome\nInclude athome/*.conf\n\nHost *\n    Include config.d/*\n`.
- `files` `TestLegacySSHSeeds` (AC6): `Host mine\n    HostName mine.example\n`, then the `scripts/lib/ssh.sh` seed block, then the `run_before_00` seed block (as at `user-files.bats:144-145`), gives the ssh pair plus `Host mine\n    HostName mine.example\n`.
- `files` `TestLegacySSHUserHost` (AC6): the old body with `Host mine\n    HostName 192.0.2.1` after `Include config.local` gives the pair plus that block; with `Host gitlab.com` and its three options matching athome's, all four lines stay.
- `files` `TestLegacySSHOption` (AC6): the old body plus `    Port 443\n` gives the pair plus `Host github.com\n    Port 443\n`.
- `files` `TestLegacySSHPlaced` (AC6): `Include config.d/*\ninclude athome/*.conf\nHost a\n    User me\nInclude athome/*.conf\n` gives the input without its last line.
- `files` `TestLegacyAllBodies` (AC6): every `legacy/ssh-config/v*` rendered with `chezmoi execute-template` for personal, work and remote, and every `legacy/zshrc/v*`, gives the pair alone.
- `files` `TestLegacyIdempotent` (AC6): for inputs `""`, the old body, `x=1` + old body + `y=2`, and a scw line, a second sync is byte-identical to the first and has one hook.

### Re-add

- `files` `TestReaddLegacy` (AC5): state `legacy`, include missing, interactive input `\n` adds the pair; non-interactive reports `include removed: .zshrc`.
- `files` `TestReaddNever` (AC5): state `never`, include missing, non-interactive adds it; state becomes `added`.
- `files` `TestReaddAskedYes` (AC5): state `added`, include missing, interactive input `\n` adds it.
- `files` `TestReaddAskedNo` (AC5): input `n\n` leaves the file unchanged and sets `declined`; a second run prints no prompt.
- `files` `TestReaddNonInteractive` (AC5, E15): state `added`, include missing, no TTY; the file is unchanged and `reports` holds `include removed: .zshrc`.
- `files` `TestReaddYesKeepsDeclined` (AC5): state `declined`, `--yes` leaves the file unchanged.
- `files` `TestReaddFlag` (AC5): state `declined`, `--readd-includes` adds it; state becomes `added`.

### gitconfig and aws

- `files` `TestGitAppend` (AC7): `[credential "https://github.com"]\n\thelper = !gh auth git-credential\n` gives the input plus `\n[user]\n` and the three documented blocks; state `userAdded: true`, each block `added`.
- `files` `TestGitMissing` (AC7): no file gives the documented bytes without the leading newline; `created: true`.
- `files` `TestGitLegacyBlocks` (AC6): `[user]\n\temail = p@example.org\n` plus three unmarked blocks is unchanged; each block `legacy`.
- `files` `TestGitIdempotent` (AC7): a second sync is byte-identical.
- `files` `TestGitIdentity` (AC7): with `[user]\n\temail = pre@example.org\n` and a `.gitconfig-work` of `w@example.org`, after sync `git -C ~/work/r config user.email` prints `w@example.org`.
- `files` `TestAWSKeyExists` (AC8): `[default]\nregion = us-east-1\n` with desired `region = eu-west-1`, `output = json` gives `[default]\nregion = us-east-1\noutput = json\n` plus the missing profiles.
- `files` `TestAWSSectionMissing` (AC8): `[default]\nregion = eu-west-1\noutput = json\n` gives the input plus `\n[profile work]\nregion = eu-west-1\noutput = json\n` and the same for personal and sidebiz.
- `files` `TestAWSKeyInSection` (AC8): `[profile work]\nregion = us-east-1\n# note\n\n[x]\n` gives `[profile work]\nregion = us-east-1\noutput = json\n# note\n\n[x]\n` plus the missing sections.

### State, lock, backup, symlink

- `files` `TestStateMissing` (E12): no state file gives an empty state and no report.
- `files` `TestStateCorrupt` (AC17): `{` gives an empty state, the file is under backup, `reports` holds `files state was unreadable and was reset`.
- `files` `TestReportsReplaced` (AC15): a run with one report and then a run with none leave `reports` empty.
- `files` `TestLockWait` (E10): a lock released after 1s lets the second run finish with exit 0.
- `cli` `TestFilesSyncLockTimeout` (AC17): a lock held for 11s makes `athome files sync` exit 75 with `another athome files run holds the lock`.
- `cli` `TestFilesSyncNoTTY` (E15): stdin a pipe, state `added`, include missing; no prompt is printed and exit is 0.
- `files` `TestBackupOneFolder` (AC9): two `Backup` calls in one run with clock `2026-12-02T12:00:00Z` put both files under `backup/20261202T120000Z/`.
- `files` `TestBackupCollision` (E11): a new run that finds `20261202T120000Z` uses `20261202T120000Z-1`.
- `files` `TestSymlinkTarget` (AC16): `~/.zshrc` linking to `dotfiles/zshrc` gets the pair in `dotfiles/zshrc`; `~/.zshrc` is still a link.

### Migration and safety net

- `steps` `TestMigrateIncludeStub` (AC12): `~/.zshenv` equal to its entryState hash moves to backup and becomes `<pair>`.
- `steps` `TestMigrateIncludeEdited` (AC13): an edited `~/.zshenv` stays; after sync it is the pair plus the edited bytes.
- `steps` `TestMigrateDropIn` (AC12): `~/.config/mise/config.toml` equal to its hash moves to backup.
- `steps` `TestMigrateDropInEdited` (AC13): an edited mise `config.toml` stays; `reports` holds `.config/mise/config.toml overrides athome's drop-in`.
- `steps` `TestMigrateNvimMarker` (AC12): an nvim tree whose files all match gets `.athome`; one edited file means no marker.
- `steps` `TestMigrateTwice` (E14): a second run moves nothing and writes nothing.
- `steps` `TestSafetyNetEdited` (AC14): `chezmoi status` line `MM .config/starship.toml` moves it to backup before apply.
- `steps` `TestSafetyNetNeverWritten` (AC14): ` M .config/tmux/battery.sh` with no entryState moves it to backup; with an entryState it stays.
- `steps` `TestSafetyNetCreateOnce` (E13): an edited `~/.config/slk/config.toml` stays.
- `steps` `TestMigrateBeforeApply` (AC12): in `steps.All` (init), `files-migrate` sits directly before `chezmoi-apply` and `files-sync` directly after it; in the update list, the same around `apply`.
- `steps` `TestFilesStepsSkip` (AC23): with nothing to change, the Checks of `files-migrate` and `files-sync` report done, and `Execute` counts them as skipped.

### Teardown, status, docs

- `teardown` `TestTeardownMarkedOnly` (AC10): a `.zshrc` of `x\n` after sync and teardown is `x\n`.
- `teardown` `TestTeardownCreatedStub` (AC10): a created `.zshrc` holding only `<pair>` is moved to `backup/<ts>/.zshrc`.
- `teardown` `TestTeardownGitconfig` (AC7, AC10): the `TestGitAppend` input after sync and teardown is byte-identical; with `\temail = a@b` added under `[user]`, `[user]` and that line stay.
- `teardown` `TestTeardownAWS` (AC10): the `TestAWSSectionMissing` input after sync and teardown is byte-identical.
- `teardown` `TestTeardownOwned` (AC10): `~/.zsh/athome.zsh` is under `backup/<ts>/.zsh/athome.zsh` afterwards.
- `status` `TestStatusFiles` (AC15): with `reports` holding `include removed: .zshrc`, the drop-in warning, the nvim line, `ghostty: font-size in config is overridden by athome; move it to ~/.config/ghostty/local` and the state reset, and a newest backup folder holding `.config/starship.toml`, status prints those five lines and `backed up your edit: .config/starship.toml`.
- `files` `TestGhosttyOverride` (AC15): a user `config` with `font-size = 14` and athome's file setting `font-size` reports the ghostty line; `theme = x` (not set by athome) reports nothing.
- `teardown` `TestNoPlainDeleteOfConfig` (AC9): `teardown --dotfiles --execute --yes` on a temp HOME; every path that no longer exists is under `backup/<ts>/`.

### bats

- `test/files-sync.bats` (AC18): with an `athome` stub on `PATH` that records its args, the rendered `run_after_07-files-sync.sh` calls `files sync --non-interactive`; with the stub only at `$HOME/.local/bin/athome`, the same; with `ATHOME_FILES_DRIVEN=1`, it is not called.
- `test/files-sync.bats` (AC18): with no binary, it prints the notice line and exits 0; with a stub exiting 75, it prints `athome files sync exited 75: run it again` and exits 0.
- `test/files-sync.bats` (AC21): the rendered `run_before_04-retire-targets.sh` on a temp HOME with `~/.config/yazi/x` and `ATHOME_BACKUP_DIR=$T/b` leaves `$T/b/.config/yazi/x`.
- `test/files-sync.bats` (AC19): `.chezmoiignore` rendered with `~/.config/nvim/init.lua` and no `.athome` lists `.config/nvim/**`; with `.athome` it does not; `home/dot_config/nvim/empty_dot_athome` exists.
- `test/files-sync.bats` (AC9): `athome_backup ~/.config/x` twice in one script with `ATHOME_BACKUP_DIR` unset uses one folder, in the `TestBackupOneFolder` layout.
- `test/no-plain-deletes.bats` (AC9): every `rm -rf`, `rm -f`, `os.Remove` and `os.RemoveAll` in `home/.chezmoiscripts` and non-test `internal/` that can hit a config target under `$HOME` matches an entry in `test/fixtures/allowed-deletes.txt` (the allowed categories above, by `file:line` pattern); a temp copy with `rm -rf "$HOME/.config/foo"` appended to a script fails, naming that line.
- `test/repo.bats` (AC22): the `docs/customizing.md` ownership table has exactly the inventory's user-file rows plus `registries.conf` and `~/.zprofile`.
- `test/user-files.bats` (AC2, AC4): ghostty `config` is `# athome\nconfig-file = ?athome\n`; the rendered `athome` file ends with `config-file = ?theme\nconfig-file = ?local\n`; with ghostty on `PATH`, `font-size = 20` in `local` makes `ghostty +show-config` print `font-size = 20`.

### e2e (`test/e2e/verify-user-files.sh`)

- AC1: a home seeded with user content in every user-file row and every owned row; after `athome init --config`, each user-file seed is a subsequence of the result, and each owned seed is byte-identical under `backup/<ts>/`.
- AC2: empty home; `.zshrc`, `.zshenv`, `.config/git/config`, `tmux.conf`, ghostty `config` and canopy `user.conf` each equal their `<pair>`.
- AC2: empty home; `git config --get url.git@github.com:.pushInsteadOf` prints `https://github.com/`; `zsh -ic 'whence -w theme'` prints `theme: command`; `tmux -L t -f ~/.config/tmux/tmux.conf start \; show-environment -g CANOPY_STORE` prints `CANOPY_STORE=$HOME/.local/share/canopy`.
- AC2: empty home; `jj config list --user` and `podman info` exit 0 and show the drop-in keys; a `.envrc` of `declare -F use_rbw >/dev/null && export PROBE=ok` gives `direnv exec . printenv PROBE` = `ok`.
- AC2: empty home; `ls ~/.config/grofe/conf.d | head -1` prints `00-athome-env.toml`, `tail -1` prints `99-athome.toml`, and on a private grofe socket `show -gv status-format[0]` is non-empty (canopy's status source read the environment at load time).
- AC4: `core.editor = vi` below the git include gives `vi`; `set -g status-position top` below the tmux include makes `show -g status-position` print `status-position top`; `export EDITOR=nano` below the zsh hook gives `nano`.
- AC8: `[default]\nregion = us-east-1\n` keeps `region = us-east-1` after init.
- AC5: delete the `.zshrc` include; `athome update --yes` restores it; with no TTY, `chezmoi apply` does not, and `athome status` prints `include removed: .zshrc`.
- AC11: with athome's global hooks active, a repo whose `.git/hooks/pre-commit` appends a line to `marker`; `git commit` leaves one line in `marker`; a commit in `git worktree add ../wt` adds a second line.
- `test/git-hooks.bats` (AC11): with the repo hook a symlink to athome's own `pre-commit`, `git commit` exits 0 and athome's hook runs once (its log has one line).
- AC12, AC13: apply v0.6.0, edit `~/.zshenv`, then init with this version; untouched include targets are stubs, `~/.zshenv` holds the pair plus the edit.
- AC10: teardown after init on a seeded home leaves each user-file seed byte-identical.
- AC16: `~/.zshrc` as a symlink to `~/dotfiles/zshrc`; after init the link stays and `~/dotfiles/zshrc` has the pair.
- AC19: an empty home after init has `~/.config/nvim/init.lua` and `.athome`; a home seeded with `~/.config/nvim/init.lua` of `-- mine` keeps it and has no `.athome`.
- AC20: on an empty home after init, `mise ls --installed` lists every tool in `conf.d/athome.toml`.

### Existing tests that change

- Removed from `test/user-files.bats`, each ported above with the same inputs: the `zshrc:` tests (46, 55, 65, 72, 79, 88, 95, 101, 112, 303, 312, 318, 349), the `ssh config:` tests except 183 (124, 133, 141, 155, 164, 172, 328, 335, 342, 360), 369, and the `git:` tests at 220, 243 and 382.
- `test/user-files.bats:183` (ssh chain) feeds the sync output instead of `through`.
- `test/user-files.bats:214` reads the includeIf path from `~/.gitconfig` after sync, and renders `athome.gitconfig.tmpl` instead of `config.tmpl`.
- `test/user-files.bats:256` writes `~/.config/git/athome.gitconfig` instead of `~/.config/git/config`.
- `test/e2e/verify-teardown.sh:20, 23, 24`: athome-owned paths and created stubs are asserted under `backup/<ts>/` instead of gone.
- `test/e2e/verify.sh:27` checks `~/.config/mise/conf.d/athome.toml` instead of `config.toml`.
- `test/e2e/scenario.sh:51` (`applied 0`) stays, made true by the skip Checks (AC23).

## Out of scope

- The 3-way key merge for the tools without an include mechanism: A2.
- Changing athome's settings (values, themes, keymaps).
- System package state, gsettings, nmcli, nordvpn settings and `chsh`: settings stores, not files.
- Renaming generic scripts in `~/.local/bin` (`docker`, `theme`).
- A second chezmoi source managing the same targets.
- Restoring backups automatically.
- Windows.
