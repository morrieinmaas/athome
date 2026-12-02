package files_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/morrieinmaas/athome/internal/files"
)

type filesEnv = files.Env

func TestStateMissing(t *testing.T) {
	f := newFx(t)
	st, err := files.LoadState(f.home)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Targets) != 0 || len(st.Reports) != 0 {
		t.Errorf("state = %+v, want empty", st)
	}
	f.write(".zshrc", "x\n")
	f.sync()
	if got := f.state().Reports; len(got) != 0 {
		t.Errorf("a missing state file must not report, got %q", got)
	}
}

func TestStateCorrupt(t *testing.T) {
	f := newFx(t)
	f.setState("{")
	f.write(".zshrc", "x\n")
	f.sync()
	if !hasReport(f.state(), "files state was unreadable and was reset") {
		t.Errorf("reports = %q", f.state().Reports)
	}
	f.assertFile(".local/state/athome/backup/20261202T120000Z/.local/state/athome/files/state.json", "{")
}

func TestReportsReplaced(t *testing.T) {
	f := newFx(t)
	f.zshState("added")
	f.write(".zshrc", "x\n")
	f.sync()
	if !hasReport(f.state(), "include removed: .zshrc") {
		t.Fatalf("first run did not report: %q", f.state().Reports)
	}
	f.sync(func(e *filesEnv) {
		e.Interactive, e.Yes, e.Stdin = true, true, strings.NewReader("")
	})
	if got := f.state().Reports; len(got) != 0 {
		t.Errorf("reports after a clean run = %q, want none", got)
	}
}

func TestLockWait(t *testing.T) {
	f := newFx(t)
	f.write(".zshrc", "x\n")
	holdLock(t, f.home, time.Second)
	start := time.Now()
	f.sync()
	if d := time.Since(start); d < 500*time.Millisecond {
		t.Errorf("sync took %v, it did not wait for the lock", d)
	}
	f.assertFile(".zshrc", pair(".zshrc")+"x\n")
}

func TestBackupOneFolder(t *testing.T) {
	f := newFx(t)
	f.write(".config/x", "1")
	f.write(".config/y", "2")
	r, err := files.NewRun(f.home, fixedClock())
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".config/x", ".config/y"} {
		if _, err := r.Backup(f.path(rel)); err != nil {
			t.Fatal(err)
		}
		if f.exists(rel) {
			t.Errorf("%s was not moved", rel)
		}
	}
	dir := f.path(".local/state/athome/backup/20261202T120000Z")
	if r.Dir() != dir {
		t.Errorf("Dir = %q, want %q", r.Dir(), dir)
	}
	f.assertFile(".local/state/athome/backup/20261202T120000Z/.config/x", "1")
	f.assertFile(".local/state/athome/backup/20261202T120000Z/.config/y", "2")
}

func TestBackupCollision(t *testing.T) {
	f := newFx(t)
	first, err := files.NewRun(f.home, fixedClock())
	if err != nil {
		t.Fatal(err)
	}
	second, err := files.NewRun(f.home, fixedClock())
	if err != nil {
		t.Fatal(err)
	}
	if want := first.Dir() + "-1"; second.Dir() != want {
		t.Errorf("second run folder = %q, want %q", second.Dir(), want)
	}
	third, err := files.NewRun(f.home, fixedClock())
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(third.Dir()) != "20261202T120000Z-2" {
		t.Errorf("third run folder = %q, want -2", third.Dir())
	}
}

func TestRunAdoptsBackupEnv(t *testing.T) {
	f := newFx(t)
	dir := filepath.Join(t.TempDir(), "b")
	t.Setenv(files.BackupDirEnv, dir)
	r, err := files.NewRun(f.home, fixedClock())
	if err != nil {
		t.Fatal(err)
	}
	if r.Dir() != dir {
		t.Errorf("Dir = %q, want %q", r.Dir(), dir)
	}
	f.write(".config/x", "1")
	if _, err := r.Backup(f.path(".config/x")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".config", "x")); err != nil || string(b) != "1" {
		t.Errorf("backup in the env folder: %q %v", b, err)
	}
}

func TestBackupFolderName(t *testing.T) {
	f := newFx(t)
	r, err := files.NewRun(f.home, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{8}T\d{6}Z(-\d+)?$`).MatchString(filepath.Base(r.Dir())) {
		t.Errorf("folder %q is not a UTC timestamp", r.Dir())
	}
}
