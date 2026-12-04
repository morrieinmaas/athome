package files

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// shippedFragment is a fragment as chezmoi renders it, or false when it is a
// template and chezmoi is not installed.
func shippedFragment(t *testing.T, sp mergeSpec) ([]byte, bool) {
	t.Helper()
	src := filepath.Join("..", "..", "home", "dot_config", "athome", "files", filepath.Base(filepath.Dir(sp.frag)), filepath.Base(sp.frag))
	if b, err := os.ReadFile(src); err == nil {
		return b, true
	}
	tmpl, err := os.ReadFile(src + ".tmpl")
	if err != nil {
		t.Fatalf("no fragment for %s: %v", sp.rel, err)
	}
	if _, err := exec.LookPath("chezmoi"); err != nil {
		return nil, false
	}
	cfg := filepath.Join(t.TempDir(), "chezmoi.toml")
	data := "[data]\n  machineType = \"personal\"\n  matterhorn_host = \"h\"\n  matterhorn_user = \"u\"\n  contextColors = {}\n"
	if err := os.WriteFile(cfg, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("chezmoi", "--source", filepath.Join("..", "..", "home"), "--config", cfg, "execute-template")
	cmd.Stdin = bytes.NewReader(tmpl)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("chezmoi cannot render %s: %v", src, err)
	}
	return out, true
}

// sameValues is true when two files hold the same values by the independent
// decoder of their format; a format with none is compared by the codec's values.
func sameValues(t *testing.T, c codec, a, b []byte) bool {
	t.Helper()
	if r, ok := c.(referenced); ok {
		da, errA := r.reference(a)
		db, errB := r.reference(b)
		if !errors.Is(errA, errNoReference) {
			if errA != nil || errB != nil {
				t.Fatalf("the reference decoder fails: %v %v", errA, errB)
			}
			return reflect.DeepEqual(da, db)
		}
	}
	la, _ := c.leaves(a)
	lb, _ := c.leaves(b)
	return reflect.DeepEqual(leafValues(la), leafValues(lb))
}

// Every fragment the repo ships, templates rendered, merges into an empty file
// and gives its own values back as the independent decoder reads them, and a
// second merge changes nothing.
func TestShippedFragmentsMerge(t *testing.T) {
	for _, sp := range mergeSpecs {
		t.Run(sp.rel, func(t *testing.T) {
			frag, ok := shippedFragment(t, sp)
			if !ok {
				t.Skip("a template, and chezmoi is not installed")
			}
			want, err := fragmentLeaves(sp.c, frag)
			if err != nil {
				t.Fatalf("fragment is refused: %v", err)
			}
			m, err := mergeKeys(sp.c, nil, want, record{})
			if err != nil {
				t.Fatalf("merge into an empty file: %v", err)
			}
			if !sameValues(t, sp.c, frag, m.data) {
				t.Errorf("merged values differ from the fragment's\n%s", m.data)
			}
			again, err := mergeKeys(sp.c, m.data, want, m.record)
			if err != nil || string(again.data) != string(m.data) || len(again.notes) > 0 {
				t.Errorf("second merge changed the file or reported: %v %q", err, again.notes)
			}
			back, err := mergeKeys(sp.c, m.data, nil, m.record)
			left, lerr := sp.c.leaves(back.data)
			for _, w := range want {
				if slices.ContainsFunc(left, func(l leaf) bool { return l.ptr == w.ptr }) {
					t.Errorf("undo left %s in %q (%v %v)", w.ptr, back.data, err, lerr)
				}
			}
		})
	}
}

