package files

import (
	"os"
	"path/filepath"
	"time"
)

const defaultLockWait = 10 * time.Second

// session is one locked run over the state file.
type session struct {
	home    string
	st      State
	reports []string
	backup  func(path string) (string, error)
	save    func(path string, data []byte) (string, error)
}

func (s *session) report(r string) { s.reports = append(s.reports, r) }

// withState runs fn under the files lock on the loaded state, then saves the
// state with this step's reports replacing its previous ones.
// backup moves a path into the run's folder; nil makes a folder of its own.
func withState(home string, now func() time.Time, wait time.Duration, source string, backup func(string) (string, error), fn func(*session) error) error {
	if wait == 0 {
		wait = defaultLockWait
	}
	unlock, err := lock(home, wait)
	if err != nil {
		return err
	}
	defer unlock()
	st, corrupt, err := readState(home)
	if err != nil {
		return err
	}
	lr := NewLazyRun(home, now)
	if backup == nil {
		backup = lr.Backup
	}
	s := &session{home: home, st: st, backup: backup, save: lr.Save}
	if corrupt {
		if _, err := s.backup(statePath(home)); err != nil {
			return err
		}
		s.report(reportReset)
	}
	if err := fn(s); err != nil {
		return err
	}
	s.st.setReports(source, s.reports)
	return saveState(home, s.st)
}

// moveAway backs up path when it exists.
func (s *session) moveAway(path string) error {
	if _, err := os.Lstat(path); err != nil {
		return nil
	}
	_, err := s.backup(path)
	return err
}

func (s *session) abs(rel string) string { return filepath.Join(s.home, rel) }
