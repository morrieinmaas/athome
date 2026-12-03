package files_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
)

// One target per format; the fragment lives where chezmoi renders it.
const (
	starship   = ".config/starship.toml"
	starshipFr = ".config/athome/files/starship/starship.toml"
	ghCfg      = ".config/gh/config.yml"
	ghFr       = ".config/athome/files/gh/config.yml"
	lazygit    = ".config/lazygit/config.yml"
	lazygitFr  = ".config/athome/files/lazygit/config.yml"
	zedSet     = ".config/zed/settings.json"
	zedSetFr   = ".config/athome/files/zed/settings.json"
	matter     = ".config/matterhorn/config.ini"
	matterFr   = ".config/athome/files/matterhorn/config.ini"
	batCfg     = ".config/bat/config"
	batFr      = ".config/athome/files/bat/config"
	keymap     = ".config/zed/keymap.json"
	keymapFr   = ".config/athome/files/zed/keymap.json"
)

// merge puts the target, its fragment and the recorded keys (a JSON object, or
// "" for none) in place, runs one sync and returns the target's content.
func (f *fx) merge(rel, frag, in, desired, keys string) string {
	f.t.Helper()
	if in != "" {
		f.write(rel, in)
	}
	f.write(frag, desired)
	if keys != "" {
		f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"keys":%s}}}`, rel, keys))
	}
	f.sync()
	return f.read(rel)
}

func (f *fx) keys(rel string) map[string]any {
	f.t.Helper()
	var st struct {
		Targets map[string]struct{ Keys map[string]any }
	}
	if err := json.Unmarshal([]byte(f.read(".local/state/athome/files/state.json")), &st); err != nil {
		f.t.Fatal(err)
	}
	return st.Targets[rel].Keys
}

func (f *fx) wantMerge(rel, frag, in, desired, keys, want string) {
	f.t.Helper()
	if got := f.merge(rel, frag, in, desired, keys); got != want {
		f.t.Errorf("%s =\n%q\nwant\n%q", rel, got, want)
	}
}

func (f *fx) wantReport(want string) {
	f.t.Helper()
	for _, r := range f.state().Reports {
		if strings.HasPrefix(r, want) {
			return
		}
	}
	f.t.Errorf("reports %q lack %q", f.state().Reports, want)
}

func TestTOMLTopLevelAdd(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "theme = \"x\"\n[a]\nb = 1\n", "add_newline = false\n", "",
		"theme = \"x\"\nadd_newline = false\n[a]\nb = 1\n")
	if got := f.keys(starship)["/add_newline"]; got != false {
		t.Errorf("recorded /add_newline = %v, want false", got)
	}
}

func TestTOMLTableAdd(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "[a]\nb = 1\n\n[c]\n", "[a]\nd = 2\n", "", "[a]\nb = 1\nd = 2\n\n[c]\n")
}

func TestTOMLTableMissing(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "x = 1\n", "[character]\nsuccess_symbol = \">\"\n", "",
		"x = 1\n\n[character]\nsuccess_symbol = \">\"\n")
}

func TestTOMLUpdate(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "add_newline = false\n", "add_newline = true\n", `{"/add_newline":false}`, "add_newline = true\n")
	if got := f.keys(starship)["/add_newline"]; got != true {
		t.Errorf("recorded /add_newline = %v, want true", got)
	}
}

func TestTOMLKept(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "add_newline = true\n", "add_newline = false\n", `{"/add_newline":false}`, "add_newline = true\n")
	f.wantReport("kept your value: /add_newline")
}

func TestTOMLDeleted(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "x = 1\n", "add_newline = false\n", `{"/add_newline":false}`, "x = 1\n")
	f.wantReport("removed by you: /add_newline")
}

func TestTOMLDropped(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "x = 1\nold = 2\n", "x = 1\n", `{"/old":2}`, "x = 1\n")
	if _, ok := f.keys(starship)["/old"]; ok {
		t.Error("the record of /old was not dropped")
	}

	g := newFx(t)
	g.wantMerge(starship, starshipFr, "x = 1\nold = 3\n", "x = 1\n", `{"/old":2}`, "x = 1\nold = 3\n")
}

func TestTOMLUnknown(t *testing.T) {
	f := newFx(t)
	got := f.merge(starship, starshipFr, "# mine\nfoo   =  1 # c\n", "bar = 2\n", "")
	if !strings.HasPrefix(got, "# mine\nfoo   =  1 # c\n") {
		t.Errorf("user lines changed: %q", got)
	}
}

func TestTOMLMultilineArrayUpdate(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "x = [\n  1,\n  2, # two\n]\ny = 1\n", "x = [1, 3]\n", `{"/x":[1,2]}`, "x = [1, 3]\ny = 1\n")
}

func TestYAMLAdd(t *testing.T) {
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "git_protocol: https\nprompt: enabled\n", "editor: nvim\n", "", "git_protocol: https\nprompt: enabled\neditor: nvim\n")
}

func TestYAMLNested(t *testing.T) {
	f := newFx(t)
	f.wantMerge(lazygit, lazygitFr, "gui:\n  theme:\n    x: 1\n", "gui:\n  showIcons: true\n", "", "gui:\n  theme:\n    x: 1\n  showIcons: true\n")
}

func TestYAMLUpdateKeepsComment(t *testing.T) {
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "git_protocol: https # c\n", "git_protocol: ssh\n", `{"/git_protocol":"https"}`, "git_protocol: ssh # c\n")
}

func TestYAMLListWhole(t *testing.T) {
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "aliases:\n  - a: 1\n", "aliases:\n  - a: 2\n", `{"/aliases":[{"a":1}]}`, "aliases:\n  - a: 2\n")
}

func TestYAMLDropNested(t *testing.T) {
	f := newFx(t)
	f.wantMerge(lazygit, lazygitFr, "gui:\n  a: 1\n  b: 2\nother: 3\n", "gui:\n  a: 1\n", `{"/gui/a":1,"/gui/b":2}`, "gui:\n  a: 1\nother: 3\n")
}

func TestJSONCAdd(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  // c\n  \"a\": 1,\n}\n", "{\"b\": 2}\n", "", "{\n  // c\n  \"a\": 1,\n  \"b\": 2,\n}\n")
}

func TestJSONCNoTrailing(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\"a\": 1}\n", "{\"b\": 2}\n", "", "{\"a\": 1, \"b\": 2}\n")
}

func TestJSONCMultilineNoTrailing(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  \"a\": 1\n}\n", "{\"b\": 2}\n", "", "{\n  \"a\": 1,\n  \"b\": 2\n}\n")
}

func TestJSONCUpdateAndDrop(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  // keep\n  \"a\": 1,\n  \"old\": 2\n}\n", "{\"a\": 5}\n", `{"/a":1,"/old":2}`, "{\n  // keep\n  \"a\": 5\n}\n")
}

func TestJSONCNested(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  \"t\": {\n    \"a\": 1\n  }\n}\n", "{\"t\": {\"b\": 2}, \"u\": {\"c\": 3}}\n", "",
		"{\n  \"t\": {\n    \"a\": 1,\n    \"b\": 2\n  },\n  \"u\": {\n    \"c\": 3\n  }\n}\n")
}

func TestINIAdd(t *testing.T) {
	f := newFx(t)
	f.wantMerge(matter, matterFr, "[s]\na = 1\n\n[t]\n", "[s]\nb = 2\n", "", "[s]\na = 1\nb = 2\n\n[t]\n")
}

func TestINITopLevel(t *testing.T) {
	f := newFx(t)
	f.wantMerge(matter, matterFr, "[s]\na = 1\n", "x = 1\n", "", "x = 1\n[s]\na = 1\n")
}

func TestBatFlags(t *testing.T) {
	f := newFx(t)
	f.wantMerge(batCfg, batFr, "--style=plain\n--theme=\"a\"\n", "--theme=\"b\"\n", `{"/--theme":"--theme=\"a\""}`, "--style=plain\n--theme=\"b\"\n")
}

func TestBatRepeatable(t *testing.T) {
	f := newFx(t)
	f.wantMerge(batCfg, batFr, "--map-syntax \"*.conf:INI\"\n", "--map-syntax \"*.tmpl:Go\"\n", "", "--map-syntax \"*.conf:INI\"\n--map-syntax \"*.tmpl:Go\"\n")
}

func TestWholeFile(t *testing.T) {
	f := newFx(t)
	f.wantMerge(keymap, keymapFr, "[]\n", "[{\"bindings\":{}}]\n", `{"":"[]\n"}`, "[{\"bindings\":{}}]\n")

	g := newFx(t)
	g.wantMerge(keymap, keymapFr, "[{\"x\":1}]\n", "[{\"bindings\":{}}]\n", `{"":"[]\n"}`, "[{\"x\":1}]\n")
	g.wantReport("kept your value: ")
}

func TestCRLF(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "a = 1\r\n", "b = 2\n", "", "a = 1\r\nb = 2\r\n")
}

func TestUnicode(t *testing.T) {
	f := newFx(t)
	got := f.merge(starship, starshipFr, "name = \"büro-π\" # ✓\n", "b = 2\n", "")
	if !strings.HasPrefix(got, "name = \"büro-π\" # ✓\n") {
		t.Errorf("line 1 changed: %q", got)
	}
}

func TestArrayWhole(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "x = [1, 2, 3]\n", "x = [1, 4]\n", `{"/x":[1,2]}`, "x = [1, 2, 3]\n")
	f.wantReport("kept your value: /x")
}

func TestPreexisting(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "a = 1\n", "a = 2\n", "", "a = 1\n")
	if _, ok := f.keys(starship)["/a"]; ok {
		t.Error("a preexisting key was recorded")
	}
}

func TestLarge(t *testing.T) {
	f := newFx(t)
	in := "a = 1\n" + strings.Repeat("# filler line of a big user file\nkey = \"value\"\n", 1<<15) // about 1.5 MB
	f.wantMerge(starship, starshipFr, in, "a = 1\n", `{"/a":1}`, in)
}

func TestUnparsable(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "a = = 1\n", "b = 2\n", "", "a = = 1\n")
	f.wantReport("could not parse: .config/starship.toml")
}

func TestFirstEditBackup(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "x = 1\n", "a = 1\n", "", "x = 1\na = 1\n")
	backups := func() []string {
		m, _ := filepath.Glob(f.path(".local/state/athome/backup/*/" + starship))
		return m
	}
	if m := backups(); len(m) != 1 {
		t.Fatalf("backups of the first edit = %v, want one", m)
	} else if b, _ := os.ReadFile(m[0]); string(b) != "x = 1\n" {
		t.Errorf("backup = %q, want the original", b)
	}
	f.write(starshipFr, "a = 2\n")
	f.sync()
	f.assertFile(starship, "x = 1\na = 2\n")
	if m := backups(); len(m) != 1 {
		t.Errorf("backups after the second edit = %v, want still one", m)
	}
}

func TestCreatedWhenMissing(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "", "a = 1\n", "", "a = 1\n")
	if !f.state().Targets[starship].Created {
		t.Error("a file athome wrote is not marked created")
	}
}

func sha(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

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

func TestMergeSettles(t *testing.T) {
	f := newFx(t)
	f.write(starship, "x = 1\n")
	f.write(starshipFr, "a = 1\n[t]\nb = 2\n")
	f.sync()
	if pending, err := files.Pending(f.env()); err != nil || pending {
		t.Errorf("Pending after a sync = %v, %v; want false", pending, err)
	}
	f.assertFile(starship, "x = 1\na = 1\n\n[t]\nb = 2\n")
}

func TestRepeatedKeyIsUnparsable(t *testing.T) {
	cases := []struct{ name, rel, frag, in, keys string }{
		{"jsonc", zedSet, zedSetFr, "{\"a\":1,\"a\":2}\n", `{"/a":2}`},
		{"ini", matter, matterFr, "[s]\na = 1\na = 2\n", `{"/s/a":"2"}`},
		{"yaml", ghCfg, ghFr, "a: 1\na: 2\n", `{"/a":2}`},
		{"bat", batCfg, batFr, "--x=1\n--x=2\n", `{"/--x":"--x=2"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFx(t)
			desired := map[string]string{"jsonc": "{\"a\":3}\n", "ini": "[s]\na = 3\n", "yaml": "a: 3\n", "bat": "--x=3\n"}[c.name]
			f.wantMerge(c.rel, c.frag, c.in, desired, c.keys, c.in)
			f.wantReport("could not parse: " + c.rel)
		})
	}
}

