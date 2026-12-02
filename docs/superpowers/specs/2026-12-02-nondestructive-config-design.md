# Non-destructive config provisioning

Status: draft, 2026-12-02. Issue: to be linked.

## Goal

- chezmoi writes only athome-owned paths.
- Every edit of a user file goes through one Go package, `internal/files`: one marked include line, marked gitconfig blocks, or tracked keys.
- athome never overwrites or deletes user content; anything it must move goes to a backup folder.

## Decisions

### Ownership and the sync command

- A user file is any config file not on the athome-owned list below; no chezmoi source entry targets one.
- `internal/files` owns every user-file edit and runs as `athome files sync`.
- `athome init` and `athome update` call it interactively, right after `chezmoi apply`.
- A new chezmoi script `run_after_07-files-sync.sh` runs `athome files sync --non-interactive` when `athome` is on `PATH`.
- Without `athome` on `PATH` it prints one line, `athome not on PATH: run "athome files sync" to update your config files`, and exits 0.
- Flags: `--non-interactive`, `--yes`, `--readd-includes`; there is no `--strict`.
- Exit codes: 0 done (unparsable targets included), 75 lock timeout, 1 any other error.
- The modify_ scripts `modify_dot_zshrc.tmpl`, `private_dot_ssh/modify_private_config.tmpl` and `modify_dot_gitconfig` are retired into `internal/files`.
- Their legacy-body migration stays: chezmoi renders the old bodies to `~/.config/athome/files/legacy/{zshrc,ssh}`, and `internal/files` drops lines matching them.
- athome's desired content for a key-merged tool is a fragment chezmoi renders to `~/.config/athome/files/<tool>/<name>`, e.g. `~/.config/athome/files/starship/starship.toml`.
- A symlinked user file is resolved with `filepath.EvalSymlinks`; the target is edited and the link stays.
- Writes are atomic (temp file in the same directory, then rename) and keep the file's mode.
- A file athome creates gets 0600 under `~/.ssh` and `~/.aws`, else 0644.

### Athome-owned paths

- athome-named: `athome.*`, `athome/`, `NN-athome.*`, `conf.d/athome.*`, `~/.config/athome/**`.
- zsh fragments: `~/.zsh/*.zsh`, `athome-env.zsh` included.
- tmux: `~/.config/tmux/athome.conf` and the scripts `~/.config/tmux/*.sh`.
- themes: `~/.config/themes/**`, `~/.config/ghostty/themes/**`, `~/.config/glow/styles/**`, `~/.claude/themes/**`.
- git: `~/.gitconfig-{personal,work,sidebiz}`, `~/.gitignore_global`, `~/.config/git/allowed_signers`, `~/.config/git/athome.gitconfig`, `~/.config/git/hooks/**`.
- ssh: `~/.ssh/athome/**`.
- units and agents: the athome units in `~/.config/systemd/user/`, `~/.config/autostart/nm-applet.desktop`, `~/Library/LaunchAgents/com.local.caps-to-control.plist`.
- wallpaper: `~/Pictures/Wallpapers/black.png`.
- scripts: the athome scripts in `~/.local/bin/`, `~/.config/swiftbar/vpn.10s.sh`.
- symlinks: `~/.claude/skills`, `~/.config/opencode/skills`.
- single-user tool configs: `~/.config/md2pdf/github.typ`.
- nvim: `~/.config/nvim/**`, only while it is absent or carries the marker `~/.config/nvim/.athome`.
- drop-ins: mise `conf.d/athome.toml`, jj `conf.d/athome.toml`, `containers.conf.d/athome.conf`, `registries.conf.d/athome.conf`, direnv `lib/athome.sh`, grofe `conf.d/00-athome-env.toml` and `conf.d/99-athome.toml`, `noctalia/athome.toml`, `environment.d/athome.conf`.
- create-once files (`create_`: gh-dash, slk, niri, qt5ct, qt6ct): written only when missing, then the user's.

### State and lock

- State lives in `~/.local/state/athome/files/state.json`:
  ```json
  {"version": 1, "targets": {
    ".zshrc": {"include": "added", "created": false},
    ".config/starship.toml": {"created": true, "keys": {"/add_newline": false}}}}
  ```