// A file with no final line ending gets it back after athome's keys are removed.
func TestNoFinalNewlineRoundTrip(t *testing.T) {
	cases := []struct {
		c        codec
		in, frag string
	}{
		{tomlCodec, "x = 1", "a = 1\n"},
		{tomlCodec, "[t]\nx = 1", "[t]\nb = 2\n"},
		{iniCodec, "[s]\nx = 1", "[s]\nb = 2\n"},
		{yamlCodec, "x: 1", "a: 1\n"},
		{batCodec, "--x=1", "--y=2\n"},
	}
	for _, c := range cases {
		want, err := leavesOf(c.c, []byte(c.frag))
		if err != nil {
			t.Fatal(err)
		}
		m, err := mergeKeys(c.c, []byte(c.in), want, record{})
		if err != nil {
			t.Fatal(err)
		}
		back, err := mergeKeys(c.c, m.data, nil, m.record)
		if err != nil || string(back.data) != c.in {
			t.Errorf("%q + %q: merged %q, undone %q (%v)", c.in, c.frag, m.data, back.data, err)
		}
	}
}

func TestYAMLDoubleQuotedEscapes(t *testing.T) {
	ls, err := yamlCodec.leaves([]byte("a: \"x\\t\\u00e9\\x41\"\n"))
	if err != nil || len(ls) != 1 || ls[0].val != "x\té"+"A" {
		t.Errorf("leaves = %v, %v", ls, err)
	}
}

type panicking struct{ codec }

func (panicking) add([]byte, leaf) ([]byte, string, error) { panic("boom") }

func TestCodecPanicLeavesTheFileAlone(t *testing.T) {
	want := []leaf{{ptr: "/b", val: 2.0, raw: "2"}}
	m, err := mergeKeys(panicking{tomlCodec}, []byte("a = 1\n"), want, record{})
	if err == nil || len(m.data) != 0 || mergeFailure("f", err) != "could not merge: f: editing panicked: boom" {
		t.Errorf("mergeKeys = %v, %v", m, err)
	}
}

// meddling is a codec that also damages the file when it edits: the engine's
// post-condition must refuse whatever the codec does.
type meddling struct {
	codec
	onSet, onDel, onAdd func([]byte) []byte
}

func (d meddling) set(data []byte, l leaf) ([]byte, error) {
	out, err := d.codec.set(data, l)
	return d.onSet(out), err
}

func (d meddling) del(data []byte, ptr string) ([]byte, error) {
	out, err := d.codec.del(data, ptr)
	return d.onDel(out), err
}

func (d meddling) add(data []byte, l leaf) ([]byte, string, error) {
	out, created, err := d.codec.add(data, l)
	if d.onAdd != nil {
		out = d.onAdd(out)
	}
	return out, created, err
}

// reference passes the wrapped codec's independent decoder through.
func (d meddling) reference(data []byte) (any, error) { return d.codec.(referenced).reference(data) }

func identity(b []byte) []byte { return b }

func TestPostConditionRefusesADamagingCodec(t *testing.T) {
	const in = "a = 1\nkeep = 5\nuser = 7\n"
	one, two := []leaf{{ptr: "/a", val: norm(2), raw: "2"}}, []leaf(nil)
	cases := []struct {
		name  string
		codec meddling
		want  []leaf
		keys  map[string]any
	}{
		{"a delete that wipes the file on a re-sync drop", meddling{codec: tomlCodec, onSet: identity, onDel: func([]byte) []byte { return nil }}, two, map[string]any{"/a": norm(1)}},
		{"a delete that wipes the file on teardown", meddling{codec: tomlCodec, onSet: identity, onDel: func([]byte) []byte { return nil }}, nil, map[string]any{"/a": norm(1)}},
		{"a set that also changes a kept user key", meddling{codec: tomlCodec, onSet: func(b []byte) []byte { return bytes.Replace(b, []byte("user = 7"), []byte("user = 8"), 1) }, onDel: identity}, one, map[string]any{"/a": norm(1)}},
		{"damage to an unchanged recorded key", meddling{codec: tomlCodec, onSet: func(b []byte) []byte { return bytes.Replace(b, []byte("keep = 5"), []byte("keep = 6"), 1) }, onDel: identity}, append(one, leaf{ptr: "/keep", val: norm(5), raw: "5"}), map[string]any{"/a": norm(1), "/keep": norm(5)}},
	}
	for _, c := range cases {
		m, err := mergeKeys(c.codec, []byte(in), c.want, record{keys: c.keys, lines: ownedBy(c.keys, in)})
		if err == nil || m.data != nil {
			t.Errorf("%s: mergeKeys = %q, %v; want an error and no data", c.name, m.data, err)
		}
	}
}

