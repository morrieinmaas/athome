// Package files owns every edit athome makes to a file the user owns: one
// marked include line, marked gitconfig blocks, add-only keys in ~/.aws/config,
// or a tracked key merge into the config of a tool with no include. Anything it
// must move goes to the run's backup folder.
package files

import (
	"context"
	"io"
	"time"
)

// BackupDirEnv names the run's backup folder; NewRun adopts it when set.
const BackupDirEnv = "ATHOME_BACKUP_DIR"

// Env is one `athome files sync` run.
type Env struct {
	Home          string
	Now           func() time.Time                            // nil means time.Now
	Interactive   bool                                        // false: never prompt
	Yes           bool                                        // answer prompts with their default; never overrides "declined"
	ReaddIncludes bool                                        // --readd-includes
	Stdin         io.Reader                                   // prompt answers
	Stdout        io.Writer                                   // prompts
	LockWait      time.Duration                               // 0 means 10s
	MigrateInput  func(context.Context) (MigrateInput, error) // what files-migrate needs; Sync runs it first on an install that has not migrated
}

func (e Env) now() func() time.Time {
	if e.Now == nil {
		return time.Now
	}
	return e.Now
}