- Target names are paths relative to `$HOME`.
- `include` is `never`, `added` or `declined`; a target without an entry counts as `never`.
- `created` is true when athome created the file.
- `keys` maps a JSON Pointer into the parsed file to athome's last-written value; `""` is the whole file.
- A missing state file is treated as empty, with no warning.
- A corrupt state file is treated as empty and moved to backup; `athome status` warns `files state was unreadable and was reset`.
- The lock file `~/.local/state/athome/files/lock` (flock) serialises runs.
- A held lock is waited on for up to 10s; then the run exits 75 with `another athome files run holds the lock`.

### Include lines

- The include line goes at the top of the user file, with a marker comment line `# athome` directly above it.
- ssh puts the pair above the first `Host` or `Match` line instead.
- A missing user file is created holding only the marker and the include line, and gets `created: true`.
- `~`, `$HOME` and absolute spellings of the same include path count as the same line.
- Legacy unmarked lines count as athome's, are left as they are, and are never duplicated:
  - the zsh hook `[[ -f "$HOME/.zsh/athome.zsh" ]] && source "$HOME/.zsh/athome.zsh"`;
  - the ssh line `Include athome/*.conf`;
  - unmarked `[includeIf "gitdir:~/<scope>/"]` blocks with `path = ~/.gitconfig-<scope>` in `~/.gitconfig`.

### Re-add per include state

- `never`: added on any run without a prompt; becomes `added`.
- `added` but missing, interactive: asks `<path>: athome's include line is gone. Add it back? [Y/n]`, default yes; "n" sets `declined`.
- `added` but missing, `--non-interactive`: not added; `athome status` reports `include removed`.
- `declined`: never added, except by `athome files sync --readd-includes`.
- `--yes` answers prompts with their default and never overrides `declined`.

### Precedence per tool

- zsh, git, tmux and canopy are last-wins: a user line below the include wins.
- ghostty loads `config-file` includes after the whole file:
  - the user's `~/.config/ghostty/config` gets `config-file = ?athome` at the top;
  - athome's `~/.config/ghostty/athome` ends with `config-file = ?local`;
  - user overrides go in `~/.config/ghostty/local`, the same pattern as ssh's `config.local`.
- ssh is first-wins: overrides go in `~/.ssh/config.local`, which `base.conf` reads before its `Host *` defaults (unchanged).
- git: `internal/files` appends the three includeIf blocks at the end of `~/.gitconfig`, each under `# athome`, with an empty `[user]` before them when the file has none.
- Appending keeps the per-directory identity above a global `user.email` in precedence.

### Key merge

- Used for tools with no include mechanism.
- Formats: TOML, YAML, JSONC (comments and trailing commas kept), INI.
- Values are compared whole per key path; an array or a list of objects is one value.
- A file whose top level is not a map (Zed `keymap.json`, smug project files) is one value at key path `""`.
- bat's `config` is merged line by line, keyed on the flag name (`--theme`).
- A missing key is added and recorded.
- A key equal to its recorded last-written value is updated to the new desired value.
- A key that differs from its recorded value is kept; `athome status` reports `kept your value`.
- A key athome never recorded is never touched, also when it existed before athome's first write.
- The file is backed up before athome's first edit of it.
- An unparsable target is left untouched; `athome status` reports `could not parse`; sync exits 0.
- `~/.aws/config` is add-only: missing profiles and keys are added; an existing value never changes, `[default]` included.

### Migration (pre-apply)

- A step `files-migrate` runs in `athome init` and `athome update` before `chezmoi apply`, never inside a chezmoi script.
- It reads the last-render hashes from `chezmoi state dump` (bucket `entryState`, field `contentsSHA256`), taken before apply.
- Include target (`~/.zshenv`, `~/.config/git/config`, tmux.conf, ghostty config, canopy user.conf):
  - hash equals the last render: the old body moves to backup and the file becomes the include stub;
  - otherwise: the file is kept, and sync adds the include line.
- Drop-in tool (mise, jj, direnv, podman, grofe): the old athome-written file moves to backup when its hash matches.
- When it does not match, it stays, and `athome status` warns `<path> overrides athome's drop-in`; mise's `config.toml` outranks `conf.d`.
- Key-merged target: the file is kept.
- When its hash equals the last render, the state is seeded with each athome key's current value, so the next sync updates them; otherwise nothing is seeded.
- nvim: when every file of the tree matches its last render, the step writes `~/.config/nvim/.athome`.
- A second run changes nothing.

### Safety net (pre-apply)

