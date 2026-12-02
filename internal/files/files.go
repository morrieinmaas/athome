// Package files owns every edit athome makes to a file the user owns.
//
// This is the A1 test scaffold: signatures only, no behaviour. Each function
// returns ErrNotImplemented so the tests fail on missing behaviour.
package files

import (
	"context"
	"errors"
	"io"
	"time"
)

var ErrNotImplemented = errors.New("files: not implemented")

// ErrLockTimeout is returned by Sync when another run holds the lock for LockWait.
var ErrLockTimeout = errors.New("another athome files run holds the lock")

// BackupDirEnv names the run's backup folder; NewRun adopts it when set.
const BackupDirEnv = "ATHOME_BACKUP_DIR"

// Env is one `athome files sync` run.
type Env struct {
	Home          string
	Now           func() time.Time // nil means time.Now
	Interactive   bool             // false: never prompt
	Yes           bool             // answer prompts with their default; never overrides "declined"
	ReaddIncludes bool             // --readd-includes
	Stdin         io.Reader        // prompt answers
	Stdout        io.Writer        // prompts
	LockWait      time.Duration    // 0 means 10s
}

// State is ~/.local/state/athome/files/state.json.
type State struct {
	Version int               `json:"version"`
	Targets map[string]Target `json:"targets"`
	Reports []string          `json:"reports"`
}

// Target is the state of one user file, keyed by its path relative to $HOME.
type Target struct {
	Include   string            `json:"include,omitempty"` // never, added, declined or legacy
	Created   bool              `json:"created"`
	UserAdded bool              `json:"userAdded,omitempty"`
	IncludeIf map[string]string `json:"includeIf,omitempty"`
	Added     []string          `json:"added,omitempty"`
}

// Sync brings every user file in line with the spec and records the result in
// the state file; its reports replace the previous run's.
func Sync(ctx context.Context, env Env) error { return ErrNotImplemented }

// LoadState reads the state file. A missing file is an empty state.
func LoadState(home string) (State, error) { return State{}, ErrNotImplemented }

// Run is one run's backup folder.
type Run struct{}

// NewRun creates ~/.local/state/athome/backup/<UTC timestamp>[-N], or adopts
// $ATHOME_BACKUP_DIR when set.
func NewRun(home string, now func() time.Time) (*Run, error) { return nil, ErrNotImplemented }

func (r *Run) Dir() string { return "" }

// Backup moves path (under the home) into the run's folder, keeping its
// path relative to $HOME, and returns where it went.
func (r *Run) Backup(path string) (string, error) { return "", ErrNotImplemented }
