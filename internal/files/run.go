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

const backupName = "20060102T150405Z"

func backupBase(home string) string {
	return filepath.Join(home, ".local", "state", "athome", "backup")
}

// candidate is the n-th folder name for a timestamp: name, name-1, name-2, ...
func candidate(base, name string, n int) string {
	if n == 0 {
		return filepath.Join(base, name)
	}
	return fmt.Sprintf("%s-%d", filepath.Join(base, name), n)
}

// ReserveDir is the folder a run's backups go to, without creating it:
// $ATHOME_BACKUP_DIR when set, else the first free timestamp name. Export it
// before any script runs; the folder appears with the first backup.
func ReserveDir(home string, now func() time.Time) string {
	if dir := os.Getenv(BackupDirEnv); dir != "" {
		return dir
	}
	name := now().UTC().Format(backupName)
	for n := 0; ; n++ {
		if _, err := os.Lstat(candidate(backupBase(home), name, n)); err != nil {
			return candidate(backupBase(home), name, n)
		}
	}
}

// NewRun creates ~/.local/state/athome/backup/<UTC timestamp>[-N], or adopts
// $ATHOME_BACKUP_DIR when set.
func NewRun(home string, now func() time.Time) (*Run, error) {
	if dir := os.Getenv(BackupDirEnv); dir != "" {
		return &Run{home, dir}, os.MkdirAll(dir, 0o755)
	}
	if err := os.MkdirAll(backupBase(home), 0o755); err != nil {
		return nil, err
	}
	name := now().UTC().Format(backupName)
	for n := 0; ; n++ {
		dir := candidate(backupBase(home), name, n)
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

// LazyRun makes the run's folder on the first backup, so a run that moves
// nothing leaves no empty folder behind.
type LazyRun struct {
	home string
	now  func() time.Time
	run  *Run
}

func NewLazyRun(home string, now func() time.Time) *LazyRun { return &LazyRun{home: home, now: now} }

func (l *LazyRun) get() (*Run, error) {
	if l.run == nil {
		r, err := NewRun(l.home, l.now)
		if err != nil {
			return nil, err
		}
		l.run = r
	}
	return l.run, nil
}

// Backup moves path into the run's folder.
func (l *LazyRun) Backup(path string) (string, error) {
	r, err := l.get()
	if err != nil {
		return "", err
	}
	return r.Backup(path)
}

// Save puts a copy of data into the folder as path's backup.
func (l *LazyRun) Save(path string, data []byte) (string, error) {
	r, err := l.get()
	if err != nil {
		return "", err
	}
	return r.Save(path, data)
}
