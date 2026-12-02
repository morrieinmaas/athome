# TUI revision

Status: draft, 2026-12-02. Issue: to be linked.

## Goal

- Every custom athome screen follows one key contract, one footer, one palette and one way of moving between screens, and nothing blocks the UI.

## Decisions

### The eight improvements

1. One key contract and one footer on every custom screen (home, machines, pick, confirm, review, progress).
2. One lipgloss palette, shared with the huh theme, honouring `NO_COLOR`.
3. Home and machines run in the alt screen; switching screens never leaves an old frame behind.
4. The init form shows its five steps, and shift+tab works across groups.
5. The GitHub and Bitwarden checks run asynchronously, with a spinner and cancel.
6. The review screen shows human labels grouped by step, with a cursor and per-line edit.
7. Progress shows `n/N`, elapsed time and words beside the glyphs, and keeps the summary after a failure.
8. Home follows state: its default selection, its visible items and its header.

### Key contract (custom screens only)

- `esc` and `q` go back one level; on home they quit with exit 0.
- `ctrl-c` quits the whole app from anywhere, huh forms included, with exit 130.
- `enter` confirms.
- `j`/`k` and the arrows move.
- `tab` is never a menu alias.
- huh forms keep huh's own `esc` behaviour.
- The footer is built from `bubbles/key` and `bubbles/help` and lists only the keys that work on that screen; huh forms use the same help style through the shared theme.

### Accessible and plain modes

- huh accessible mode (`WithAccessible(true)`) is used only when `ATHOME_ACCESSIBLE=1`.
- With no TTY on stdin or stdout, there is no TUI: `athome` prints usage and `athome init` uses its line prompts, as today.
- `ATHOME_PLAIN` keeps today's meaning.

### Home

- Not set up: the header is `athome <version> · not set up`; the default is `init`; `update` is hidden.
- Set up: the header is `athome <version> · <type> · <host> · @<handle>`; the default is `update`.
- `KeysReminder` is a second header line, shown only when set.
- After `update` started from home: if the binary was replaced, athome re-execs the new binary into home (`syscall.Exec`, same args); otherwise home is shown again with the updated state.
- After `init`, the TUI exits and the finish summary prints, as today; home is not shown again.

### Init form

- Five steps, each one or more huh groups: `Machine`, `Identity`, `Keys and secrets`, `Network`, `Extras`.
- Every group of step n shows `Step n/5 · <name>`, hidden groups included when they show.
- shift+tab moves back across groups with answers kept.
- Values that depend on earlier answers use huh's `TitleFunc` and `OptionsFunc`.

### Async checks

- The huh form runs inside a parent bubbletea model.
- The parent intercepts submit of a checked field (GitHub handle, Bitwarden vault URL) and runs the check as a `tea.Cmd` with a spinner.
- `esc` during a check cancels it; focus stays on the field, and a late result is ignored.
- Only the newest check's result is shown.
- `ErrCheckUnavailable` shows `could not reach <host>: enter uses it anyway, esc edits`; `<host>` is `github.com` for the handle and the vault URL's host for Bitwarden.
- Any other error shows today's message and cannot be overridden.

### Review screen

- It shows the form's human labels (`Machine type`, not `machineType`), grouped under the five step names.
- `j`/`k` move a cursor over the answer lines.
- `e` opens the init form at the cursor line's step, with all answers kept.
- `enter` applies.
- `q` and `esc` ask `discard answers? [y/N]`; `y` quits with exit 0, anything else stays.
- `b` is removed.

### Progress screen

- It shows `n/N`, elapsed `mm:ss`, and the words `done`, `failed` and `skipped` beside the glyphs.
- While running, `esc` and `q` ask `cancel the run? [y/N]`; `y` cancels with exit 130, anything else resumes.
- After a successful run, `q` exits 0; `esc` returns to home when started from home, else exits 0.
- After a failure, the summary and the failed step's error stay until `q` or `esc`; `q` exits 1; `esc` returns to home when started from home, else exits 1.

### Exit codes

- Tested at the `cli.Main` level: 0 normal quit, 1 failed run, 130 ctrl-c or cancelled run, 143 SIGTERM.
- `exitInterrupted` (cli.go:278) becomes 128 plus the signal number, so SIGTERM from `stopSignals` (cli.go:336) exits 143.

### Bloat cuts

- The `quit` and `back` menu items go; the footer shows the keys.
- `sync` and `sync all` merge into `sync`, with `all machines` first in its pick list.
- The duplicate `USER` default goes.
- The commit and `repo:` lines move to `athome version`.
- Long lists scroll; there is no filter by typing.

## Acceptance criteria

