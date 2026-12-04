package files_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
// "" for none) in place, runs one sync and returns the target's content. The
// lines of the target count as written by athome, as for a file it created.
func (f *fx) merge(rel, frag, in, desired, keys string) string {
	f.t.Helper()
	return f.mergeLines(rel, frag, in, desired, keys, strings.Split(strings.TrimSuffix(in, "\n"), "\n"))
}

// mergeLines is merge with the lines athome wrote given.
func (f *fx) mergeLines(rel, frag, in, desired, keys string, lines []string) string {
	f.t.Helper()
	if in != "" {
		f.write(rel, in)
	}
	f.write(frag, desired)
	if keys != "" {
		var recorded map[string]any
		if err := json.Unmarshal([]byte(keys), &recorded); err != nil {
			f.t.Fatal(err)
		}
		owned := map[string][]string{}
		for p := range recorded {
			owned[p] = lines
		}
		js, _ := json.Marshal(owned)
		f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"keys":%s,"lines":%s}}}`, rel, keys, js))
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
	f.wantMerge(zedSet, zedSetFr, "{\"a\": 1}\n", "{\"b\": 2}\n", "", "{\"a\": 1}\n") // a line athome did not write is not edited
	f.wantReport("kept your value: /b")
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
	f.settled()
}

// settled checks the last sync left nothing pending: a second sync gives the
// same reports, so athome status keeps showing them.
func (f *fx) settled() {
	f.t.Helper()
	if pending, err := files.Pending(f.env()); err != nil || pending {
		f.t.Errorf("Pending after a sync = %v, %v; want false", pending, err)
	}
	before := slices.Clone(f.state().Reports)
	f.sync()
	if after := f.state().Reports; !slices.Equal(before, after) {
		f.t.Errorf("a second sync changed the reports:\n%q\n%q", before, after)
	}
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

// A key adoption left the user's is reported until athome takes it over or the
// fragment drops it.
func TestKeptClearsWhenAthomeTakesTheKeyOver(t *testing.T) {
	f := newFx(t)
	f.write(starship, "b = 9\n")
	f.write(starshipFr, "b = 2\n")
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"adopt":true}}}`, starship))
	f.sync()
	f.wantReport("kept your value: /b")
	f.settled()
	f.write(starship, "") // the user deletes the key
	f.sync()
	f.assertFile(starship, "b = 2\n")
	for _, r := range f.state().Reports {
		t.Errorf("report %q after athome took /b over", r)
	}
	f.write(starshipFr, "b = 3\n")
	f.sync()
	f.assertFile(starship, "b = 3\n")
	f.settled()
}

func TestKeptClearsWhenFragmentDropsKey(t *testing.T) {
	f := newFx(t)
	f.write(starship, "b = 9\n")
	f.write(starshipFr, "b = 2\n")
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"adopt":true}}}`, starship))
	f.sync()
	f.wantReport("kept your value: /b")
	f.write(starshipFr, "c = 1\n")
	f.sync()
	for _, r := range f.state().Reports {
		t.Errorf("report %q after the fragment dropped /b", r)
	}
	f.settled()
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

// A deleted file is a fresh start: the next sync creates it from the fragment and
// nothing about the old one is reported.
func TestADeletedAdoptedFileIsAFreshStart(t *testing.T) {
	f := newFx(t)
	f.write(starship, "a = 1 # note\nb = 9\n")
	f.write(starshipFr, "a = 1\nb = 2\nc = 3\n")
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"adopt":true}}}`, starship))
	f.sync()
	f.wantReport("kept your value: /a")
	if err := os.Remove(f.path(starship)); err != nil {
		t.Fatal(err)
	}
	f.sync()
	f.assertFile(starship, "a = 1\nb = 2\nc = 3\n")
	for _, r := range f.state().Reports {
		t.Errorf("report %q after the file was recreated", r)
	}
	if !f.state().Targets[starship].Created {
		t.Error("a file athome made again is not marked created")
	}
	f.settled()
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
