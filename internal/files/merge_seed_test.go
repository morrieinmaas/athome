package files_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
)

// Seeding at files-migrate: untouched files, edited files, once per install.

func TestSeedMatching(t *testing.T) {
	f := newFx(t)
	f.write(starship, "add_newline = false\n")
	f.write(starshipFr, "add_newline = true\n")
	if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{starship: sha("add_newline = false\n")}}); err != nil {
		t.Fatal(err)
	}
	if got := f.keys(starship)["/add_newline"]; got != false {
		t.Fatalf("seeded /add_newline = %v, want false", got)
	}
	f.sync()
	f.assertFile(starship, "add_newline = true\n")
}

func TestSeedEdited(t *testing.T) {
	f := newFx(t)
	const in = "add_newline = true\nformat = \"x\"\n"
	f.write(starship, in)
	f.write(starshipFr, "add_newline = true\nformat = \"y\"\n")
	if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{starship: sha("add_newline = false\n")}}); err != nil {
		t.Fatal(err)
	}
	f.sync()
	f.assertFile(starship, in)
	keys := f.keys(starship)
	if keys["/add_newline"] != true || len(keys) != 1 {
		t.Errorf("seeded keys = %v, want only /add_newline", keys)
	}
	f.wantReport("kept your value: /format")
	f.settled()
}

func TestSeedTwiceChangesNothing(t *testing.T) {
	f := newFx(t)
	f.write(starship, "add_newline = false\n")
	in := files.MigrateInput{LastRender: map[string]string{starship: sha("add_newline = false\n")}}
	if err := files.Migrate(f.env(), in); err != nil {
		t.Fatal(err)
	}
	if pending, err := files.MigratePending(f.env(), in); err != nil || pending {
		t.Errorf("MigratePending after a seed = %v, %v; want false", pending, err)
	}
}

