package files_test

import (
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
