package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ErrLockTimeout is returned when another run holds the lock for LockWait.
var ErrLockTimeout = errors.New("another athome files run holds the lock")

// writeAtomic writes a temp file next to path, then renames it over path.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".athome-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// userFile is a config file the user owns, read through any symlink.
type userFile struct {
	path    string // resolved: the symlink target when ~/rel is a link
	data    []byte
	existed bool
	mode    os.FileMode
}

// createMode is 0600 under ~/.ssh and ~/.aws, else 0644.
func createMode(rel string) os.FileMode {
	if strings.HasPrefix(rel, ".ssh/") || strings.HasPrefix(rel, ".aws/") {
		return 0o600
	}
	return 0o644
}

func readUser(home, rel string) (userFile, error) {
	p := filepath.Join(home, rel)
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if p, err = filepath.EvalSymlinks(p); err != nil {
			return userFile{}, err
		}
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return userFile{path: p, mode: createMode(rel)}, nil
	}
	if err != nil {
		return userFile{}, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return userFile{}, err
	}
	return userFile{path: p, data: b, existed: true, mode: fi.Mode().Perm()}, nil
}

func (u userFile) write(data string) error {
	if !u.existed && strings.Contains(u.path, string(filepath.Separator)+".ssh"+string(filepath.Separator)) {
		if err := os.MkdirAll(filepath.Dir(u.path), 0o700); err != nil {
			return err
		}
	}
	return writeAtomic(u.path, []byte(data), u.mode)
}