1. On machines, pick, confirm and progress (after the run), `esc` and `q` go back one level; on home they quit with exit 0.
2. `ctrl-c` on any screen, a huh field included, quits with exit 130 and restores the terminal.
3. Every custom screen's footer lists exactly the keys that screen handles.
4. With `NO_COLOR=1`, no screen emits an SGR colour parameter.
5. With `ATHOME_ACCESSIBLE=1`, the init form uses line prompts.
6. After returning from machines to home, only the home frame is on screen.
7. After `update` from home, home is shown again with the updated state, or the new binary is re-execed into home when it was replaced.
8. shift+tab from the first field of a group lands on the last visible field of the previous visible group, with its answer kept.
9. Every init group shows `Step n/5 · <name>` with its step's n.
10. While a check runs, the spinner advances and keys still respond; `esc` cancels the check.
11. `ErrCheckUnavailable` shows the `could not reach <host>` message, and a second `enter` accepts the value; any other error cannot be accepted.
12. The review screen shows labels, not config keys, grouped under the five step names.
13. On review, `e` opens the form at the cursor line's step with all answers kept; `q` and `esc` ask before discarding.
14. Progress shows `n/N`, elapsed `mm:ss`, and `done`, `failed`, `skipped` beside the glyphs.
15. After a failed step, the summary and the error stay until `q` or `esc`; `q` exits 1, and `esc` returns to home when started from home.
16. While a run is in progress, `esc` and `q` ask `cancel the run? [y/N]`, and only `y` cancels.
17. Home's default, visible items and header follow the set-up state.
18. Machines with an empty inventory shows `no machines yet` once and offers only `add`.
19. The add-machine form fits in 100x24 with its title visible, and shows `ctrl-c cancel` in its help.
20. The first key pressed after launch is never dropped.
21. SIGTERM while a screen is open restores the terminal and exits 143.
22. After `init` from home, the TUI exits and the finish summary prints; home is not shown again.

## Edge cases

1. Width under 60 columns: the footer wraps onto two lines; no key is truncated.
2. Resize mid-screen: the layout reflows on `tea.WindowSizeMsg`, no stale lines.
3. Height 10: lists scroll; header and footer stay visible.
4. No TTY on stdin or stdout: no TUI.
5. `NO_COLOR` set to an empty string: treated as unset.
6. A check cancelled in flight: the late result is ignored.
7. Two checks in quick succession on one field: only the latest result is shown.
8. Unicode and wide characters in host, handle or machine names: columns stay aligned.
9. 200 machines: the list scrolls and the cursor stays visible.
10. A hidden group (Bitwarden off): shift+tab skips it, and the step numbers do not shift.

## Test list

Layers: `tui` is Go unit tests in `internal/tui` (teatest where a program runs); `cli` is Go unit tests in `internal/cli` through `cli.Main`; e2e is `test/e2e/tui.sh`.

### Keys and exit codes

- `cli` `TestHomeQuitExit` (AC1): keys `q`, then separately `esc`, on home give `Main` exit 0.
- `tui` `TestBackOneLevel` (AC1): `esc` and `q` on machines, pick and confirm each return the parent screen's model; on progress after a successful run from home, `esc` returns home.
- `cli` `TestCtrlCExit` (AC2): `ctrl+c` on home, machines, review, progress and a huh input field each give exit 130, and the output ends with `\x1b[?1049l`.
- `cli` `TestSigtermExit` (AC21): SIGTERM sent while home is open gives exit 143, and the output ends with `\x1b[?1049l`.
- `tui` `TestFooterKeys` (AC3): goldens for home, machines, pick, confirm, review and progress; review's footer is exactly `j/k move · e edit · enter apply · q/esc quit`.
- `tui` `TestFooterNarrow` (E1): home at width 50 gives a footer of two lines, each at most 50 cells, containing every key of the 80-column footer.

### Palette and modes

- `tui` `TestNoColor` (AC4): with `NO_COLOR=1`, the output of every screen matched against `\x1b\[([0-9;]*)m` has no `;`-separated parameter in 30 to 49 or 90 to 107 (so `\x1b[1;38;5;2m` fails).
- `tui` `TestNoColorEmpty` (E5): with `NO_COLOR=""`, home's output has at least one SGR parameter in 30 to 49.
- `cli` `TestAccessibleInit` (AC5): `ATHOME_ACCESSIBLE=1`, stdin `1\n`; the output contains a line starting `Machine type` and no `\x1b[?25l` or `\x1b[A`.
- `cli` `TestAccessibleNotFromNoTTY` (AC5): no TTY and no `ATHOME_ACCESSIBLE` gives the plain line prompts, not huh accessible mode.
- `cli` `TestNoTTY` (E4): `Main(nil)` with stdin a pipe prints usage, exits 0, and the output has no `\x1b[?1049h`.

### Screens and navigation