- The same step checks every target from `chezmoi managed --include=files,symlinks`.
- A target that exists and whose hash is neither the last render nor the new render (`chezmoi cat`), or that chezmoi never wrote, moves to backup before apply.
- A symlink is compared by its link target.
- `create_` targets are skipped.
- `athome status` lists each moved target as `backed up your edit: <backup path>`.

### Per-tool rules

- nvim: no `NVIM_APPNAME`.
  - `.chezmoiignore` skips `.config/nvim/**` when `~/.config/nvim` exists without `.athome`;
  - a foreign tree is left alone, and `athome status` reports `nvim: your own config, athome's not installed`.
- git: `~/.config/git/config` becomes a user file whose include is `[include] path = athome.gitconfig`; the body moves to `athome.gitconfig`.
- git hooks: the global hooks in `~/.config/git/hooks` run the repo's own `.git/hooks/<name>` after their own checks.
- grofe: the fragment is `~/.config/grofe/conf.d/99-athome.toml`, so it sorts after canopy's file.
- grofe: `conf.d/00-athome-env.toml` holds the `[environment]` table, so it loads before every canopy fragment (`20-canopy-*`) that reads those paths; `99-athome.toml` holds `compat-identity` and the rest.
- grofe: `config.toml` and `user.toml` follow the drop-in migration rule.
- mise: `run_after_06-setup-mise.sh` checks `~/.config/mise/conf.d/athome.toml` and runs `mise trust` on it.
- fish, kitty and sudoers.d are not managed.

### Deletes

- A delete of a config target under `$HOME` moves it to `~/.local/state/athome/backup/<UTC timestamp>/<path relative to $HOME>`.
- Go uses `files.Backup`; shell scripts use `athome_backup` from `.chezmoitemplates/backup.sh`, with the same layout. The shell helper exists because `run_before_20` can run before the binary is installed; both are tested against the same layout (`TestBackupLayout`, `test/files-sync.bats`).
- A second backup within the same second gets a `-N` suffix on the timestamp folder.
- `.chezmoiremove` is replaced by `run_before_04-retire-targets.sh`, which moves `~/.config/yazi`, `~/.config/nvim/lua/config/lazy.lua` and `~/.config/nvim/lazy-lock.json` to backup.
- The nvim files move only when the tree carries `.athome`.
- `run_once_after_22` and `run_before_20` move the `~/.claude/*` targets to backup instead of `rm -rf`.
- `/etc/greetd/config.toml` and Zen `policies.json` stay athome-written; the existing file is backed up once before the first write.
- Allowed plain deletes:
  - `mktemp` paths;
  - the tool layers `athome teardown --all` removes;
  - files `athome secrets` rekey writes itself;
  - the legacy-marker deletes in `run_once_15-setup-wifi-backend` and `run_onchange_after_24-enable-canopy-tmux-service`.

### Teardown

- `athome teardown --dotfiles` removes athome-owned paths and every `# athome`-marked line or block.
- It removes an empty `[user]` that athome added to `~/.gitconfig`.
- It removes merged keys still at their recorded value.
- It deletes a user file only when `created` is true and nothing but athome's content is left.
- Backups stay; teardown prints the backup folder.

### Docs

- The "What athome owns vs what you own" table in `docs/customizing.md` is rewritten from the inventory below.

## Inventory

