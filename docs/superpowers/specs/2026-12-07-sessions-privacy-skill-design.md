# Sessions on a box, privacy line, grofe agent skill

## Goal

- athome explains in one place how sessions run and are reached on each kind of machine, says plainly what it sends over the network, and installs grofe's agent skill so coding agents can drive panes.

## Decisions

- Docs plus one provisioning step; no new daemon or service.
- The sessions doc is a section of docs/remote-machines.md ("Sessions on a box"), not a new file, so remote setup stays one page.
- The skill install calls `grofe agent setup --skill claude` and `--skill codex` (grofe spec 2026-12-07-run-wait-skill). That command writes only grofe-managed files, which keeps athome's rule that provisioning never overrides user configs.
- The skill step waits for the grofe release that ships `--skill`; athome pins that version in `home/.chezmoidata/pins.toml`.

## Acceptance criteria

- docs/remote-machines.md gains "Sessions on a box" covering, one short paragraph each:
  - where the grofe server runs on the laptop and on a box (one per user, started on demand, socket path);
  - how to reach a box's sessions (`grofe -r <box>` over the ssh config athome writes, and `mux`/`cockpit` if they wrap it);
  - what survives a box reboot (layout, folders, agent conversations with hooks set up) and what does not;
  - that nobody else on the box can see your sessions, because the server runs as your user with a private socket.
- Every claim in that section matches the current grofe and athome code; the PR body lists the file:line evidence for each.
- README's "What you get" gains one bullet: nothing in athome phones home; network use is limited to the installers, package managers, GitHub (keys) and Bitwarden (secrets), each listed in SECURITY.md.
- SECURITY.md lists every outbound connection athome's scripts make, grouped by trigger (install, update, machine add, secrets).
- A new chezmoi run_onchange script installs the grofe skill for claude and codex when grofe is on PATH and its version supports `--skill`; otherwise it adds a followup line and exits 0.
- The script reruns only when the pinned grofe version changes (hash of the pin in the script body).
- Running it on a machine with a user-written `~/.claude/skills/grofe/SKILL.md` leaves that file untouched, and the followup says so.
- `athome doctor` (or status) shows whether the skill is installed, using `grofe agent setup --status`.

## Edge cases

- grofe missing (fresh machine before mise ran): script skips with a followup.
- grofe older than the pin: skip with a followup naming both versions.
- Codex not installed: codex skill still written to its path (harmless), or skipped if grofe reports `agent not found`; whichever grofe does, the script exits 0.
- ATHOME_CI set: the skill script runs against a temp HOME, as the other scripts' tests do.
- macOS, Arch and Fedora all covered.

## Test list

- bats `skill_script_installs` (test/templates.bats table): stub grofe that records argv; script calls `agent setup --skill claude` and `--skill codex`.
- bats `skill_script_grofe_missing`: no grofe on PATH, exit 0, followup written.
- bats `skill_script_old_grofe`: stub reports old version, exit 0, followup names versions.
- bats `skill_script_rerun_on_pin_change`: rendered script content changes when the pin changes.
- bats `docs_links`: remote-machines.md, README, SECURITY.md links resolve.
- manual `sessions_section_evidence`: each sentence in "Sessions on a box" has a file:line in the PR body.

## Out of scope

- Shared or multi-user grofe servers on a box.
- Tailscale or any network listener for grofe.
- Changing how `machine add` provisions boxes.