// A teardown empties athome's state but not chezmoi's record: migrating again
// must not seed the file once more and claim a line the user typed since.
func TestATargetIsSeededOnlyOncePerInstall(t *testing.T) {
	f := newFx(t)
	f.write(starship, "b = 9\nc = 1\n")
	f.write(starshipFr, "b = 2\nc = 1\n")
	in := files.MigrateInput{LastRender: map[string]string{starship: sha("b = 1\nc = 1\n")}}
	undo := func() {
		t.Helper()
		if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := files.Migrate(f.env(), in); err != nil {
		t.Fatal(err)
	}
	f.sync()
	f.wantReport("kept your value: /b")
	f.write(starship, "b = 2\nc = 1\n") // the user types the fragment's line
	undo()
	if err := files.Migrate(f.env(), in); err != nil {
		t.Fatal(err)
	}
	f.sync()
	undo()
	if !f.exists(starship) || f.read(starship) != "b = 2\n" {
		t.Errorf("starship.toml = %q, want the user's line b = 2 alone", f.read(starship))
	}
}

// A target athome has touched is never seeded afterwards, even when the first
// migrate found no file: a line the user types later stays theirs.
func TestATargetMissingAtTheFirstMigrateIsNeverSeededLater(t *testing.T) {
	f := newFx(t)
	f.write(starshipFr, "b = 2\nc = 1\n")
	in := files.MigrateInput{LastRender: map[string]string{starship: sha("b = 1\nc = 1\n")}}
	backup := files.NewLazyRun(f.home, fixedClock()).Backup
	undo := func() {
		t.Helper()
		if err := files.Unsync(f.home, backup); err != nil {
			t.Fatal(err)
		}
	}
	if err := files.Migrate(f.env(), in); err != nil { // no starship.toml yet
		t.Fatal(err)
	}
	f.sync()
	f.assertFile(starship, "b = 2\nc = 1\n")
	undo()
	f.write(starship, "b = 2\n") // the user's line
	if err := files.Migrate(f.env(), in); err != nil {
		t.Fatal(err)
	}
	f.sync()
	undo()
	f.assertFile(starship, "b = 2\n")
}

// The migrate step runs when it would seed a file, and not again after.
func TestMigrateIsPendingUntilItSeeds(t *testing.T) {
	f := newFx(t)
	f.write(starship, "add_newline = true\n")
	in := files.MigrateInput{LastRender: map[string]string{starship: sha("add_newline = false\n")}}
	if pending, err := files.MigratePending(f.env(), in); err != nil || !pending {
		t.Errorf("MigratePending before = %v, %v; want true", pending, err)
	}
	if err := files.Migrate(f.env(), in); err != nil {
		t.Fatal(err)
	}
	if pending, err := files.MigratePending(f.env(), in); err != nil || pending {
		t.Errorf("MigratePending after = %v, %v; want false", pending, err)
	}
}

// Sync with MigrateInput set migrates first, once: an untouched file is
// replaced in one Sync, nothing is pending, and a failing input fails the Sync.
func TestSyncWithMigrateInput(t *testing.T) {
	const old = "add_newline = false\n"
	t.Run("one sync does it all", func(t *testing.T) {
		f := newFx(t)
		f.write(starship, old)
		f.write(starshipFr, "add_newline = true\n")
		in := files.MigrateInput{LastRender: map[string]string{starship: sha(old)}}
		calls := 0
		withInput := func(e *files.Env) {
			e.MigrateInput = func(context.Context) (files.MigrateInput, error) { calls++; return in, nil }
		}
		f.sync(withInput)
		f.assertFile(starship, "add_newline = true\n")
		if !strings.Contains(f.read(".local/state/athome/files/state.json"), `"migrated": true`) {
			t.Error("the state does not say the install migrated")
		}
		if pending, err := files.MigratePending(f.env(), in); err != nil || pending {
			t.Errorf("MigratePending = %v, %v; want false", pending, err)
		}
		if pending, err := files.Pending(f.env(withInput)); err != nil || pending {
			t.Errorf("Pending = %v, %v; want false", pending, err)
		}
		before := f.read(".local/state/athome/files/state.json")
		f.sync(withInput)
		if after := f.read(".local/state/athome/files/state.json"); after != before || calls != 1 {
			t.Errorf("a second sync changed the state, or MigrateInput ran %d times", calls)
		}
	})
	// A failing input must not stop the other targets: they sync, and the merge
	// targets wait, untouched and unmarked, until a later sync can migrate.
	t.Run("a failing input leaves the merge targets waiting", func(t *testing.T) {
		f := newFx(t)
		f.write(starship, old)
		f.write(starshipFr, "add_newline = true\n")
		f.sync(func(e *files.Env) {
			e.MigrateInput = func(context.Context) (files.MigrateInput, error) {
				return files.MigrateInput{}, errors.New("chezmoi is broken")
			}
		})
		f.assertFile(starship, old)
		f.assertFile(".zshrc", pair(".zshrc")) // the include targets are written
		f.wantReport("could not migrate: chezmoi is broken")
		if st := f.state(); len(st.Seeded) != 0 || st.Migrated {
			t.Errorf("the failed migration marked something: seeded %v, migrated %v", st.Seeded, st.Migrated)
		}
	})
}

// Inside a chezmoi script chezmoi cannot be asked anything: the merge targets
// wait, the other targets sync, and a later run outside chezmoi migrates.
func TestSyncInsideAChezmoiScriptLeavesMergeTargetsWaiting(t *testing.T) {
	const old = "add_newline = false\n"
	f := newFx(t)
	f.write(starship, old)
	f.write(starshipFr, "add_newline = true\n")
	in := files.MigrateInput{LastRender: map[string]string{starship: sha(old)}}
	calls := 0
	withInput := func(e *files.Env) {
		e.MigrateInput = func(context.Context) (files.MigrateInput, error) { calls++; return in, nil }
	}
	t.Setenv("CHEZMOI", "1")
	f.sync(withInput)
	f.assertFile(starship, old)
	f.assertFile(".zshrc", pair(".zshrc")) // the other targets still sync
	if calls != 0 {
		t.Errorf("MigrateInput ran inside a chezmoi script")
	}
	f.wantReport("tool configs")
	if st := f.state(); len(st.Targets[starship].Keys) != 0 {
		t.Errorf("a merge target was touched: %+v", st.Targets[starship])
	}
	t.Setenv("CHEZMOI", "")
	f.sync(withInput)
	f.assertFile(starship, "add_newline = true\n")
}

// `athome files sync` on an install that has not migrated seeds the merge
// targets and nothing else of files-migrate: a chezmoi-owned file the user
// edited is not moved to backup, since no apply follows.
func TestSyncSeedsOnlyAndLeavesAnEditedOwnedFileAlone(t *testing.T) {
	const owned = ".config/foo/owned.conf"
	f := newFx(t)
	f.write(owned, "edited by the user\n")
	f.write(starship, "add_newline = false\n")
	f.write(starshipFr, "add_newline = true\n")
	in := files.MigrateInput{
		LastRender: map[string]string{starship: sha("add_newline = false\n"), owned: sha("what chezmoi wrote\n")},
		Status:     []files.StatusLine{{XY: "MM", Path: owned}},
	}
	f.sync(func(e *files.Env) {
		e.MigrateInput = func(context.Context) (files.MigrateInput, error) { return in, nil }
	})
	f.assertFile(owned, "edited by the user\n")
	f.assertFile(starship, "add_newline = true\n") // the merge targets are seeded and merged all the same
	// The full migrate is still pending for the update that applies.
	if pending, err := files.MigratePending(f.env(), in); err != nil || !pending {
		t.Errorf("MigratePending = %v, %v; the safety net is still to run before an apply", pending, err)
	}
}