| Target | Today | After |
| --- | --- | --- |
| `~/.zshrc` | modify_ hook | include `[[ -f "$HOME/.zsh/athome.zsh" ]] && source "$HOME/.zsh/athome.zsh"` |
| `~/.zshenv` | full overwrite | include `source "$HOME/.zsh/athome-env.zsh"`; body in `athome-env.zsh` |
| `~/.ssh/config` | modify_ Include | include `Include athome/*.conf` above the first `Host`/`Match` |
| `~/.gitconfig` | modify_ appends includeIf | marked includeIf blocks appended |
| `~/.config/git/config` | full overwrite | include `[include] path = athome.gitconfig`; body in `athome.gitconfig` |
| `~/.gitconfig-{scope}`, `~/.gitignore_global`, `allowed_signers`, git hooks | full overwrite | athome-owned, same names; hooks chain |
| `~/.config/tmux/tmux.conf` | full overwrite (stub) | include `source-file -q ~/.config/tmux/athome.conf` |
| `~/.config/ghostty/config` | full overwrite | include `config-file = ?athome`; `athome` ends with `config-file = ?local` |
| `~/.config/canopy/user.conf` | full overwrite | include `source-file -q ~/.config/canopy/athome.conf` |
| `~/.config/grofe/config.toml`, `user.toml` | full overwrite | `conf.d/00-athome-env.toml` + `conf.d/99-athome.toml`; old files migrated |
| `~/.config/mise/config.toml` | full overwrite | `conf.d/athome.toml`; old file migrated |
| `~/.config/jj/config.toml` | full overwrite | `conf.d/athome.toml`; old file migrated |
| `~/.config/containers/containers.conf` | full overwrite | `containers.conf.d/athome.conf`; old file migrated |
| `~/.config/direnv/direnvrc` | full overwrite | `lib/athome.sh`; old file migrated |
| starship, bottom, btm, superfile, worktrunk, `direnv.toml` | full overwrite | key merge, TOML |
| gh `config.yml`, lazygit, lazydocker | full overwrite | key merge, YAML |
| zed `settings.json`, opencode, opensessions, fastfetch | full overwrite | key merge, JSONC |
| matterhorn `config.ini` | full overwrite | key merge, INI |
| zed `keymap.json`, smug `*.yaml` | full overwrite | key merge, one value per file |
| bat `config` | full overwrite | key merge per flag line |
| `~/.aws/config` | full overwrite | key merge, INI, add-only |
| `~/.config/md2pdf/github.typ`, glow styles | full overwrite | athome-owned |
| `~/.config/nvim/**` | full overwrite of the tree | athome's only when absent or marked `.athome` |
| `.chezmoiremove` targets | delete | moved to backup |
| `~/.claude/*` in `run_once_after_22`, `run_before_20` | `rm -rf` | moved to backup |
| `/etc/greetd/config.toml`, Zen `policies.json` | full overwrite | backed up once before the first write |

## Acceptance criteria

1. On a home where every inventory target holds user content, `athome init` keeps every user line; only marked lines, marked blocks and recorded keys are added.
2. On an empty home, each include target holds only the marker and its include line; git, tmux, zsh, ghostty and the drop-ins jj, podman, direnv and grofe load athome's settings.
3. Each include line sits under one `# athome` marker, exactly once, at the top; in ssh it sits above the first `Host`/`Match`.
4. A setting the user writes below the include line beats athome's in git, tmux and zsh; in ghostty, a setting in `~/.config/ghostty/local` beats athome's.
5. A key the user changed survives a sync in which athome's desired value changed, and `athome status` lists it as `kept your value`.
6. A key still at its recorded value is updated when athome's desired value changes.
7. Keys athome never recorded, and their comments, stay byte-identical.
8. In `~/.aws/config`, an existing `[default] region` is unchanged after sync, and missing athome profiles are added.
9. Re-add follows the include state: `never` adds silently, `added` asks interactively and only reports non-interactively, `declined` adds only with `--readd-includes`, and `--yes` never overrides `declined`.
10. Legacy unmarked athome lines and blocks are recognised and not duplicated.
11. Every delete of a config target under `$HOME` goes to `backup/<ts>/`, except the listed allowed deletes.
12. After `athome teardown --dotfiles --execute --yes`, a user file athome only added marked lines or keys to is byte-identical to its pre-athome content, and a stub athome created is gone.
13. A repo's own `.git/hooks/pre-commit` still runs while athome's global hooks are active.
14. On a v0.6.0 home whose files match the last render, migration turns include targets into stubs, moves old drop-in files to backup, seeds merge state for key-merged files, and marks the nvim tree.
15. On a v0.6.0 home with user edits, an edited include target keeps its edit and gains the include line, and an edited mise `config.toml` stays with a status warning.
16. A hand-edited athome-owned path is moved to backup before apply, and `athome status` lists it.
17. A symlinked user file has its target edited, and the link stays a link.
18. A corrupt state file is reset with a status warning; a held lock makes sync exit 75 after 10s.
19. `chezmoi apply` runs `athome files sync --non-interactive` when `athome` is on `PATH`, and prints the one notice line when it is not.
20. A foreign `~/.config/nvim` is left alone and reported; an absent one gets athome's tree with `.athome`.
21. On an empty home, `mise install` installs the tools listed in `conf.d/athome.toml`.
22. After apply on a home with `~/.config/yazi`, it is under `backup/<ts>/.config/yazi`.
23. The ownership table in `docs/customizing.md` names exactly the inventory targets and their mechanism.

