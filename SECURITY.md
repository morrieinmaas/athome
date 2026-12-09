# Security

## Reporting a vulnerability

Please report suspected vulnerabilities through
[GitHub's private vulnerability reporting](https://github.com/morrieinmaas/athome/security/advisories/new)
rather than a public issue, so a fix can land before the details are public.

This is a personal dotfiles repository maintained in spare time. There is no SLA. Expect a
best-effort response, and assume nothing about timelines.

## What this repository actually does to a machine

Read this before running `scripts/bootstrap.sh`. It is not a library you import; it is a
script that configures a whole workstation, and it does several things that deserve informed
consent.

- **It runs with `sudo`.** Package installation, display-manager setup and a few system files
  need root. Read `scripts/bootstrap.sh` and `home/.chezmoiscripts/` before running them, the
  same way you would with any provisioning script.
- **It generates SSH keys and uploads the public halves to your GitHub account.** It needs
  `gh` authenticated as you.
- **It installs software from third-party sources**: Homebrew/nanobrew formulae and casks, the
  Arch User Repository, Fedora COPRs, the mise tool registry, and Hugging Face for model
  weights if you enable the optional pieces. Each is a supply-chain trust decision you are
  making, not one this repo can make for you.

## What athome sends over the network

athome has no telemetry, analytics, update ping or account. Every outbound connection its
scripts and CLI make, by trigger:

- **Install (`scripts/bootstrap.sh`, first `chezmoi apply`)**
  - `mise.run` (the mise installer) and the mise tool registry
    (`scripts/install-mise.sh`, `run_after_06-setup-mise.sh`);
  - GitHub releases for the `athome` binary, checked against `checksums.txt`
    (`scripts/bootstrap.sh`, `run_14-install-athome.sh.tmpl`), and for grofe, checked against its
    `.sha256` (`run_onchange_17-install-grofe.sh.tmpl`);
  - `github.com/morrieinmaas/canopy` by git (`run_onchange_18-install-canopy.sh.tmpl`) and your
    agents repo by git or `gh` (`run_before_20-agent-skills.sh.tmpl`);
  - the package managers: nanobrew (`nanobrew.trilok.ai`), pacman, the AUR (`yay`), dnf with COPR and
    RPM Fusion, and for NordVPN `repo.nordvpn.com` and `downloads.nordcdn.com`
    (`run_once_before_01`, `run_onchange_02`, `run_once_08`);
  - `uv python install` (`run_once_13-seed-uv-pythons.sh`) and, on Linux with Zen, the four
    browser add-ons from `addons.mozilla.org` (`run_once_after_20-setup-zen.sh.tmpl`).
- **Keys (`athome init`)**: the public SSH keys are uploaded to your GitHub account with `gh`
  (`internal/steps/github.go`).
- **Update (`athome update`, `athome status`)**: `git fetch` and `git ls-remote --tags` against the
  athome repository's `origin`, and the `athome` release download (`internal/cli/update.go`,
  `internal/status/status.go`, `internal/selfupdate/selfupdate.go`). The TUI may ask
  `api.github.com` (`internal/cli/tui.go`).
- **Machine add and sync**: `ssh` to the box you name, and from the box `git` to GitHub and the same
  installers as above (`internal/machines`).
- **Secrets**: `rbw` talks to your Bitwarden server (`vault.bitwarden.eu` by default,
  `bw-setup`), `gh` reads and clones your secrets repository (`internal/secrets`), and
  `nord-wg-config` calls `api.nordvpn.com` when you run it.

Tools athome installs (grofe, your agents, the package managers) follow their own privacy
policies.

## Deliberate trade-offs you inherit by forking

These are choices, not oversights. They are reasonable for a single-user laptop and may not be
reasonable for you.

- **SSH keys are generated without a passphrase** (`ssh-keygen -N ""`). They are pinned
  per-host with `IdentityFile` + `IdentitiesOnly`, so no agent is needed and commit signing
  works unattended. The cost is that anyone who can read the key file can use it. If your
  threat model includes local attackers or shared machines, add a passphrase and reintroduce
  an agent.
- **The package prefix is chown'd to your user** (`/opt/nanobrew` on macOS). This is how
  Homebrew-style prefixes normally work, and it means anything running as root out of that
  prefix executes user-writable code. The optional NordVPN `nord0` daemon does exactly that,
  and its own comments state the trade-off; its launchd entry point is kept root-owned in
  `/usr/local/libexec` to narrow the surface.
- **Secrets have two models**, documented in [docs/secrets.md](docs/secrets.md). The default
  keeps a plaintext `~/.secrets/<repo>/.env` at mode 600 so it works offline; the alternative
  pulls from Bitwarden at runtime and writes nothing to disk. Pick deliberately.
- **`~/.secrets/` is never chezmoi-managed.** Nothing in this repo will commit it. That
  separation is the reason the dotfiles can manage `~/.config/*` freely.

## What is checked automatically

- **gitleaks** runs in CI and as a global pre-commit hook, with the default rule set plus
  extra rules for age, OpenPGP and OpenSSH private-key material. The allowlist is limited to
  literal placeholder strings.
- **shellcheck** and **shfmt** run in CI over every tracked shell script.
- An **end-to-end bootstrap** runs in Arch and Fedora containers on every pull request and every push to main.

None of that proves the repo is safe to run on your machine. It proves it is internally
consistent. Read the scripts.