func TestJSONCBOM(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "\xef\xbb\xbf{\n  \"a\": 1\n}\n", "{\"b\": 2}\n", "", "\xef\xbb\xbf{\n  \"a\": 1,\n  \"b\": 2\n}\n")
}

func TestMergeErrorCause(t *testing.T) {
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "b: 1\n", "a: |\n  x\n", "", "b: 1\n")
	f.wantReport("could not merge: " + ghCfg)
}

func TestYAMLAdvancedIsUnparsable(t *testing.T) {
	for _, in := range []string{"a: &x 1\n", "a: *x\n", "<<: *x\n", "a: !!str 1\n"} {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, in, "b: 2\n", "", in)
		f.wantReport("could not parse: " + ghCfg)
	}
}

func TestWholeFileNoLongerWantedGoesToBackup(t *testing.T) {
	f := newFx(t)
	f.write(keymap, "[]\n")
	f.write(keymapFr, "")
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"keys":{"":"[]\n"}}}}`, keymap))
	f.sync()
	if f.exists(keymap) {
		t.Error("the whole-file target is still there")
	}
	if m, _ := filepath.Glob(f.path(".local/state/athome/backup/*/" + keymap)); len(m) != 1 {
		t.Errorf("backups = %v, want one", m)
	}
}

func TestContainerWhereAValueIsWanted(t *testing.T) {
	f := newFx(t)
	const in = "gui:\n  a: 1\n"
	f.wantMerge(lazygit, lazygitFr, in, "gui: x\n", "", in)
	f.wantReport("kept your value: /gui")
	if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
	f.assertFile(lazygit, in)

	g := newFx(t)
	g.wantMerge(lazygit, lazygitFr, "gui: 1\n", "gui:\n  a: x\n", "", "gui: 1\n")
	g.wantReport("kept your value: /gui/a")
}

func TestYAMLProbes(t *testing.T) {
	t.Run("a spaced colon is one key", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "editor : vim\n", "editor: nvim\n", "", "editor : vim\n")
	})
	t.Run("quote and hash in a quoted scalar", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "a: 'it''s # x' # c\n", "a: new\n", `{"/a":"it's # x"}`, "a: new # c\n")
	})
	t.Run("nan", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "a: .nan\n", "a: 1\n", `{"/a":".nan"}`, "a: 1\n")
	})
	t.Run("a block scalar with a hash line", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "a: |\n  x\n  # kept\nb: 1\n", "b: 2\n", `{"/b":1}`, "a: |\n  x\n  # kept\nb: 2\n")
	})
	t.Run("a repeated key at depth", func(t *testing.T) {
		f := newFx(t)
		const in = "a:\n  b: 1\n  b: 2\n"
		f.wantMerge(ghCfg, ghFr, in, "c: 3\n", "", in)
		f.wantReport("could not parse: " + ghCfg)
	})
	t.Run("a repeated key in a list item", func(t *testing.T) {
		f := newFx(t)
		const in = "l:\n  - a: 1\n    a: 2\n"
		f.wantMerge(ghCfg, ghFr, in, "c: 3\n", "", in)
		f.wantReport("could not parse: " + ghCfg)
	})
}

func TestJSONCProbes(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  \"a\": 1\n  /* tail\n  */\n}\n", "{\"b\": 2}\n", "", "{\n  \"a\": 1,\n  \"b\": 2\n  /* tail\n  */\n}\n")

	g := newFx(t)
	const in = "{\"a\": {\"b\": 1, \"b\": 2}}\n"
	g.wantMerge(zedSet, zedSetFr, in, "{\"c\": 3}\n", "", in)
	g.wantReport("could not parse: " + zedSet)
}

func TestBatQuotedArgument(t *testing.T) {
	f := newFx(t)
	const in = "--map-syntax \"a b:Go\"\n--map-syntax \"a c:Go\"\n"
	f.wantMerge(batCfg, batFr, in, "--style=x\n", "", in+"--style=x\n")
}

func TestAWSColonKey(t *testing.T) {
	f := newFx(t)
	f.write(".config/athome/files/aws/config", "[default]\nregion = eu-west-1\n")
	f.write(".aws/config", "[default]\nregion: us-east-1\n")
	f.sync()
	f.assertFile(".aws/config", "[default]\nregion: us-east-1\n")
}

func TestTeardownKeepsTheRecordOfAnUnparsableFile(t *testing.T) {
	f := newFx(t)
	f.write(starship, "a = = 1\n")
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"keys":{"/a":1}}}}`, starship))
	if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
	f.assertFile(starship, "a = = 1\n")
	if got := f.keys(starship)["/a"]; got != 1.0 {
		t.Errorf("the record was wiped: %v", got)
	}
	f.wantReport("could not parse: " + starship)
}

