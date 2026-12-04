package files_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
)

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
	f.setState(fmt.Sprintf(`{"version":1,"targets":{%q:{"created":false,"keys":{"":"[]\n"},"lines":{"":["[]"]}}}}`, keymap))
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

// A list/scalar flip rewrites the entry where it is, whatever is around it.
func TestYAMLFlipInPlace(t *testing.T) {
	cases := []struct{ name, in, desired, keys, want string }{
		{"only entry of its map", "git:\n  paging:\n    - x\n", "git:\n  paging: y\n", `{"/git/paging":["x"]}`, "git:\n  paging: y\n"},
		{"flow text before it", "z: 1\nn:\n  y: [1]\n  l: x\n", "n:\n  l:\n    - a\n", `{"/n/l":"x"}`, "z: 1\nn:\n  y: [1]\n  l:\n    - a\n"},
		{"block scalar ends the file", "a: |\n  x\nb: 1", "b:\n  - q\n", `{"/b":1}`, "a: |\n  x\nb:\n  - q"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFx(t)
			f.wantMerge(ghCfg, ghFr, c.in, c.desired, c.keys, c.want)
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

// An object athome made keeps the user's comment in it when the key goes.
func TestJSONCCommentInAnEmptiedObjectStays(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  \"k\": 1\n}\n", "{\"n\": {\"x\": 1}}\n", "", "{\n  \"k\": 1,\n  \"n\": {\n    \"x\": 1\n  }\n}\n")
	f.write(zedSet, "{\n  \"k\": 1,\n  \"n\": {\n    \"x\": 1\n    // my note\n  }\n}\n")
	f.write(zedSetFr, "{}\n")
	f.sync()
	if got := f.read(zedSet); !strings.Contains(got, "// my note") {
		t.Errorf("the user's comment is gone: %q", got)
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

func TestTOMLArrayTableSurvivesTeardown(t *testing.T) {
	f := newFx(t)
	const in = "[[aliases]]\nx = 1\n"
	f.wantMerge(starship, starshipFr, in, "b = 2\n", "", "b = 2\n"+in)
	if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
	f.assertFile(starship, in)
}

// The root object athome made in a blank file stays while it holds the user's
// comments.
func TestJSONCRootKeepsTheUsersComments(t *testing.T) {
	for _, edit := range []func(string) string{
		func(s string) string { return strings.Replace(s, "\n}", "\n  // mine\n}", 1) },
		func(s string) string { return s + "// after\n" },
	} {
		f := newFx(t)
		f.write(zedSetFr, "{\"b\": 2}\n")
		f.sync()
		f.write(zedSet, edit(f.read(zedSet)))
		if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
			t.Fatal(err)
		}
		got := f.read(zedSet)
		if !strings.Contains(got, "// mine") && !strings.Contains(got, "// after") || strings.Contains(got, `"b"`) {
			t.Errorf("after teardown = %q, want the comment kept and b gone", got)
		}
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

func TestYAMLFlipKeepsItsPlace(t *testing.T) {
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "n:\n  l: x\n  z: 1\n", "n:\n  l:\n    - a\n  z: 1\n", `{"/n/l":"x"}`, "n:\n  l:\n    - a\n  z: 1\n")
}

func TestINIRepeatedSectionIsUnparsable(t *testing.T) {
	f := newFx(t)
	const in = "[s]\na = 1\n[s]\nb = 2\n"
	f.wantMerge(matter, matterFr, in, "[t]\nc = 3\n", "", in)
	f.wantReport("could not parse: " + matter)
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

// A map athome emptied in one sync is filled again in a later one.
func TestEmptiedYAMLMapIsFilledInALaterSync(t *testing.T) {
	f := newFx(t)
	f.write(ghCfg, "a: 1\n")
	for _, frag := range []string{"n:\n  x: 1\n", "z: 1\n", "n:\n  y: 1\n"} {
		f.write(ghFr, frag)
		f.sync()
	}
	f.assertFile(ghCfg, "a: 1\nn:\n  y: 1\n")
	for _, r := range f.state().Reports {
		t.Errorf("report %q", r)
	}
}

// A comment on a member's line stays on it when a member is added after it or
// dropped below it.
func TestJSONCLineCommentSurvivesAnAddAndADrop(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  \"a\": 1 // mine\n}\n", "{\"b\": 2}\n", "", "{\n  \"a\": 1, // mine\n  \"b\": 2\n}\n")
	f.write(zedSetFr, "{}\n")
	f.sync()
	f.assertFile(zedSet, "{\n  \"a\": 1 // mine\n}\n")

	g := newFx(t)
	g.wantMerge(zedSet, zedSetFr, "{\n  \"a\": 1, // mine\n}\n", "{\"b\": 2}\n", "", "{\n  \"a\": 1, // mine\n  \"b\": 2,\n}\n")
	g.write(zedSetFr, "{}\n")
	g.sync()
	g.assertFile(zedSet, "{\n  \"a\": 1, // mine\n}\n")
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

// R13: a YAML key with no value is an empty map, as `{}` is in JSONC.
func TestYAMLKeyWithNoValueIsAnEmptyMap(t *testing.T) {
	t.Run("filled again after teardown", func(t *testing.T) {
		f := newFx(t)
		f.write(lazygit, "# athome\n")
		f.write(lazygitFr, "gui:\n  showIcons: true\n")
		f.sync()
		f.assertFile(lazygit, "# athome\ngui:\n  showIcons: true\n")
		if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
			t.Fatal(err)
		}
		f.assertFile(lazygit, "# athome\ngui:\n")
		f.sync()
		f.assertFile(lazygit, "# athome\ngui:\n  showIcons: true\n")
	})
	t.Run("renamed after the user deleted a sibling", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(lazygit, lazygitFr, "gui:\n  theme: x\n", "gui:\n  showIcons: true\n", "", "gui:\n  theme: x\n  showIcons: true\n")
		f.write(lazygit, "gui:\n  showIcons: true\n")
		f.write(lazygitFr, "gui:\n  nerdFonts: true\n")
		f.sync()
		f.assertFile(lazygit, "gui:\n  nerdFonts: true\n")
	})
	t.Run("a value wanted where the user has none", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "editor:\n", "editor: nvim\n", "", "editor:\n")
		f.wantReport("kept your value: /editor")
	})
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

// The shipped fastfetch file has objects on one line. Seeded untouched, those
// keys are the user's (R11): nothing aborts, on sync or teardown, and the other
// keys still merge.
func TestSeededFileWithOneLineObjects(t *testing.T) {
	shipped, err := os.ReadFile("../../home/dot_config/athome/files/fastfetch/config.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	f := newFx(t)
	f.write(".config/fastfetch/config.jsonc", string(shipped))
	if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{".config/fastfetch/config.jsonc": sha(string(shipped))}}); err != nil {
		t.Fatal(err)
	}
	next := strings.NewReplacer(`"small"`, `"big"`, `"arch"`, `"gentoo"`, "json_schema.json", "schema2.json").Replace(string(shipped))
	f.write(".config/athome/files/fastfetch/config.jsonc", next)
	f.sync()
	got := f.read(".config/fastfetch/config.jsonc")
	if !strings.Contains(got, "schema2.json") || strings.Contains(got, `"big"`) || strings.Contains(got, "gentoo") {
		t.Errorf("the one-line keys must stay and the others merge:\n%s", got)
	}
	f.wantReport("kept your value: /logo/type")
	f.wantReport("kept your value: /logo/source")
	if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
}

func TestJSONCCRLFLineCommentOnTheLastMember(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\r\n  \"a\": 1 // mine\r\n}\r\n", "{\"b\": 2}\n", "", "{\r\n  \"a\": 1, // mine\r\n  \"b\": 2\r\n}\r\n")
}

