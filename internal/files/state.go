package files

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/morrieinmaas/athome/internal/atomicfile"
	"os"
	"path/filepath"
	"slices"
)

const (
	sourceSync    = "sync"
	sourceMigrate = "migrate"
	reportReset   = "files state was unreadable and was reset"
)

// State is ~/.local/state/athome/files/state.json. Reports is what status
// prints: the migrate step's reports, then the sync step's. Each step replaces
// only its own entries, kept by source in Sources.
type State struct {
	Version  int                 `json:"version"`
	Targets  map[string]Target   `json:"targets"`
	Reports  []string            `json:"reports"`
	Sources  map[string][]string `json:"sources,omitempty"`
	Migrated bool                `json:"migrated,omitempty"` // files-migrate has run on this install; a teardown keeps it
	Seeded   []string            `json:"seeded,omitempty"`   // merge targets files-migrate has seeded; a teardown keeps it, so a target is seeded once per install
}

// Target is the state of one user file, keyed by its path relative to $HOME.
type Target struct {
	Include   string              `json:"include,omitempty"` // never, added, declined or legacy
	Created   bool                `json:"created"`
	UserAdded bool                `json:"userAdded,omitempty"`
	IncludeIf map[string]string   `json:"includeIf,omitempty"`
	Added     []string            `json:"added,omitempty"`
	Sections  []string            `json:"addedSections,omitempty"` // aws sections athome added whole
	Keys      map[string]any      `json:"keys,omitempty"`          // merge target: pointer -> the value athome last wrote
	Replace   string              `json:"replace,omitempty"`       // merge target untouched since athome wrote it: the sha256 of those bytes; the next sync writes the fragment whole while the file still has them
	Kept      []string            `json:"kept,omitempty"`          // merge target: keys adoption left the user's, reported until the fragment drops them
	Adopt     bool                `json:"adopt,omitempty"`         // merge target edited before A2: seed Keys at the next sync
	Backed    bool                `json:"backedUp,omitempty"`      // merge target: the original is in a backup folder
	Lines     map[string][]string `json:"lines,omitempty"`         // merge target: the exact lines athome wrote, by pointer
}

func statePath(home string) string {
	return filepath.Join(home, ".local", "state", "athome", "files", "state.json")
}

func emptyState() State { return State{Version: 1, Targets: map[string]Target{}} }

// LoadState reads the state file. A missing or corrupt file is an empty state.
func LoadState(home string) (State, error) {
	st, _, err := readState(home)
	return st, err
}

// readState also reports whether the file was corrupt.
func readState(home string) (st State, corrupt bool, err error) {
	b, err := os.ReadFile(statePath(home))
	if errors.Is(err, os.ErrNotExist) {
		return emptyState(), false, nil
	}
	if err != nil {
		return State{}, false, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber() // recorded values keep their digits
	if dec.Decode(&st) != nil || dec.More() {
		return emptyState(), true, nil
	}
	if st.Targets == nil {
		st.Targets = map[string]Target{}
	}
	return st, false, nil
}

func saveState(home string, st State) error {
	st.Version = 1
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(statePath(home), append(b, '\n'), 0o644, 0o755)
}

// markSeeded records that athome has dealt with a merge target; it is true the
// first time. Only a target not yet marked may be seeded or adopted.
func (s *State) markSeeded(rel string) bool {
	if slices.Contains(s.Seeded, rel) {
		return false
	}
	s.Seeded = append(s.Seeded, rel)
	return true
}

// setReports replaces the reports one step wrote and rebuilds the flat list.
func (s *State) setReports(source string, reports []string) {
	if s.Sources == nil {
		s.Sources = map[string][]string{}
	}
	s.Sources[source] = reports
	s.Reports = nil
	for _, src := range []string{sourceMigrate, sourceSync} {
		s.Reports = append(s.Reports, s.Sources[src]...)
	}
}

// clone deep-copies the targets, so a dry run leaves the real state alone.
func (s State) clone() State {
	c := s
	c.Seeded = slices.Clone(s.Seeded)
	c.Targets = make(map[string]Target, len(s.Targets))
	for k, t := range s.Targets {
		in := make(map[string]string, len(t.IncludeIf))
		for scope, v := range t.IncludeIf {
			in[scope] = v
		}
		t.IncludeIf = in
		if len(in) == 0 {
			t.IncludeIf = nil
		}
		c.Targets[k] = t
	}
	return c
}
