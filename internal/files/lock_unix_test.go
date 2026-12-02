//go:build unix

package files_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// holdLock takes the files lock for d, in the background.
func holdLock(t *testing.T, home string, d time.Duration) {
	t.Helper()
	p := filepath.Join(home, ".local", "state", "athome", "files", "lock")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(d)
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}()
}
