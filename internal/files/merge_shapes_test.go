package files_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
)

// Shapes a file can have that the merge must leave alone, and what it reports.

// Shapes a file can have that the merge must leave alone, and what it reports.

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

func TestMergeErrorCause(t *testing.T) {
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "b: 1\n", "a: |\n  x\n", "", "b: 1\n")
	f.wantReport("could not merge: " + ghCfg)
}

func TestWholeFileNoLongerWantedGoesToBackup(t *testing.T) {
	f := newFx(t)
	f.write(keymap, "[]\n")
	f.write(keymapFr, "")
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"keys":{"":"[]\n"},"lines":{"":["[]"]}}}}`, keymap))
	f.sync()
	if f.exists(keymap) {
		t.Error("the whole-file target is still there")
	}
	if m, _ := filepath.Glob(f.path(".local/state/athome/backup/*/" + keymap)); len(m) != 1 {
		t.Errorf("backups = %v, want one", m)
	}
	f.settled()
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

func TestBlankFileRoundTrip(t *testing.T) {
	for in, want := range map[string]string{"": "{\n}\n", "\n  \n": "\n  \n{\n}\n"} { // the object stays: athome removes no container
		f := newFx(t)
		f.write(zedSet, in)
		f.write(zedSetFr, "{\"b\": 2}\n")
		f.sync()
		if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
			t.Fatal(err)
		}
		f.assertFile(zedSet, want)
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

// A line the user changed after athome wrote it is the user's: kept, never
// deleted and never overwritten (R11).
func TestAChangedLineOfAthomeIsTheUsers(t *testing.T) {
	cases := []struct {
		name, rel, frag, in, desired, keys, line, keep string
	}{
		{"toml comment, dropped", starship, starshipFr, "b = 2 # mine\n", "x = 1\n", `{"/b":2}`, "b = 2", "b = 2 # mine"},
		{"yaml comment, dropped", ghCfg, ghFr, "b: 2 # mine\n", "x: 1\n", `{"/b":2}`, "b: 2", "b: 2 # mine"},
		{"jsonc comment, dropped", zedSet, zedSetFr, "{\n  \"b\": /* mine */ 2\n}\n", "{\"x\": 1}\n", `{"/b":2}`, "  \"b\": 2", "\"b\": /* mine */ 2"},
		{"toml 2.0, updated", starship, starshipFr, "b = 2.0\n", "b = 3\n", `{"/b":2}`, "b = 2", "b = 2.0"},
		{"yaml 0x2, updated", ghCfg, ghFr, "b: 0x2\n", "b: 3\n", `{"/b":2}`, "b: 2", "b: 0x2"},
		{"toml comment, updated", starship, starshipFr, "b = 2 # mine\n", "b = 3\n", `{"/b":2}`, "b = 2", "b = 2 # mine"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFx(t)
			if got := f.mergeLines(c.rel, c.frag, c.in, c.desired, c.keys, []string{c.line}); !strings.Contains(got, c.keep) {
				t.Errorf("%s = %q, want the user's line %q kept", c.rel, got, c.keep)
			}
		})
	}
}

// A user line that has the same text as a line athome wrote elsewhere is still
// the user's: the lines athome wrote are recorded per pointer.
func TestLinesAreRecordedPerPointer(t *testing.T) {
	f := newFx(t)
	f.write(starshipFr, "[s]\nx = 1\n[t]\nx = 2\n")
	f.sync()
	f.write(starship, strings.Replace(f.read(starship), "x = 1", "x = 2", 1)) // the user edits /s/x
	f.write(starshipFr, "[s]\nx = 2\n[t]\nx = 2\n")
	f.sync()
	if _, ok := f.keys(starship)["/s/x"]; ok {
		t.Error("the user's value was adopted as athome's")
	}
	f.write(starshipFr, "[s]\nx = 3\n[t]\nx = 2\n")
	f.sync()
	if got := f.read(starship); strings.Contains(got, "x = 3") {
		t.Errorf("the user's line was overwritten: %q", got)
	}
	if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
	f.assertFile(starship, "[s]\nx = 2\n\n[t]\n") // the user's line stays, and so does the table athome made
}

func TestAdoptsOnlyAKeyWrittenLikeTheFragment(t *testing.T) {
	f := newFx(t)
	f.write(starship, "a = 1 # my note\nb = 2\n")
	f.write(starshipFr, "a = 1\nb = 2\n")
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"adopt":true}}}`, starship))
	f.sync()
	f.assertFile(starship, "a = 1 # my note\nb = 2\n")
	f.wantReport("kept your value: /a")
	if _, ok := f.keys(starship)["/a"]; ok {
		t.Error("a key with the user's comment was adopted")
	}
	if _, ok := f.keys(starship)["/b"]; !ok {
		t.Error("a key written like the fragment was not adopted")
	}
}