// R14: only a line that holds one value and no brace of a container is athome's.
// The untouched shipped fastfetch file, synced and torn down, has no line
// rewritten, and a re-sync after that is not stuck.
func TestShippedFastfetchTeardownRewritesNoLine(t *testing.T) {
	const rel = ".config/fastfetch/config.jsonc"
	shipped, err := os.ReadFile("../../home/dot_config/athome/files/fastfetch/config.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	f := newFx(t)
	f.write(rel, string(shipped))
	f.write(".config/athome/files/fastfetch/config.jsonc", string(shipped))
	if err := files.Migrate(f.env(), files.MigrateInput{LastRender: map[string]string{rel: sha(string(shipped))}}); err != nil {
		t.Fatal(err)
	}
	f.sync()
	f.assertFile(rel, string(shipped))
	if err := files.Unsync(f.home, files.NewLazyRun(f.home, fixedClock()).Backup); err != nil {
		t.Fatal(err)
	}
	if f.exists(rel) {
		whole := strings.Split(string(shipped), "\n")
		for _, line := range strings.Split(strings.TrimSpace(f.read(rel)), "\n") {
			if !slices.ContainsFunc(whole, func(w string) bool { return strings.TrimRight(w, ", ") == strings.TrimRight(line, ", ") }) {
				t.Errorf("teardown rewrote a line: %q", line)
			}
		}
	}
	f.sync()
	for _, r := range f.state().Reports {
		if strings.HasPrefix(r, "could not") {
			t.Errorf("a re-sync is stuck: %q", r)
		}
	}
}

func TestJSONCBlockCommentRunningPastTheLine(t *testing.T) {
	f := newFx(t)
	const in = "{\n  \"a\": 1 /* off:\n  \"b\": 2 */\n}\n"
	f.wantMerge(zedSet, zedSetFr, in, "{\"c\": 3}\n", "", in)
	f.wantReport("kept your value: /c")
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
