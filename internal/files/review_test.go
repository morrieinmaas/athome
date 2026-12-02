package files_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
)

func TestDanglingSymlinkIsSkipped(t *testing.T) {
	f := newFx(t)
	if err := os.Symlink(f.path("gone/zshrc"), f.path(".zshrc")); err != nil {
		t.Fatal(err)
	}
	f.sync()
	if !hasReport(f.state(), ".zshrc: symlink target missing") {
		t.Errorf("reports = %q", f.state().Reports)
	}
	f.assertFile(".zshenv", pair(".zshenv"))
}

func TestPrivateDirsAre0700(t *testing.T) {
	f := newFx(t)
	f.write(awsFragment, awsWanted)
	f.sync()
	for _, d := range []string{".ssh", ".aws"} {
		if got := f.mode(d); got != 0o700 {
			t.Errorf("%s mode = %v, want 0700", d, got)
		}
	}
	if got := f.mode(".config/tmux"); got != 0o755 {
		t.Errorf(".config/tmux mode = %v, want 0755", got)
	}
}

func TestLineEndingsStayPerLine(t *testing.T) {
	f := newFx(t)
	in := "a\r\nb\nc\r\n"
	f.write(".zshrc", in)
	f.sync()
	f.assertFile(".zshrc", "# athome\r\n"+includeLine[".zshrc"]+"\r\n"+in)

	g := newFx(t)
	in = "a\nb\r\n"
	g.write(".zshrc", in)
	g.sync()
	g.assertFile(".zshrc", pair(".zshrc")+in)
}

func TestGitDuplicateKeepsOtherKeys(t *testing.T) {
	f := newFx(t)
	p := pair(".config/git/config")
	f.write(".config/git/config", p+"[core]\n\teditor = vi\n# athome\n[include]\n\tpath = athome.gitconfig\n\tpath = mine.gitconfig\n")
	f.sync()
	f.assertFile(".config/git/config", p+"[core]\n\teditor = vi\n[include]\n\tpath = mine.gitconfig\n")
}

func TestAWSHeaderCommentAndKeyCase(t *testing.T) {
	f := newFx(t)
	f.write(awsFragment, awsWanted)
	f.write(".aws/config", "[default] # mine\nRegion = us-east-1\nOutput = text\n")
	f.sync()
	got := f.read(".aws/config")
	want := "[default] # mine\nRegion = us-east-1\nOutput = text\n" +
		awsSection("profile work") + awsSection("profile personal") + awsSection("profile sidebiz")
	if got != want {
		t.Errorf("aws config =\n%q\nwant\n%q", got, want)
	}
}

func TestPartialFailureKeepsState(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only dir")
	}
	f := newFx(t)
	dir := f.path(".config/canopy")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if err := files.Sync(t.Context(), f.env()); err == nil {
		t.Fatal("sync into a read-only dir did not fail")
	}
	if !f.state().Targets[".zshrc"].Created {
		t.Errorf("state lost the file written before the failure: %+v", f.state().Targets)
	}
}

func TestSyncMakesNoBackupFolderWhenNothingMoves(t *testing.T) {
	f := newFx(t)
	f.sync()
	f.sync()
	if m, _ := filepath.Glob(f.path(".local/state/athome/backup/*")); len(m) != 0 {
		t.Errorf("empty backup folders: %v", m)
	}
}

func TestReserveDirCreatesNothing(t *testing.T) {
	f := newFx(t)
	dir := files.ReserveDir(f.home, fixedClock())
	if filepath.Base(dir) != "20261202T120000Z" || f.exists(".local/state/athome/backup") {
		t.Errorf("ReserveDir = %q, backup dir exists: %v", dir, f.exists(".local/state/athome/backup"))
	}
}

func migrateEnv(f *fx) files.Env { return f.env() }

func TestMigrateSymlinkedNvimIsForeign(t *testing.T) {
	f := newFx(t)
	f.write("dotfiles/nvim/init.lua", "-- mine\n")
	if err := os.MkdirAll(f.path(".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.path("dotfiles/nvim"), f.path(".config/nvim")); err != nil {
		t.Fatal(err)
	}
	if err := files.Migrate(migrateEnv(f), files.MigrateInput{LastRender: map[string]string{}}); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if !hasReport(f.state(), "nvim: your own config, athome's not installed") || f.exists(".config/nvim/.athome") {
		t.Errorf("reports = %q", f.state().Reports)
	}
}

func TestGhosttyRepeatableKeysAreNotOverrides(t *testing.T) {
	f := newFx(t)
	f.write(".config/ghostty/athome", "keybind = a=b\nconfig-file = ?local\n")
	f.write(".config/ghostty/config", "keybind = c=d\n")
	f.sync()
	for _, r := range f.state().Reports {
		t.Errorf("unexpected report %q", r)
	}
}

func TestPendingWhenReportsChange(t *testing.T) {
	f := newFx(t)
	f.write(".zshrc", "x\n")
	f.sync()
	if pending, err := files.Pending(f.env()); err != nil || pending {
		t.Fatalf("pending = %v, %v after a sync", pending, err)
	}
	f.setState(`{"version": 1, "targets": {".zshrc": {"include": "added", "created": false}}, "reports": ["stale"], "sources": {"sync": ["stale"]}}`)
	f.write(".zshrc", "x\n")
	if pending, err := files.Pending(f.env()); err != nil || !pending {
		t.Errorf("pending = %v, %v, want true: the run would report include removed", pending, err)
	}
}
