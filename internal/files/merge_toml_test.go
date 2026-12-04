package files_test

import (
	"context"
	"fmt"
	"github.com/pelletier/go-toml/v2"
	"os"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
)

// TOML, INI and bat: tables, sections, flags.

func TestBatQuotedArgument(t *testing.T) {
	f := newFx(t)
	const in = "--map-syntax \"a b:Go\"\n--map-syntax \"a c:Go\"\n"
	f.wantMerge(batCfg, batFr, in, "--style=x\n", "", in+"--style=x\n")
}

func TestTOMLTableDefinedElsewhereClashesForThatKeyOnly(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "a.x = 1\n", "ok = 1\n[a]\ny = 2\n", "", "a.x = 1\nok = 1\n")
	f.wantReport("kept your value: /a/y")

	g := newFx(t)
	g.wantMerge(starship, starshipFr, "a = {x = 1}\n", "ok = 1\n[a]\ny = 2\n", "", "a = {x = 1}\nok = 1\n")
}

func TestINIContinuationLineIsUnparsable(t *testing.T) {
	f := newFx(t)
	const in = "[s]\na = line1\n  line2\n"
	f.wantMerge(matter, matterFr, in, "[s]\nb = 2\n", "", in)
	f.wantReport("could not parse: " + matter)
}

func TestTOMLEmptyTableThenAScalarIsKept(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "[a]\n", "a = 1\n", "", "[a]\n")
	f.wantReport("kept your value: /a")
}

func TestTOMLArrayTableSurvivesTeardown(t *testing.T) {
	f := newFx(t)
	const in = "[[aliases]]\nx = 1\n"
	f.wantMerge(starship, starshipFr, in, "b = 2\n", "", "b = 2\n"+in)
	if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
	f.assertFile(starship, in)
}

func TestINIRepeatedSectionIsUnparsable(t *testing.T) {
	f := newFx(t)
	const in = "[s]\na = 1\n[s]\nb = 2\n"
	f.wantMerge(matter, matterFr, in, "[t]\nc = 3\n", "", in)
	f.wantReport("could not parse: " + matter)
}

const (
	worktrunkRel  = ".config/worktrunk/config.toml"
	worktrunkFrag = ".config/athome/files/worktrunk/config.toml"
)

// worktrunkUpgrade is a home with main's worktrunk file, seeded by files-migrate,
// and the new fragment; old and shipped are the two files' text.
func worktrunkUpgrade(t *testing.T) (f *fx, old, shipped string) {
	t.Helper()
	o, err := os.ReadFile("testdata/worktrunk-main.toml")
	if err != nil {
		t.Fatal(err)
	}
	n, err := os.ReadFile("../../home/dot_config/athome/files/worktrunk/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	f = newFx(t)
	f.write(worktrunkRel, string(o))
	f.write(worktrunkFrag, string(n))
	migrateWorktrunk(t, f, string(o))
	return f, string(o), string(n)
}

func migrateWorktrunk(t *testing.T, f *fx, old string) {
	t.Helper()
	if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{worktrunkRel: sha(old)}}); err != nil {
		t.Fatal(err)
	}
}

// validWorktrunk checks the target is TOML and no report says a file did not parse.
func validWorktrunk(t *testing.T, f *fx) {
	t.Helper()
	var v map[string]any
	if err := toml.Unmarshal([]byte(f.read(worktrunkRel)), &v); err != nil {
		t.Fatalf("%s is not TOML: %v\n%s", worktrunkRel, err, f.read(worktrunkRel))
	}
	for _, r := range f.state().Reports {
		if strings.HasPrefix(r, "could not") {
			t.Errorf("report %q", r)
		}
	}
}

// Upgrading from main: its worktrunk file has [[aliases.sc]], which the new
// fragment writes as an inline array.
func TestUpgradeFromMainsWorktrunkFile(t *testing.T) {
	t.Run("untouched", func(t *testing.T) {
		f, _, shipped := worktrunkUpgrade(t)
		f.sync()
		f.assertFile(worktrunkRel, shipped)
		validWorktrunk(t, f)
	})
	t.Run("edited elsewhere", func(t *testing.T) {
		f := newFx(t)
		old, err := os.ReadFile("testdata/worktrunk-main.toml")
		if err != nil {
			t.Fatal(err)
		}
		shipped, _ := os.ReadFile("../../home/dot_config/athome/files/worktrunk/config.toml")
		f.write(worktrunkRel, string(old)+"\n[user]\nx = 1\n")
		f.write(worktrunkFrag, string(shipped))
		migrateWorktrunk(t, f, string(old))
		f.sync()
		got := f.read(worktrunkRel)
		if !strings.Contains(got, "[[aliases.sc]]") || !strings.Contains(got, "[user]\nx = 1") {
			t.Errorf("the user's file lost something:\n%s", got)
		}
		validWorktrunk(t, f)
		f.wantReport("kept your value: /aliases/sc")
	})
}

