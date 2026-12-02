//go:build unix

package files

import (
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lock takes the files lock, waiting up to wait, and returns its release.
func lock(home string, wait time.Duration) (func(), error) {
	p := filepath.Join(home, ".local", "state", "athome", "files", "lock")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
		}
		if err != syscall.EWOULDBLOCK || time.Now().After(deadline) {
			f.Close()
			if err == syscall.EWOULDBLOCK {
				return nil, ErrLockTimeout
			}
			return nil, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}
