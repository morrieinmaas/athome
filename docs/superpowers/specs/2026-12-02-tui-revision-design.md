# TUI revision

Status: draft, 2026-12-02. Issue: to be linked.

## Goal

- Every athome screen follows one key contract, one footer, one palette and one way of moving between screens, and nothing blocks the UI.

## Decisions

- All eight review improvements plus the bloat cuts, in one spec.
- Key contract on every screen:
  - `esc` and `q` go back one level; on the top level (home) they quit;
  - `ctrl-c` quits the whole app from anywhere, with exit 130;
  - `enter` confirms;
  - `j`/`k` and arrows move;
  - `tab` is next field in forms only, never a menu alias.
- One footer built from `bubbles/key` + `bubbles/help` on every custom screen, listing only the keys that work on that screen; huh forms use the same help style through a shared theme.
- One lipgloss palette, shared with the huh theme, honouring `NO_COLOR`.
- Accessible mode (huh `WithAccessible`) when `ATHOME_ACCESSIBLE=1` or stdout is not a TTY; plain output stays as today (`ATHOME_PLAIN`).
- Home and machines run in the alt screen; switching screens never leaves an old frame behind; init and update return to home when started from home.
- The init form is one huh form with five groups, shift+tab works across groups, and each group shows `Step n/5 · <name>`.
- GitHub and Bitwarden checks run as `tea.Cmd`s with a spinner; a failed check reads `could not reach <host>: enter uses it anyway, esc edits` on the field.
- The review screen shows the form's human labels grouped by step, and `e` jumps back to the group of the selected line.
- Progress shows `n/N` and elapsed time, writes the words `done`, `failed` and `skipped` next to the glyphs, and after a failure keeps the summary on screen until `q`.
- Home's default selection follows state: `init` when not set up, else `update`; `update` is hidden when not set up; the header is one line: `athome <version> · <type> · <host> · @<handle>`.
- Bloat cuts:
  - the `quit` and `back` menu items go (the footer shows the keys);
  - `sync` and `sync all` merge into `sync` with an `all machines` entry first in its pick list;
  - the duplicate `USER` default goes;
  - the commit and `repo:` lines move to `athome version`;
  - `tab` stops being a menu alias.

## Acceptance criteria

1. On home, machines, review and progress, `esc` and `q` go back one level; on home they quit with exit 0.
2. `ctrl-c` on any screen, form field included, quits the app with exit 130 and restores the terminal.
3. Every custom screen renders a footer whose keys are exactly the keys that screen handles.
4. With `NO_COLOR=1`, no ANSI colour sequences appear in any screen's output.
5. With `ATHOME_ACCESSIBLE=1`, the init form runs in huh accessible mode (line prompts, no cursor drawing).
6. After returning from machines to home, the screen shows only the home frame (no machines frame above or below).
7. After `init` or `update` started from home completes, home is shown again with the updated state.
8. In the init form, shift+tab from the first field of group 2 lands on the last field of group 1 with its answer kept.
9. Each init group header shows `Step n/5` with the right n.
10. While a GitHub or Bitwarden check runs, the spinner animates and keys still respond; `esc` cancels the check.
11. A failed check shows `could not reach <host>: enter uses it anyway, esc edits` and a second `enter` accepts the value.
12. The review screen shows labels, not config keys (`Machine type`, not `machineType`), grouped under the five step names.
13. `e` on a review line opens the init form at that line's group with all answers kept.
14. Progress shows `n/N`, elapsed `mm:ss`, and the words `done`, `failed`, `skipped` beside the glyphs.
15. After a failed step, the progress screen stays until `q`, showing the summary and the failed step's error.
16. Home selects `init` by default when the machine is not set up and hides `update`; when set up it selects `update`.
17. Home's header is one line in the form `athome <version> · <type> · <host> · @<handle>`.
18. Machines with an empty inventory shows `no machines yet` once and offers only `add`.
19. The add-machine form fits in 100x24 with its title visible, and shows `ctrl-c cancel` in its help.
20. The first key pressed after launch is never dropped.

## Edge cases

- Terminal narrower than 60 columns: footer wraps onto two lines, no truncated keys.
- Terminal resized mid-screen: layout reflows on `tea.WindowSizeMsg`, no stale lines.
- Terminal height 10: lists scroll, header and footer stay visible.
- No TTY on stdin or stdout: no TUI, plain flow as today.
- `NO_COLOR` set to an empty string: treated as unset (per no-color.org).
- Check cancelled while in flight: the late result is ignored.
- Two checks in quick succession on the same field: only the latest result is shown.
- Unicode and wide characters in hostname, handle or machine names: widths measured with lipgloss, columns stay aligned.
- Very long machine list (200 entries): scrolls, filter by typing works.
- SIGTERM while a screen is open: terminal restored, exit 143.

## Test list

- unit (teatest) home: `esc` and `q` quit with exit 0.
- unit machines: `esc` and `q` return to home.
- unit each screen: `ctrl-c` gives exit 130 and terminal restore (teatest final output has alt-screen exit).
- unit footer: golden output per screen lists exactly its bindings (home, machines, pick, confirm, review, progress).
- unit `NO_COLOR=1`: golden output of every screen contains no `\x1b[3` or `\x1b[9` sequences.
- unit accessible: `ATHOME_ACCESSIBLE=1` builds the form with `WithAccessible(true)`.
- unit navigation: home to machines and back leaves one frame (teatest final view equals home golden).
- unit init form: shift+tab from group 2 field 1 focuses group 1 last field, value kept.
- unit init form: group headers read `Step 1/5 · Machine` through `Step 5/5 · Extras`.
- unit checks: a stubbed slow check returns after the spinner frame advanced and a key was handled in between.
- unit checks: `esc` during a check cancels; a late result does not change the field.
- unit checks: failed check message text exact; second `enter` accepts.
- unit review: golden output shows labels grouped by step; `e` on `Machine type` reopens group 1 with answers kept.
- unit progress: golden output has `3/12`, `00:07`, `done`, `failed`, `skipped`.
- unit progress: after a failure, any key but `q` keeps the summary; `q` exits.
- unit home: not set up gives default `init` and no `update`; set up gives default `update`.
- unit home: header golden `athome 0.7.0 · personal · LE2318 · @someone`.
- unit machines: empty inventory golden shows `no machines yet` once and only `add`.
- unit add form: renders within 100x24 with title line present and `ctrl-c cancel` in help.
- unit startup: a key sent in the first message is handled (no drop).
- unit resize: `WindowSizeMsg` 50x10 then 120x40 reflows without leftover lines.
- unit unicode: machine name `büro-π` aligns with ASCII names.
- unit list: 200 machines scroll and filter.
- e2e (private tmux socket, temp HOME): launch `athome`, capture-pane shows the home golden; `j enter` opens machines; `esc` returns; `q` exits 0.

## Out of scope

- New features (new screens, new actions).
- Changes to init's questions or defaults.
- Mouse support.
- Theming beyond the shared palette.