// The fragment replaces the file only while it is as it was when seeded; an edit
// between files-migrate and the sync (even across a crash and a second
// files-migrate) is adopted key by key.
func TestReplaceOnlyWhileTheFileIsAsSeeded(t *testing.T) {
	for name, again := range map[string]bool{"edited before the sync": false, "edited after a crash and a second migrate": true} {
		t.Run(name, func(t *testing.T) {
			f, old, _ := worktrunkUpgrade(t)
			f.write(worktrunkRel, f.read(worktrunkRel)+"\n[user]\nx = 1\n")
			if again {
				migrateWorktrunk(t, f, old)
			}
			f.sync()
			got := f.read(worktrunkRel)
			if !strings.Contains(got, "[[aliases.sc]]") || !strings.Contains(got, "[user]\nx = 1") {
				t.Errorf("the user's edit was overwritten:\n%s", got)
			}
			validWorktrunk(t, f)
		})
	}
}

// A multi-line string in a CRLF file decodes with CRLF; the fragment's has LF.
func TestMultilineStringInACRLFFile(t *testing.T) {
	const frag = "s = \"\"\"\nline1\nline2\"\"\"\n"
	t.Run("fresh install", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(starship, starshipFr, "a = 1\r\n", frag, "", "a = 1\r\ns = \"\"\"\r\nline1\r\nline2\"\"\"\r\n")
	})
	t.Run("seeded", func(t *testing.T) {
		f := newFx(t)
		in := "s = \"\"\"\r\nline1\r\nline2\"\"\"\r\n"
		f.write(starship, in)
		f.write(starshipFr, frag)
		if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{starship: sha(in)}}); err != nil {
			t.Fatal(err)
		}
		f.sync()
		f.assertFile(starship, frag)
		for _, r := range f.state().Reports {
			t.Errorf("report %q", r)
		}
	})
	t.Run("adopted", func(t *testing.T) {
		f := newFx(t)
		f.write(starship, "u = 1\r\ns = \"\"\"\r\nline1\r\nline2\"\"\"\r\n")
		f.write(starshipFr, frag)
		f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"adopt":true}}}`, starship))
		f.sync()
		if _, ok := f.keys(starship)["/s"]; !ok {
			t.Errorf("the key was not adopted; reports %q", f.state().Reports)
		}
	})
}

// A seeded file edited before the sync is merged with the seeded record: the
// keys the user did not touch follow the new fragment, the one they edited is
// theirs, and teardown removes athome's lines only.
func TestEditedSeededFileKeepsTheRecord(t *testing.T) {
	const old = "[merge]\nsquash = true\nremove = true\n\n[aliases]\nsc = [\"a\"]\n"
	f := newFx(t)
	f.write(starship, old)
	f.write(starshipFr, "[merge]\nsquash = true\nremove = false\n\n[aliases]\nsc = [\"b\"]\n")
	if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{starship: sha(old)}}); err != nil {
		t.Fatal(err)
	}
	f.write(starship, strings.Replace(old, "squash = true", "squash = false", 1)) // the user's edit
	f.sync()
	f.assertFile(starship, "[merge]\nsquash = false\nremove = false\n\n[aliases]\nsc = [\"b\"]\n")
	if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
	f.assertFile(starship, "[merge]\nsquash = false\n\n[aliases]\n")
}

// On a plain `chezmoi update` the after-apply script runs `athome files sync`
// before any files-migrate: the sync migrates first, so main's untouched file is
// replaced all the same, and the gated update after it has nothing to do.
func TestSyncMigratesFirstOnAnInstallThatHasNot(t *testing.T) {
	old, err := os.ReadFile("testdata/worktrunk-main.toml")
	if err != nil {
		t.Fatal(err)
	}
	shipped, err := os.ReadFile("../../home/dot_config/athome/files/worktrunk/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	f := newFx(t)
	f.write(worktrunkRel, string(old))
	f.write(worktrunkFrag, string(shipped))
	in := files.MigrateInput{LastRender: map[string]string{worktrunkRel: sha(string(old))}}
	f.sync(func(e *files.Env) {
		e.MigrateInput = func(context.Context) (files.MigrateInput, error) { return in, nil }
	})
	f.assertFile(worktrunkRel, string(shipped))
	validWorktrunk(t, f)
	if pending, err := files.MigratePending(f.env(), in); err != nil || pending {
		t.Errorf("MigratePending after the sync = %v, %v; want false", pending, err)
	}
	if pending, err := files.Pending(f.env()); err != nil || pending {
		t.Errorf("Pending after the sync = %v, %v; want false", pending, err)
	}
}
