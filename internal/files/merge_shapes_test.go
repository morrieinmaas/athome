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