## Edge cases

1. Empty user file: the marker and include become its only content.
2. User file without a trailing newline: a newline is added before athome's lines, never glued.
3. The same marked include twice: one is kept, at the top.
4. The include moved lower by the user: left where it is, not duplicated.
5. `~`, `$HOME` and absolute spellings of one include: the same line.
6. File mode 0600 on `~/.ssh/config` and `~/.aws/config` stays 0600 after sync.
7. CRLF line endings: kept by include and merge.
8. Unicode in user content: passes through include and merge unchanged.
9. Unparsable key-merge target: untouched, reported, exit 0.
10. JSONC with comments and trailing commas: both kept after a merge.
11. A 1 MB user file: round-trips without truncation.
12. Two sync runs at once: the second waits on the lock.
13. Two backups within one second: the second folder gets `-1`.
14. Missing state file: treated as empty, no warning.
15. A key present before athome's first write: kept and never recorded.
16. An array value that differs in one element: treated as one changed value.
17. A `create_` target the user changed: skipped by the safety net.
18. A migration run twice: the second changes nothing.

## Test list

Layers: `files`, `status`, `teardown`, `steps` and `cli` are Go unit tests in `internal/<name>`; bats is `test/*.bats`; e2e is `test/e2e` on the arch and fedora images.

### Include lines

- `files` `TestIncludeEmpty` (AC2, E1): `""` for `.zshrc` gives `# athome\n[[ -f "$HOME/.zsh/athome.zsh" ]] && source "$HOME/.zsh/athome.zsh"\n`.
- `files` `TestIncludeTop` (AC3): `export A=1\n` gives the marker and hook, then `export A=1\n`.
- `files` `TestIncludeSSHAboveHost` (AC3): `ServerAliveInterval 30\nHost a\n  User b\n` gives `ServerAliveInterval 30\n# athome\nInclude athome/*.conf\nHost a\n  User b\n`.
- `files` `TestIncludeSSHAboveMatch` (AC3): `Match all\n  User b\n` gives the pair, then `Match all\n  User b\n`.
- `files` `TestIncludeNoTrailingNewline` (E2): `export A=1` gives the pair, then `export A=1\n`.
- `files` `TestIncludeDuplicate` (E3): pair, `x\n`, pair gives pair, `x\n`.
- `files` `TestIncludeMoved` (E4): `x\n` then the pair gives the same bytes.
- `files` `TestIncludeSpellings` (E5): `source "~/.zsh/athome.zsh"`, `source "$HOME/.zsh/athome.zsh"` and `source "/home/u/.zsh/athome.zsh"` each give the input unchanged.
- `files` `TestIncludeCRLF` (E7): `a\r\nb\r\n` gives `# athome\r\n<hook>\r\na\r\nb\r\n`.
- `files` `TestIncludeUnicode` (E8): `# büro-π ✓\n` gives the pair, then the same bytes.
- `files` `TestIncludeLarge` (E11): 1 MB of `# x\n` lines gives the pair plus the input, length input + pair.
- `files` `TestIncludeMode` (E6): `~/.ssh/config` at 0600 is 0600 after sync; a 0640 `.zshrc` stays 0640.
- `files` `TestLegacyZshHook` (AC10): `[[ -f "$HOME/.zsh/athome.zsh" ]] && source "$HOME/.zsh/athome.zsh"\n` unchanged, state `added`.
- `files` `TestLegacySSHInclude` (AC10): `Include athome/*.conf\nHost a\n` unchanged.
- `files` `TestLegacyGitIncludeIf` (AC10): a `~/.gitconfig` with `[user]` and three unmarked includeIf blocks after it is unchanged.
- `files` `TestGitIncludeIfAppend` (AC3): `[credential]\n\thelper = x\n` gains `[user]`, then three blocks each under `# athome`, in the order personal, work, sidebiz.
- `files` `TestLegacyZshBody` (AC10): the rendered v1 to v6 zshrc bodies with a user line `alias k=kubectl` inside give the pair plus `alias k=kubectl\n`.
- `files` `TestLegacySSHBody` (AC10): the old ssh body plus `Host mybox\n  HostName m\n` gives the pair plus the user host block.

### Re-add

