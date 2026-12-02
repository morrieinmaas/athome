package files

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Run is one run's backup folder.
type Run struct {
	home string
	dir  string
}

// NewRun creates ~/.local/state/athome/backup/<UTC timestamp>[-N], or adopts
// $ATHOME_BACKUP_DIR when set.
func NewRun(home string, now func() time.Time) (*Run, error) {
	if dir := os.Getenv(BackupDirEnv); dir != "" {
		return &Run{home, dir}, os.MkdirAll(dir, 0o755)
	}
	base := filepath.Join(home, ".local", "state", "athome", "backup")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	name := now().UTC().Format("20060102T150405Z")
	for n := 0; ; n++ {
		dir := filepath.Join(base, name)
		if n > 0 {
			dir = fmt.Sprintf("%s-%d", dir, n)
		}
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			return &Run{home, dir}, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
	}
}

func (r *Run) Dir() string { return r.dir }

// slot is a free path in the folder for rel.
func (r *Run) slot(path string) (string, error) {
	rel, err := filepath.Rel(r.home, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("backup: %s is outside %s", path, r.home)
	}
	dest := filepath.Join(r.dir, rel)
	for n := 1; ; n++ {
		if _, err := os.Lstat(dest); err != nil {
			break
		}
		dest = fmt.Sprintf("%s.%d", filepath.Join(r.dir, rel), n)
	}
	return dest, os.MkdirAll(filepath.Dir(dest), 0o755)
}

// Backup moves path (under the home) into the run's folder, keeping its
// path relative to $HOME, and returns where it went.
func (r *Run) Backup(path string) (string, error) {
	dest, err := r.slot(path)
	if err != nil {
		return "", err
	}
	return dest, os.Rename(path, dest)
}

// Save puts a copy of data into the folder as path's backup, for a file that
// is edited in place (a symlinked one stays a link).
func (r *Run) Save(path string, data []byte) (string, error) {
	dest, err := r.slot(path)
	if err != nil {
		return "", err
	}
	return dest, os.WriteFile(dest, data, 0o600)
}

// lazyRun creates the run's folder on the first backup, so a run that moves
// nothing leaves no empty folder behind.
type lazyRun struct {
	home string
	now  func() time.Time
	run  *Run
}

func (l *lazyRun) get() (*Run, error) {
	if l.run == nil {
		r, err := NewRun(l.home, l.now)
		if err != nil {
			return nil, err
		}
		l.run = r
	}
	return l.run, nil
}

func (l *lazyRun) Backup(path string) (string, error) {
	r, err := l.get()
	if err != nil {
		return "", err
	}
	return r.Backup(path)
}

func (l *lazyRun) Save(path string, data []byte) (string, error) {
	r, err := l.get()
	if err != nil {
		return "", err
	}
	return r.Save(path, data)
}
