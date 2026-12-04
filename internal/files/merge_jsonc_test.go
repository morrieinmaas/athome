package files_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
)

// JSONC: comments, one-line objects, braces.

func TestJSONCBOM(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "\xef\xbb\xbf{\n  \"a\": 1\n}\n", "{\"b\": 2}\n", "", "\xef\xbb\xbf{\n  \"a\": 1,\n  \"b\": 2\n}\n")
}

func TestJSONCProbes(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  \"a\": 1\n  /* tail\n  */\n}\n", "{\"b\": 2}\n", "", "{\n  \"a\": 1,\n  \"b\": 2\n  /* tail\n  */\n}\n")

	g := newFx(t)
	const in = "{\"a\": {\"b\": 1, \"b\": 2}}\n"
	g.wantMerge(zedSet, zedSetFr, in, "{\"c\": 3}\n", "", in)
	g.wantReport("could not parse: " + zedSet)
}

func TestJSONCCommentBeforeMemberRoundTrip(t *testing.T) {
	f := newFx(t)
	const in = "{\n  /* c */ \"a\": 1\n}\n"
	f.wantMerge(zedSet, zedSetFr, in, "{\"b\": 2}\n", "", "{\n  /* c */ \"a\": 1,\n  \"b\": 2\n}\n")
	f.write(zedSetFr, "{}\n")
	f.sync()
	f.assertFile(zedSet, in)
}

func TestJSONCDroppedMemberKeepsTheNewlineAfterAComment(t *testing.T) {
	f := newFx(t)
	f.wantMerge(zedSet, zedSetFr, "{\n  \"a\": 1,\n  // note\n  \"b\": 2,\n  \"c\": 3\n}\n", "{\"a\": 1}\n", `{"/a":1,"/b":2}`, "{\n  \"a\": 1,\n  // note\n  \"c\": 3\n}\n")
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
	f.assertFile(".config/fastfetch/config.jsonc", next) // untouched since athome wrote it: the fragment replaces it
	if pending, err := files.Pending(f.env()); err != nil || pending {
		t.Errorf("Pending after the upgrade sync = %v, %v; want false", pending, err)
	}
	before := f.read(".local/state/athome/files/state.json")
	f.sync()
	if after := f.read(".local/state/athome/files/state.json"); after != before {
		t.Errorf("a second sync changed the state:\n%s\n%s", before, after)
	}
	again := strings.NewReplacer(`"big"`, `"huge"`, `"gentoo"`, `"nix"`, "schema2.json", "schema3.json").Replace(next)
	f.write(".config/athome/files/fastfetch/config.jsonc", again)
	f.sync()
	got := f.read(".config/fastfetch/config.jsonc")
	if !strings.Contains(got, "schema3.json") || strings.Contains(got, `"huge"`) || strings.Contains(got, `"nix"`) {
		t.Errorf("the one-line keys must stay and the others merge:\n%s", got)
	}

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