// The state of a target changes only when its file is written: a write that
// fails leaves the next sync to add the key.
func TestFailedWriteLeavesTheStateAlone(t *testing.T) {
	f := newFx(t)
	f.write(starship, "x = 1\n")
	f.write(starshipFr, "a = 1\n")
	f.write(ghCfg, "z: 1\n")
	f.write(ghFr, "editor: nvim\n")
	dir := f.path(".config/gh")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	err := files.Sync(context.Background(), f.env())
	if err2 := os.Chmod(dir, 0o755); err2 != nil {
		t.Fatal(err2)
	}
	if err == nil {
		t.Skip("the directory is writable anyway (root)")
	}
	f.sync()
	f.assertFile(ghCfg, "z: 1\neditor: nvim\n")
	for _, r := range f.state().Reports {
		if strings.HasPrefix(r, "removed by you") {
			t.Errorf("report %q: the key was never written", r)
		}
	}
}

// A key reported kept is the user's from then on, even when they write it again
// the way athome did.
func TestAKeptKeyStaysTheUsersWhenRewritten(t *testing.T) {
	t.Run("a table where a value is wanted", func(t *testing.T) {
		f := newFx(t)
		f.write(starship, "[t.x]\ny = 1\n")
		f.write(starshipFr, "[t]\nx = 2\n")
		f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"keys":{"/t/x":1},"lines":{"/t/x":["x = 1"]}}}}`, starship))
		f.sync()
		f.write(starship, "[t]\nx = 1\n")
		f.sync()
		f.assertFile(starship, "[t]\nx = 1\n")
	})
	t.Run("flow text where a block list is wanted", func(t *testing.T) {
		f := newFx(t)
		f.write(ghCfg, "l: [b]\n")
		f.write(ghFr, "l:\n  - c\n")
		f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"keys":{"/l":["a"]},"lines":{"/l":["l:","  - a"]}}}}`, ghCfg))
		f.sync()
		f.write(ghCfg, "l:\n  - a\n")
		f.sync()
		f.assertFile(ghCfg, "l:\n  - a\n")
	})
}

func TestAFragmentThatDoesNotParseIsNamed(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "x = 1\n", "a = = 1\n", "", "x = 1\n")
	f.wantReport("could not parse: " + starshipFr)
}

// A map athome emptied can be filled again: a renamed key is written, not kept.
func TestRenamedKeyInAContainerAthomeMade(t *testing.T) {
	cases := []struct{ name, rel, frag, in, first, second, want string }{
		{"toml", starship, starshipFr, "a = 1\n", "[n]\nx = 1\n", "[n]\ny = 1\n", "a = 1\n\n[n]\ny = 1\n"},
		{"yaml", ghCfg, ghFr, "a: 1\n", "n:\n  x: 1\n", "n:\n  y: 1\n", "a: 1\nn:\n  y: 1\n"},
		{"jsonc", zedSet, zedSetFr, "{\n  \"a\": 1\n}\n", "{\"n\": {\"x\": 1}}\n", "{\"n\": {\"y\": 1}}\n", "{\n  \"a\": 1,\n  \"n\": {\n    \"y\": 1\n  }\n}\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFx(t)
			f.write(c.rel, c.in)
			f.write(c.frag, c.first)
			f.sync()
			f.write(c.frag, c.second)
			f.sync()
			f.assertFile(c.rel, c.want)
			for _, r := range f.state().Reports {
				if strings.HasPrefix(r, "kept your value") {
					t.Errorf("report %q: the renamed key is athome's to write", r)
				}
			}
		})
	}
}