- `files` `TestReaddNever` (AC9): state `never`, include missing, `--non-interactive` adds it; state becomes `added`.
- `files` `TestReaddAskedYes` (AC9): state `added`, include missing, interactive input `\n` adds it.
- `files` `TestReaddAskedNo` (AC9): input `n\n` leaves the file unchanged and sets `declined`; a second run prints no prompt.
- `files` `TestReaddNonInteractive` (AC9): state `added`, include missing, `--non-interactive` leaves the file unchanged; `status` gets `include removed`.
- `files` `TestReaddYesKeepsDeclined` (AC9): state `declined`, `--yes` leaves the file unchanged.
- `files` `TestReaddFlag` (AC9): state `declined`, `--readd-includes` adds it; state becomes `added`.

### Key merge

- `files` `TestMergeTOMLAdd` (AC1): `theme = "x"\n` with desired `add_newline = false` gives `theme = "x"\nadd_newline = false\n`.
- `files` `TestMergeTOMLUpdate` (AC6): `add_newline = false\n`, recorded `false`, desired `true` gives `add_newline = true\n`.
- `files` `TestMergeTOMLKept` (AC5): `add_newline = true\n`, recorded `false`, desired `false` gives the input unchanged and the report `kept your value: /add_newline`.
- `files` `TestMergeTOMLUnknown` (AC7): `# mine\nfoo = 1 # c\n` with desired `bar = 2` keeps the first two lines byte-identical.
- `files` `TestMergeYAML`, `TestMergeJSONC`, `TestMergeINI`: the same four cases, with inputs `theme: x\n`, `{"theme": "x"}\n`, `[s]\ntheme = x\n`.
- `files` `TestMergeJSONCTrailing` (E10): `{\n  // c\n  "a": 1,\n}\n` with desired `"b": 2` gives `{\n  // c\n  "a": 1,\n  "b": 2,\n}\n`.
- `files` `TestMergeCRLF` (E7): `a = 1\r\n` with desired `b = 2` gives `a = 1\r\nb = 2\r\n`.
- `files` `TestMergeUnicode` (E8): `name = "büro-π"\n` with desired `b = 2` keeps line 1 byte-identical.
- `files` `TestMergeArrayWhole` (E16): `x = [1, 2, 3]\n`, recorded `[1, 2]`, desired `[1, 4]` gives the input unchanged, reported kept.
- `files` `TestMergeFileLevel` (AC5): Zed `keymap.json` `[{"bindings": {}}]` differing from recorded `[]` is kept and reported at `""`.
- `files` `TestMergeBat` (AC6): `--style=plain\n--theme="a"\n`, recorded `--theme="a"`, desired `--theme="b"` gives `--style=plain\n--theme="b"\n`.
- `files` `TestMergePreexisting` (E15): `a = 1\n`, no record, desired `a = 2` gives `a = 1\n`, and the state has no `/a`.
- `files` `TestMergeAWSAddOnly` (AC8): `[default]\nregion = us-east-1\n` with desired `region = eu-west-1` and `[profile p]` gives the input plus `[profile p]` and its keys.
- `files` `TestMergeUnparsable` (E9): `a = = 1\n` is unchanged, the report is `could not parse`, sync exits 0.
- `files` `TestMergeLarge` (E11): a 1 MB TOML file with nothing to change is byte-identical.
- `files` `TestMergeBackupFirstEdit` (AC7): the first edit of `starship.toml` writes `backup/<ts>/.config/starship.toml` with the original bytes; the second edit writes none.

### State, lock, backup, symlink

- `files` `TestStateMissing` (E14): no state file gives an empty state and no warning.
- `files` `TestStateCorrupt` (AC18): `{` gives an empty state, the file is moved to backup, and `status` gets `files state was unreadable and was reset`.
- `files` `TestLockWait` (E12): a lock released after 1s lets the second run finish with exit 0.
- `cli` `TestFilesSyncLockTimeout` (AC18): a lock held for 11s makes `athome files sync` exit 75 with `another athome files run holds the lock`.
- `files` `TestBackupLayout` (AC11): `Backup("$HOME/.config/yazi")` moves it to `backup/20261202T120000Z/.config/yazi`, mode kept.
- `files` `TestBackupCollision` (E13): two backups at the same clock give `20261202T120000Z` and `20261202T120000Z-1`.
- `files` `TestSymlinkTarget` (AC17): `~/.zshrc` linking to `dotfiles/zshrc` gets the include in `dotfiles/zshrc`; `~/.zshrc` is still a link.