// Values are compared by their digits and bytes, not through float64 or UTF-8.
func TestComparisonKeepsDigitsAndBytes(t *testing.T) {
	want := []leaf{{ptr: "/a", val: norm(1), raw: "1"}}
	m, err := mergeKeys(tomlCodec, []byte("a = 9007199254740993\n"), want, record{keys: map[string]any{"/a": norm(9007199254740992)}, lines: map[string][]string{"/a": {"a = 9007199254740992"}}})
	if err != nil || string(m.data) != "a = 9007199254740993\n" || len(m.notes) != 1 {
		t.Errorf("big integer: %q %v %v, want kept", m.data, m.notes, err)
	}
	want = []leaf{{ptr: "/s/a", val: "z", raw: "z"}}
	m, err = mergeKeys(iniCodec, []byte("[s]\na = \xff\n"), want, record{keys: map[string]any{"/s/a": "\xfe"}, lines: map[string][]string{"/s/a": {"a = \xfe"}}})
	if err != nil || string(m.data) != "[s]\na = \xff\n" || len(m.notes) != 1 {
		t.Errorf("invalid UTF-8: %q %v %v, want kept", m.data, m.notes, err)
	}
	want = []leaf{{ptr: "/a", val: norm(1), raw: "1"}}
	m, err = mergeKeys(jsoncCodec, []byte("{\n  \"a\": 9007199254740993\n}\n"), want, record{keys: map[string]any{"/a": norm(9007199254740992)}, lines: map[string][]string{"/a": {"  \"a\": 9007199254740992"}}})
	if err != nil || string(m.data) != "{\n  \"a\": 9007199254740993\n}\n" || len(m.notes) != 1 {
		t.Errorf("JSONC big integer: %q %v %v, want kept", m.data, m.notes, err)
	}
}

// A YAML flow value has no source text of its own to compare; the reference
// decoder sees the change.
func TestPostConditionSeesAChangedFlowValue(t *testing.T) {
	c := meddling{codec: yamlCodec, onSet: identity, onDel: identity}
	c.onAdd = func(b []byte) []byte { return bytes.Replace(b, []byte("[1, 2]"), []byte("[1, 3]"), 1) }
	m, err := mergeKeys(c, []byte("a: [1, 2]\n"), []leaf{{ptr: "/b", val: norm(2), raw: "2"}}, record{})
	if err == nil || m.data != nil {
		t.Errorf("mergeKeys = %q, %v; want an error and no data", m.data, err)
	}
}

func TestDiffLines(t *testing.T) {
	for _, c := range [][2]string{{"a b c", "a x c"}, {"a b c", "b c"}, {"a b c", "a b c d"}, {"", "a"}, {"a", ""}, {"a b c d e", "b d f"}, {"a a a", "a a"}, {"x", "x"}} {
		a, b := strings.Fields(c[0]), strings.Fields(c[1])
		del, ins, ok := diffLines(a, b)
		if !ok {
			t.Fatalf("%q -> %q: gave up", c[0], c[1])
		}
		var kept, common []string
		for i, l := range a {
			if !slices.Contains(del, i) {
				kept = append(kept, l)
			}
		}
		for i, l := range b {
			if !slices.Contains(ins, i) {
				common = append(common, l)
			}
		}
		if !slices.Equal(kept, common) {
			t.Errorf("%q -> %q: the lines a keeps %q are not the lines b keeps %q", c[0], c[1], kept, common)
		}
	}
}

// ownedBy says every recorded pointer's lines are the lines of the file.
func ownedBy(keys map[string]any, file string) map[string][]string {
	lines := map[string][]string{}
	for p := range keys {
		lines[p] = splitLines([]byte(file))
	}
	return lines
}
