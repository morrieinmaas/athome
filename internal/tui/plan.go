package tui

import (
	"context"
	"fmt"

	"github.com/charmbracelet/huh"
)

// The five steps of the init form; every group belongs to one.
var stepNames = [...]string{"Machine", "Identity", "Keys and secrets", "Network", "Extras"}

// group is one page of the init form and the step it belongs to (0 based).
type group struct {
	step   int
	fields []huh.Field
	hide   func() bool // nil: always shown
}

func (g group) hidden() bool { return g.hide != nil && g.hide() }

// plan lists the groups of the whole form in order. Fields read their values
// when they are shown, so one plan serves the whole run.
func (s *formState) plan(ctx context.Context) []group {
	sshOpts := []string{"generate", "skip"}
	sshTitle := "No ssh key yet: create one?"
	if s.sshHasKey {
		sshOpts = []string{"use", "generate", "reupload"}
		sshTitle = "An ssh key exists"
	}
	meshIsNot := func(m string) func() bool { return func() bool { return *s.v["meshProvider"] != m } }
	noBitwarden := func() bool { return *s.v["useBitwarden"] == "false" }
	return withoutLockedPages([]group{
		{step: 0, fields: []huh.Field{
			s.choice("machineType", "Machine type", s.v["machineType"], "personal", "work"),
			s.input("hostname", "Hostname", "empty = this machine's name", validHostname),
		}},
		{step: 1, fields: []huh.Field{
			s.input("githubHandle", "GitHub username", "e.g. octocat", s.checked(validHandle, s.seed.CheckHandle, ctx)),
			s.input("personalName", "Personal git name", "empty = your GitHub username", nil),
			s.input("workEmail", "Work git email", "empty = personal everywhere", validOptionalEmail),
			s.input("workName", "Work git name", "empty = personal name", nil),
			s.input("sidebizEmail", "Side-business git email", "empty = personal everywhere", validOptionalEmail),
			s.input("sidebizName", "Side-business git name", "empty = personal name", nil),
		}},
		{step: 2, fields: []huh.Field{
			s.yesNo("useBitwarden", "Use Bitwarden (rbw) for secrets sync?"),
			s.choice("sshKey", sshTitle, &s.ssh, sshOpts...),
		}},
		{step: 2, fields: []huh.Field{s.yesNo("uploadSshKeys", "Upload keys to GitHub?")},
			hide: func() bool { return s.sshHasKey && s.ssh == "reupload" }},
		{step: 2, fields: []huh.Field{
			s.input("bitwardenUrl", "Bitwarden server URL", "empty = US cloud; EU = https://vault.bitwarden.eu; or your Vaultwarden URL", s.checked(validBitwardenURL, s.seed.CheckURL, ctx)),
			s.yesNo("restoreSecrets", "Restore secrets from Bitwarden?"),
		}, hide: noBitwarden},
		{step: 2, fields: []huh.Field{s.yesNo("bwBackupSshKey", "Store the ssh key in Bitwarden?")},
			hide: func() bool { return noBitwarden() || !s.generatesKey() }},
		{step: 3, fields: []huh.Field{s.choice("meshProvider", "Mesh VPN", s.v["meshProvider"], "meshnet", "netbird", "none")}},
		{step: 3, fields: []huh.Field{s.input("nordvpnCountry", "NordVPN country", "empty = NordVPN picks", nil)}, hide: meshIsNot("meshnet")},
		{step: 3, fields: []huh.Field{s.input("netbirdManagementUrl", "NetBird management URL", "empty = NetBird Cloud", nil)}, hide: meshIsNot("netbird")},
		{step: 4, fields: []huh.Field{
			s.yesNo("includeAgents", "Set up agent skills?"),
			s.input("agentsRepo", "Agents repo (owner/repo)", "empty = none", nil),
			s.input("extraPackages", "Extra packages", "space-separated", nil),
			s.input("slackDefaultWorkspace", "Slack workspace slug", "empty = none", nil),
			s.input("slackTeamId", "Slack team id", "e.g. T0XXXXXXX", nil),
			s.input("matterhornHost", "Matterhorn host", "no https://, empty = none", nil),
			s.input("matterhornUser", "Matterhorn login", "empty = none", nil),
		}},
	})
}

// withoutLockedPages drops the groups that hold nothing but several read-only
// notes. huh skips such a group by itself, but when it sets the form up it does
// so for every group at once, which would move the form ahead before the first key.
func withoutLockedPages(plan []group) []group {
	var out []group
	for _, g := range plan {
		if len(g.fields) > 1 && allNotes(g.fields) {
			continue
		}
		out = append(out, g)
	}
	return out
}

func allNotes(fields []huh.Field) bool {
	for _, f := range fields {
		if _, ok := f.(*huh.Note); !ok {
			return false
		}
	}
	return true
}

// checked is a field's validator; on the line prompts it runs the network check
// too, since there is no spinner to run it behind.
func (s *formState) checked(base func(string) error, check func(context.Context, string) error, ctx context.Context) func(string) error {
	if !s.lineChecks {
		return base
	}
	return withCheck(base, check, ctx)
}

// huhGroup is g as a huh group titled with its step.
func (g group) huhGroup() *huh.Group {
	hg := huh.NewGroup(g.fields...).Title(fmt.Sprintf("Step %d/%d · %s", g.step+1, len(stepNames), stepNames[g.step]))
	if g.hide != nil {
		hg = hg.WithHideFunc(g.hide)
	}
	return hg
}

// buildForm is the whole init form: every group of the five steps.
func (s *formState) buildForm(ctx context.Context) *huh.Form { return formOf(s.plan(ctx)) }

func formOf(plan []group) *huh.Form {
	groups := make([]*huh.Group, len(plan))
	for i, g := range plan {
		groups[i] = g.huhGroup()
	}
	return huh.NewForm(groups...)
}