### Migration and safety net

- `steps` `TestMigrateIncludeStub` (AC14): `~/.zshenv` equal to its entryState hash moves to backup and becomes the stub.
- `steps` `TestMigrateIncludeEdited` (AC15): an edited `~/.zshenv` stays; after sync it is the pair plus the edited bytes.
- `steps` `TestMigrateDropIn` (AC14): `~/.config/mise/config.toml` equal to its hash moves to backup.
- `steps` `TestMigrateDropInEdited` (AC15): an edited mise `config.toml` stays; `status` warns `.config/mise/config.toml overrides athome's drop-in`.
- `steps` `TestMigrateKeySeed` (AC14): `starship.toml` equal to its hash with `add_newline = false` seeds `/add_newline: false`; a later sync with desired `true` writes `true`.
- `steps` `TestMigrateKeyEdited` (AC14): an edited `starship.toml` seeds nothing.
- `steps` `TestMigrateNvimMarker` (AC14): an nvim tree whose files all match gets `.athome`; one edited file means no marker.
- `steps` `TestMigrateTwice` (E18): a second run moves nothing and writes nothing.
- `steps` `TestSafetyNet` (AC16): `~/.config/tmux/battery.sh` with a hash matching neither render moves to backup; `status` lists `backed up your edit`.
- `steps` `TestSafetyNetNeverWritten` (AC16): a managed target with no entryState that differs from the new render moves to backup.
- `steps` `TestSafetyNetSymlink` (AC16): `~/.claude/skills` pointing elsewhere moves to backup.
- `steps` `TestSafetyNetCreateOnce` (E17): an edited `~/.config/slk/config.toml` stays.
- `steps` `TestMigrateBeforeApply`: the update step list has `files-migrate` directly before `apply`, and `files-sync` directly after.

### Teardown, status, cli

- `teardown` `TestTeardownMarkedOnly` (AC12): `.zshrc` of `x\n` after sync and teardown is `x\n`.
- `teardown` `TestTeardownCreatedStub` (AC12): a created `.zshrc` holding only the pair is deleted.
- `teardown` `TestTeardownGitconfig` (AC12): `[credential]\n\thelper = x\n` after sync and teardown is byte-identical, the empty `[user]` gone.
- `teardown` `TestTeardownKeys` (AC12): `theme = "x"\n` after a merge that added `add_newline` and teardown is `theme = "x"\n`.
- `status` `TestStatusFiles`: the files report renders `kept your value`, `include removed`, `could not parse`, `backed up your edit`, the drop-in warning and the nvim line, one per line.
- `teardown` `TestNoPlainDeleteOfConfig` (AC11): `teardown --dotfiles --execute --yes` on a temp HOME with a fixed clock; every user-file path that no longer exists is present under `backup/20261202T120000Z/`.

### bats

- `test/files-sync.bats` (AC19): with an `athome` stub on `PATH` that records its args, the rendered `run_after_07-files-sync.sh` calls it with `files sync --non-interactive`; with no `athome`, it prints the notice line and exits 0.
- `test/files-sync.bats` (AC22): the rendered `run_before_04-retire-targets.sh` on a temp HOME with `~/.config/yazi/x` leaves `backup/<ts>/.config/yazi/x`.
- `test/files-sync.bats` (AC20): `.chezmoiignore` rendered with `~/.config/nvim/init.lua` and no `.athome` lists `.config/nvim/**`; with `.athome` it does not.
- `test/files-sync.bats` (AC11): `athome_backup` moves a file to the same layout as `TestBackupLayout`.
- `test/repo.bats` (AC23): every target in the inventory table appears in the `docs/customizing.md` ownership table with the same mechanism, and no other row exists.
- `test/user-files.bats` (AC4): with ghostty on `PATH`, `font-size = 20` in `local` makes `ghostty +show-config` print `font-size = 20`; without ghostty, the file check above stands in.

### e2e

