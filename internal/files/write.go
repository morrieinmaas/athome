package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/morrieinmaas/athome/internal/atomicfile"
)

// ErrLockTimeout is returned when another run holds the lock for LockWait.
var ErrLockTimeout = errors.New("another athome files run holds the lock")

// errDangling is a user file that is a symlink to nothing.
var errDangling = errors.New("symlink target missing")

// userFile is a config file the user owns, read through any symlink.
type userFile struct {
	path    string // resolved: the symlink target when ~/rel is a link
	data    []byte
	existed bool
	mode    os.FileMode
	dirMode os.FileMode
}

// private is true under ~/.ssh and ~/.aws, whose files and dirs are 0600 and 0700.
func private(rel string) bool {
	return strings.HasPrefix(rel, ".ssh/") || strings.HasPrefix(rel, ".aws/")
}

func readUser(home, rel string) (userFile, error) {
	uf := userFile{path: filepath.Join(home, rel), mode: 0o644, dirMode: 0o755}
	if private(rel) {
		uf.mode, uf.dirMode = 0o600, 0o700
	}
	if fi, err := os.Lstat(uf.path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if uf.path, err = filepath.EvalSymlinks(uf.path); err != nil {
			return userFile{}, errDangling
		}
	}
	b, err := os.ReadFile(uf.path)
	if errors.Is(err, os.ErrNotExist) {
		return uf, nil
	}
	if err != nil {
		return userFile{}, err
	}
	fi, err := os.Stat(uf.path)
	if err != nil {
		return userFile{}, err
	}
	uf.data, uf.existed, uf.mode = b, true, fi.Mode().Perm()
	return uf, nil
}

func (u userFile) write(data string) error {
	return atomicfile.Write(u.path, []byte(data), u.mode, u.dirMode)
}