// Teardown saves the state of a target once its file is undone, so a later
// failure leaves the others right.
func TestTeardownSavesStatePerTarget(t *testing.T) {
	f := newFx(t)
	f.write(starship, "x = 1\n")
	f.write(starshipFr, "a = 1\n")
	f.write(ghCfg, "z: 1\n")
	f.write(ghFr, "editor: nvim\n")
	f.sync()
	dir := f.path(".config/gh")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	err := files.Unsync(f.home, func(p string) (string, error) { return p, nil })
	if err2 := os.Chmod(dir, 0o755); err2 != nil {
		t.Fatal(err2)
	}
	if err == nil {
		t.Skip("the directory is writable anyway (root)")
	}
	f.assertFile(starship, "x = 1\n")
	f.sync()
	f.assertFile(starship, "x = 1\na = 1\n")
}

// A file athome made, with every key dropped later, goes to backup at teardown.
func TestCreatedFileEmptiedByASyncGoesToBackup(t *testing.T) {
	f := newFx(t)
	f.write(starshipFr, "a = 1\n")
	f.sync()
	f.write(starshipFr, "\n")
	f.sync()
	if err := files.Unsync(f.home, files.NewLazyRun(f.home, fixedClock()).Backup); err != nil {
		t.Fatal(err)
	}
	if f.exists(starship) {
		t.Error("the emptied file athome made is still there")
	}
	if m, _ := filepath.Glob(f.path(".local/state/athome/backup/*/" + starship)); len(m) < 2 {
		t.Errorf("backups = %v, want the file the sync emptied and the one teardown moved", m)
	}
}

// A file athome wrote whole and that was never edited is its own: teardown
// moves it to backup, comments and headers included.
func TestSeededWholeFileGoesToBackup(t *testing.T) {
	f := newFx(t)
	const in = "# athome starship\n\n[character]\n"
	f.write(starship, in)
	if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{starship: sha(in)}}); err != nil {
		t.Fatal(err)
	}
	if err := files.Unsync(f.home, files.NewLazyRun(f.home, fixedClock()).Backup); err != nil {
		t.Fatal(err)
	}
	if f.exists(starship) {
		t.Error("the file athome wrote is still there")
	}
	if m, _ := filepath.Glob(f.path(".local/state/athome/backup/*/" + starship)); len(m) != 1 {
		t.Errorf("backups = %v, want one", m)
	}
}

// A trailing comma the user's append put on a line does not stop the adoption.
func TestAdoptsAKeyWhoseCommaMoved(t *testing.T) {
	f := newFx(t)
	f.write(zedSet, "{\n  \"a\": 1,\n  \"u\": 2\n}\n")
	f.write(zedSetFr, "{\n  \"a\": 1\n}\n")
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"adopt":true}}}`, zedSet))
	f.sync()
	if _, ok := f.keys(zedSet)["/a"]; !ok {
		t.Errorf("the key was not adopted; reports %q", f.state().Reports)
	}
}

func TestAFragmentWithArrayTablesIsRefused(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "x = 1\n", "[[aliases.sc]]\nfetch = \"a\"\n", "", "x = 1\n")
	f.wantReport("could not parse: " + starshipFr)
}

// E1: a value that spans lines takes the file's line ending.
func TestMultilineValueInACRLFFile(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "a = 1\r\n", "b = [\n  1,\n  2,\n]\n", "", "a = 1\r\nb = [\r\n  1,\r\n  2,\r\n]\r\n")
	g := newFx(t)
	g.wantMerge(zedSet, zedSetFr, "{\r\n  \"a\": 1\r\n}\r\n", "{\"b\": [\n  1,\n  2\n]}\n", "", "{\r\n  \"a\": 1,\r\n  \"b\": [\r\n  1,\r\n  2\r\n]\r\n}\r\n")
}

// A whole-file target edited before the upgrade, in CRLF, is reported kept on
// every sync and leaves nothing pending.
func TestEditedCRLFWholeFileStaysReported(t *testing.T) {
	f := newFx(t)
	f.write(keymap, "[{\"x\":1}]\r\n")
	f.write(keymapFr, "[{\"bindings\":{}}]\n")
	if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{keymap: sha("[]\n")}}); err != nil {
		t.Fatal(err)
	}
	f.sync()
	f.assertFile(keymap, "[{\"x\":1}]\r\n")
	f.wantReport("kept your value: ")
	f.settled()
	f.wantReport("kept your value: ")
}