- `test/e2e/verify-user-files.sh` (AC1): a seeded home with user content in every inventory target; after `athome init --config`, each seed file is a subsequence of the result (diff per file).
- `test/e2e/verify-user-files.sh` (AC2): empty home; `.zshrc`, `.zshenv`, `.config/git/config`, `tmux.conf`, ghostty `config` and canopy `user.conf` each equal `# athome` plus their inventory include line.
- `test/e2e/verify-user-files.sh` (AC2): empty home; `git config --get url.git@github.com:.pushInsteadOf` prints `https://github.com/`, `zsh -ic 'whence -w theme'` prints `theme: command`, `tmux -L t -f ~/.config/tmux/tmux.conf start \; show-environment -g CANOPY_STORE` prints `CANOPY_STORE=$HOME/.local/share/canopy`.
- `test/e2e/verify-user-files.sh` (AC2): empty home; `jj config list --user` and `podman info` exit 0 and show the `athome.toml` / `athome.conf` keys; a `.envrc` of `declare -F use_rbw >/dev/null && export PROBE=ok` gives `direnv exec . printenv PROBE` = `ok`; `ls ~/.config/grofe/conf.d | tail -1` prints `99-athome.toml`, `ls ~/.config/grofe/conf.d | head -1` prints `00-athome-env.toml`, and `grofe show-environment -g CANOPY_STORE` (private socket) prints the canopy path.
- `test/user-files.bats` (AC2, AC4): ghostty `config` is the pair `# athome` / `config-file = ?athome`, and the rendered `athome` file's last line is `config-file = ?local`.
- `test/e2e/verify-user-files.sh` (AC4): `core.editor = vi` below the git include gives `vi`; `set -g status-position top` below the tmux include makes `show -g status-position` print `status-position top`; `export EDITOR=nano` below the zsh hook gives `nano`.
- `test/e2e/verify-user-files.sh` (AC8): `[default]\nregion = us-east-1\n` stays after init.
- `test/e2e/verify-user-files.sh` (AC9): delete the `.zshrc` include; `athome update --yes` restores it; with no TTY, `chezmoi apply` does not, and `athome status` prints `include removed`.
- `test/e2e/verify-user-files.sh` (AC13): a repo whose `.git/hooks/pre-commit` touches `marker`; `git commit` creates `marker`.
- `test/e2e/verify-user-files.sh` (AC14, AC15): apply v0.6.0, edit `~/.zshenv`, then init with this version; untouched targets are stubs, `~/.zshenv` holds the pair plus the edit.
- `test/e2e/verify-user-files.sh` (AC12): teardown after init on a seeded home leaves each seed file byte-identical.
- `test/e2e/verify-user-files.sh` (AC17): `~/.zshrc` as a symlink to `~/dotfiles/zshrc`; after init the link stays and `~/dotfiles/zshrc` has the include.
- `test/e2e/verify-user-files.sh` (AC20): on an empty home after init, `~/.config/nvim/init.lua` and `~/.config/nvim/.athome` exist; on a home seeded with `~/.config/nvim/init.lua` of `-- mine`, that file is unchanged and no `.athome` exists.
- `test/e2e/verify-user-files.sh` (AC21): on an empty home after init, `mise ls --installed` lists every tool in `conf.d/athome.toml`.

### Existing tests that change

- Removed from `test/user-files.bats` (replaced by the `files` tests above): every `zshrc:` test (lines 46, 55, 65, 72, 79, 88, 95, 101, 112, 303, 312, 318, 349), every `ssh config:` test except 183 (lines 124, 133, 141, 155, 164, 172, 328, 335, 342, 360), 369, and the `git:` tests at 220, 243 and 382.
- `test/user-files.bats:183` (ssh chain) feeds the sync output instead of `through`.
- `test/user-files.bats:214` reads the includeIf path from `~/.gitconfig` after sync, and renders `athome.gitconfig.tmpl` instead of `config.tmpl`.
- `test/user-files.bats:256` writes `~/.config/git/athome.gitconfig` instead of `~/.config/git/config`.
- `test/e2e/verify-teardown.sh:20` changes to: `~/.config/git/config` exists and has no `# athome` line.
- `test/e2e/verify-teardown.sh:22` (mise data removed) stays: it is an allowed tool-layer delete.
- `test/e2e/verify.sh:27` checks `~/.config/mise/conf.d/athome.toml` instead of `config.toml`.

## Out of scope

- Changing athome's settings (values, themes, keymaps).
- System package state, gsettings, nmcli, nordvpn settings and `chsh`: settings stores, not files.
- Renaming generic scripts in `~/.local/bin` (`docker`, `theme`).
- A second chezmoi source managing the same targets.
- Restoring backups automatically.
- Windows.
