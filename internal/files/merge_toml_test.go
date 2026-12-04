package files_test

import (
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

// Upgrading from main: its worktrunk file has [[aliases.sc]], which the new
// fragment writes as an inline array.
func TestUpgradeFromMainsWorktrunkFile(t *testing.T) {
	old, err := os.ReadFile("testdata/worktrunk-main.toml")
	if err != nil {
		t.Fatal(err)
	}
	shipped, err := os.ReadFile("../../home/dot_config/athome/files/worktrunk/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	const rel, frag = ".config/worktrunk/config.toml", ".config/athome/files/worktrunk/config.toml"
	valid := func(f *fx) {
		t.Helper()
		var v map[string]any
		if err := toml.Unmarshal([]byte(f.read(rel)), &v); err != nil {
			t.Fatalf("%s is not TOML: %v\n%s", rel, err, f.read(rel))
		}
		for _, r := range f.state().Reports {
			if strings.HasPrefix(r, "could not") {
				t.Errorf("report %q", r)
			}
		}
	}
	t.Run("untouched", func(t *testing.T) {
		f := newFx(t)
		f.write(rel, string(old))
		f.write(frag, string(shipped))
		if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{rel: sha(string(old))}}); err != nil {
			t.Fatal(err)
		}
		f.sync()
		f.assertFile(rel, string(shipped))
		valid(f)
	})
	t.Run("edited elsewhere", func(t *testing.T) {
		f := newFx(t)
		f.write(rel, string(old)+"\n[user]\nx = 1\n")
		f.write(frag, string(shipped))
		if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{rel: sha(string(old))}}); err != nil {
			t.Fatal(err)
		}
		f.sync()
		got := f.read(rel)
		if !strings.Contains(got, "[[aliases.sc]]") || !strings.Contains(got, "[user]\nx = 1") {
			t.Errorf("the user's file lost something:\n%s", got)
		}
		valid(f)
		f.wantReport("kept your value: /aliases/sc")
	})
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
