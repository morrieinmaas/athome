//go:build unix

package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func put(t *testing.T, home, rel, content string) {
	t.Helper()
	p := filepath.Join(home, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A lock held past the 10s wait makes the sync exit 75.
func TestFilesSyncLockTimeout(t *testing.T) {
	home := sandbox(t)
	put(t, home, ".local/state/athome/files/state.json", `{"version": 1, "migrated": true, "targets": {}}`) // nothing to migrate: the sync goes straight to the lock
	lock := filepath.Join(home, ".local", "state", "athome", "files", "lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	done := make(chan struct{})
	var code int
	var errOut string
	go func() {
		code, _, errOut = runMain("files", "sync", "--non-interactive")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(11 * time.Second):
		t.Fatal("sync did not give up on the lock within 11s")
	}
	if code != 75 {
		t.Errorf("exit = %d, want 75 (stderr %q)", code, errOut)
	}
	if !strings.Contains(errOut, "another athome files run holds the lock") {
		t.Errorf("stderr = %q", errOut)
	}
	if d := time.Since(start); d < 9*time.Second {
		t.Errorf("gave up after %v, want it to wait about 10s", d)
	}
}

// With a pipe on stdin the sync never prompts: a removed include is reported, not asked.
func TestFilesSyncNoTTY(t *testing.T) {
	home := sandbox(t)
	put(t, home, ".local/state/athome/files/state.json", `{"version": 1, "migrated": true, "targets": {".zshrc": {"include": "added"}}}`)
	put(t, home, ".zshrc", "x\n")

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("y\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old; r.Close() })

	code, out, errOut := runMain("files", "sync")
	if code != 0 {
		t.Fatalf("exit = %d, stdout %q stderr %q", code, out, errOut)
	}
	if strings.Contains(out+errOut, "Add it back") {
		t.Errorf("sync prompted without a TTY: %q %q", out, errOut)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".zshrc")); string(b) != "x\n" {
		t.Errorf(".zshrc = %q, want it unchanged", b)
	}
}

func TestUsageListsFiles(t *testing.T) {
	code, out, _ := runMain("help")
	if code != 0 || !strings.Contains(out, "\n  files ") {
		t.Errorf("exit %d, usage %q does not list the files command", code, out)
	}
}