- `tui` `TestOneFrame` (AC6): home, `j`, `enter` (machines), `esc`; the final view equals the home golden.
- `cli` `TestUpdateFromHomeReturns` (AC7): update from home with no binary change shows home again with the new version in the header.
- `cli` `TestUpdateFromHomeReexec` (AC7): update from home that replaced the binary calls the exec hook with the new path and the same args.
- `cli` `TestInitFromHomeExits` (AC22): init from home ends with the finish summary on stdout, and the home view is not rendered after it.
- `tui` `TestResize` (E2): `WindowSizeMsg` 50x10, then 120x40; the final view has no line wider than 120 and no line from the 50-column layout.
- `tui` `TestHeight10` (E3): machines with 20 entries at 80x10 renders exactly 10 lines, the header first and the footer last.
- `tui` `TestStartupKey` (AC20): `j` sent as the first message moves the home cursor.

### Init form

- `tui` `TestStepHeaders` (AC9): each visible group's title reads `Step 1/5 · Machine`, `Step 2/5 · Identity`, `Step 3/5 · Keys and secrets`, `Step 4/5 · Network`, `Step 5/5 · Extras`; the Bitwarden group reads `Step 3/5 · Keys and secrets`.
- `tui` `TestShiftTab` (AC8): `personal` in Machine type, tab to Identity, shift+tab focuses Machine type holding `personal`.
- `tui` `TestShiftTabHidden` (E10): with `useBitwarden = false`, shift+tab from Network's first field focuses the last field of the first `Keys and secrets` group, and Network still shows `Step 4/5`.

### Checks

- `tui` `TestCheckSpinner` (AC10): a check stubbed to return after 300ms; the spinner frame changes and a `j` sent meanwhile is handled before the result.
- `tui` `TestCheckCancel` (AC10, E6): `esc` during the check returns focus to the field; the late result leaves no message.
- `tui` `TestCheckLatest` (E7): two submits 10ms apart with stubs returning `first` after 200ms and `second` after 50ms show only `second`'s result.
- `tui` `TestCheckUnavailable` (AC11): `ErrCheckUnavailable` on the handle shows `could not reach github.com: enter uses it anyway, esc edits`; a second `enter` accepts the value.
- `tui` `TestCheckUnavailableBitwarden` (AC11): vault URL `https://vault.example.org` shows `could not reach vault.example.org: enter uses it anyway, esc edits`.
- `tui` `TestCheckHardError` (AC11): `the URL must start with https://` stays after a second `enter`, and the form does not advance.

### Review

- `tui` `TestReviewLabels` (AC12): golden shows `Machine type` under `Machine` and no `machineType`.
- `tui` `TestReviewEdit` (AC13): cursor on `Machine type`, `e` opens group 1 with every answer kept.
- `tui` `TestReviewDiscard` (AC13): `q` shows `discard answers? [y/N]`; `n` stays on review; `esc` then `y` quits.
- `tui` `TestReviewNoB` (AC13): `b` changes nothing.

### Progress

- `tui` `TestProgressGolden` (AC14): golden has `3/12`, `00:07`, `done`, `failed`, `skipped`.
- `tui` `TestProgressCancelPrompt` (AC16): while running, `q` shows `cancel the run? [y/N]`; `n` resumes; `esc` then `y` cancels and the model reports exit 130.
- `cli` `TestProgressFailure` (AC15): after a failed step, `j` and `enter` keep the summary and the error; `q` gives exit 1; from home, `esc` shows home.

### Home and machines

- `tui` `TestHomeNotSetUp` (AC17): header `athome 0.7.0 · not set up`, default `init`, no `update`.
- `tui` `TestHomeSetUp` (AC17): header `athome 0.7.0 · personal · LE2318 · @someone`, default `update`.
- `tui` `TestHomeKeysReminder` (AC17): with a reminder, line 2 is the reminder; without one, line 2 is blank.
- `tui` `TestMachinesEmpty` (AC18): golden shows `no machines yet` once and the single action `add`.
- `tui` `TestAddFormFits` (AC19): at 100x24 the view has at most 24 lines, the title `Add a machine` and `ctrl-c cancel`.
- `tui` `TestUnicodeAlign` (E8): `büro-π` and `box1` render with their second columns at the same cell offset.
- `tui` `TestLongList` (E9): 200 machines, 150 `j`; the cursor line is visible and the view is within the height.

### e2e

- `test/e2e/tui.sh` (AC1, AC6): private tmux socket, temp HOME; launch `athome`; `capture-pane` matches the home golden; `j enter` opens machines; `esc` returns to a pane equal to the home golden; `q` exits 0.

## Out of scope

- New features (new screens, new actions).
- Changes to init's questions or defaults.
- Mouse support.
- Filter by typing.
- Theming beyond the shared palette.