func TestYAMLFlowStyleIsLeftAlone(t *testing.T) {
	for _, in := range []string{"a: [it's, b]\n", "a: {k: don't}\n", "a: [x, # it's\n  b]\n", "n: {x: 1}\n"} {
		f := newFx(t)
		desired := "a: [y]\n"
		if in[0] == 'n' {
			desired = "n:\n  y: 2\n"
		}
		f.write(".config/athome/files/gh/config.yml", desired)
		f.write(ghCfg, in)
		f.sync()
		f.assertFile(ghCfg, in)
	}
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "n:\n  x: {a: 1}\n", "n:\n  y: 2\n", "", "n:\n  x: {a: 1}\n")
	f.wantReport("kept your value: /n/y")
}

func TestYAMLKeepChompingIsUnparsable(t *testing.T) {
	f := newFx(t)
	const in = "n:\n  s: |+\n    hi\n\nz: 1\n"
	f.wantMerge(ghCfg, ghFr, in, "n:\n  y: 2\n", "", in)
	f.wantReport("could not parse: " + ghCfg)
}

func TestJSONCCommentBeforeMemberRoundTrip(t *testing.T) {
	f := newFx(t)
	const in = "{\n  /* c */ \"a\": 1\n}\n"
	f.wantMerge(zedSet, zedSetFr, in, "{\"b\": 2}\n", "", "{\n  /* c */ \"a\": 1,\n  \"b\": 2\n}\n")
	f.write(zedSetFr, "{}\n")
	f.sync()
	f.assertFile(zedSet, in)
}

