// Package tui holds the bubbletea screens: the init form, the progress view
// and the home screen.
package tui

import (
	"context"
	"errors"

	"github.com/charmbracelet/huh"
)

// ErrQuit is returned when ctrl-c or a signal ends the form; ErrDiscarded when
// the user discards the answers on the review screen.
var (
	ErrQuit      = errors.New("form quit")
	ErrDiscarded = errors.New("answers discarded")
)

// Seed is what the form starts from. Values holds the prefilled answers keyed
// as chezmoi's [data]; Locked fields are shown but not editable and keep their value.
// KeyExists is whether an ssh key exists for the machine; the key is named from
// chezmoi's hostname, never from the form's hostname answer.
type Seed struct {
	Values      map[string]string
	Locked      map[string]bool
	KeyExists   bool
	CheckURL    func(context.Context, string) error
	CheckHandle func(context.Context, string) error
}

// formState holds every answer as a string; huh fields bind to its pointers.
type formState struct {
	seed      Seed
	v         map[string]*string
	ssh       string // the ssh key choice: use|generate|reupload, or generate|skip
	sshHasKey bool   // whether a key exists; fixed by the seed
	// lineChecks runs the network checks inside the validators (line prompts).
	lineChecks bool
	// back is true while the user steps back with shift+tab: huh validates a
	// field when it loses focus, and a half-filled field must not pin the user to it.
	back bool
}

var formKeys = []string{
	"machineType", "hostname", "githubHandle", "githubId",
	"personalName", "workEmail", "workName", "sidebizEmail", "sidebizName",
	"bitwardenUrl", "useBitwarden", "bwBackupSshKey", "uploadSshKeys", "restoreSecrets",
	"meshProvider", "nordvpnCountry", "netbirdManagementUrl",
	"includeAgents", "agentsRepo", "lifecycleRepo", "extraPackages",
	"slackDefaultWorkspace", "slackTeamId", "matterhornHost", "matterhornUser",
}

var formDefaults = map[string]string{
	"machineType": "personal", "meshProvider": "meshnet", "includeAgents": "true",
	"useBitwarden": "true", "bwBackupSshKey": "true", "uploadSshKeys": "true", "restoreSecrets": "true",
}

func newFormState(seed Seed) *formState {
	s := &formState{seed: seed, v: map[string]*string{}}
	for _, k := range formKeys {
		val := seed.Values[k]
		if val == "" {
			val = formDefaults[k]
		}
		s.v[k] = &val
	}
	s.sshHasKey = seed.KeyExists
	s.ssh = s.sshDefault()
	return s
}

func (s *formState) sshDefault() string {
	switch {
	case s.sshHasKey:
		if a := s.seed.Values["sshKeyAction"]; a != "" {
			return a
		}
		return "use"
	case s.seed.Values["generateSshKey"] == "false":
		return "skip"
	}
	return "generate"
}

// answers maps the state to the Data keys the steps read.
func (s *formState) answers() map[string]string {
	out := map[string]string{}
	for k, p := range s.v {
		out[k] = *p
	}
	if *s.v["useBitwarden"] == "false" { // the questions for these are hidden
		delete(out, "bitwardenUrl") // not asked, so not answered: a stored URL is kept
		out["restoreSecrets"] = "false"
	}
	if !s.generatesKey() || *s.v["useBitwarden"] == "false" { // the question is hidden
		delete(out, "bwBackupSshKey")
	}
	if s.sshHasKey {
		out["sshKeyAction"] = s.ssh
		if s.ssh == "reupload" { // the upload question is hidden: reupload means upload
			out["uploadSshKeys"] = "true"
		}
	} else if s.ssh == "skip" {
		out["generateSshKey"] = "false"
	} else {
		out["generateSshKey"] = "true"
	}
	// A seeded id belongs to the seeded handle; a changed handle must not keep it.
	if *s.v["githubHandle"] != s.seed.Values["githubHandle"] {
		out["githubId"] = ""
	}
	// Locked fields come back exactly as seeded.
	for k, locked := range s.seed.Locked {
		if !locked {
			continue
		}
		if val, ok := s.seed.Values[k]; ok {
			out[k] = val
		}
	}
	// The hidden mesh fields are blank, locked or not.
	switch *s.v["meshProvider"] {
	case "none":
		out["nordvpnCountry"], out["netbirdManagementUrl"] = "", ""
	case "meshnet":
		out["netbirdManagementUrl"] = ""
	case "netbird":
		out["nordvpnCountry"] = ""
	}
	return out
}

// generatesKey reports whether the answered ssh choice makes a new key.
func (s *formState) generatesKey() bool {
	if s.sshHasKey {
		return s.ssh == "generate"
	}
	return s.ssh != "skip"
}

func (s *formState) locked(k string) bool { return s.seed.Locked[k] }

func (s *formState) lockedKey(k string) bool {
	if k == "sshKey" {
		if s.sshHasKey {
			return s.locked("sshKeyAction")
		}
		return s.locked("generateSshKey")
	}
	return s.locked(k)
}

func (s *formState) input(k, title, desc string, validate func(string) error) huh.Field {
	if s.locked(k) {
		return lockedNote(title, s.seed.Values[k])
	}
	in := huh.NewInput().Key(k).Title(title).Description(desc).Value(s.v[k])
	if validate != nil {
		in = in.Validate(func(v string) error {
			if s.back {
				return nil
			}
			return validate(v)
		})
	}
	return in
}

func (s *formState) choice(k, title string, ptr *string, opts ...string) huh.Field {
	if s.lockedKey(k) {
		return lockedNote(title, *ptr)
	}
	return huh.NewSelect[string]().Key(k).Title(title).Options(huh.NewOptions(opts...)...).Value(ptr)
}

func lockedNote(title, value string) huh.Field {
	if value == "" {
		value = "(empty)"
	}
	return huh.NewNote().Title(title).Description(value + "  (set by flag or env, read-only)")
}

func (s *formState) yesNo(k, title string) huh.Field {
	if s.locked(k) {
		return lockedNote(title, *s.v[k])
	}
	return huh.NewSelect[string]().Key(k).Title(title).Options(
		huh.NewOption("yes", "true"), huh.NewOption("no", "false")).Value(s.v[k])
}