func TestBlankFileRoundTrip(t *testing.T) {
	for _, in := range []string{"", "\n  \n"} {
		f := newFx(t)
		f.write(zedSet, in)
		f.write(zedSetFr, "{\"b\": 2}\n")
		f.sync()
		if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
			t.Fatal(err)
		}
		f.assertFile(zedSet, in)
	}
}

func TestSyncFailsOnAnUnreadableFragment(t *testing.T) {
	f := newFx(t)
	if err := os.MkdirAll(f.path(starshipFr), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := files.Sync(context.Background(), f.env()); err == nil {
		t.Error("Sync ignored a fragment it could not read")
	}
}

func TestTeardownSkipsTargetsWithoutRecords(t *testing.T) {
	f := newFx(t)
	f.write(starship, "a = = 1\n")
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false}}}`, starship))
	if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
	if len(f.state().Reports) != 0 {
		t.Errorf("reports = %q, want none", f.state().Reports)
	}
}

// A list/scalar flip is a delete and an add; when the add is refused the file
// and the record stay as they were.
func TestYAMLFlipRefusedLeavesTheFileAlone(t *testing.T) {
	cases := []struct{ name, in, desired, keys string }{
		{"map left empty", "git:\n  paging:\n    - x\n", "git:\n  paging: y\n", `{"/git/paging":["x"]}`},
		{"last line is flow", "z: 1\nn:\n  y: [1]\n  l: x\n", "n:\n  l:\n    - a\n", `{"/n/l":"x"}`},
		{"block scalar ends the file", "a: |\n  x\nb: 1", "b:\n  - q\n", `{"/b":1}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFx(t)
			f.wantMerge(ghCfg, ghFr, c.in, c.desired, c.keys, c.in)
			f.wantReport("kept your value: ")
			for _, v := range f.keys(ghCfg) {
				if s, ok := v.(string); ok && s == "y" {
					t.Error("a value that was never written is recorded")
				}
			}
		})
	}
}

func TestTOMLTableDefinedElsewhereClashesForThatKeyOnly(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "a.x = 1\n", "ok = 1\n[a]\ny = 2\n", "", "a.x = 1\nok = 1\n")
	f.wantReport("kept your value: /a/y")

	g := newFx(t)
	g.wantMerge(starship, starshipFr, "a = {x = 1}\n", "ok = 1\n[a]\ny = 2\n", "", "a = {x = 1}\nok = 1\n")
}

func TestJSONCDroppedMemberKeepsTheNewlineAfterAComment(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  \"a\": 1,\n  // note\n  \"b\": 2,\n  \"c\": 3\n}\n", "{\"a\": 1}\n", `{"/a":1,"/b":2}`, "{\n  \"a\": 1,\n  // note\n  \"c\": 3\n}\n")
}

func TestYAMLBlockScalarCommentWithAPlus(t *testing.T) {
	f := newFx(t)
	in := "a: | # c++\n  x\n"
	f.wantMerge(ghCfg, ghFr, in, "b: 2\n", "", in+"b: 2\n")
}
