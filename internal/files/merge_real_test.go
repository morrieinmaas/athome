package files

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Every fragment the repo ships merges into an empty file and gives its own
// values back, and a second merge changes nothing.
func TestShippedFragmentsMerge(t *testing.T) {
	for _, sp := range mergeSpecs {
		src := filepath.Join("..", "..", "home", "dot_config", "athome", "files", filepath.Base(filepath.Dir(sp.frag)), filepath.Base(sp.frag))
		frag, err := os.ReadFile(src)
		if err != nil {
			continue // a template: rendered by chezmoi, covered by the e2e run
		}
		t.Run(sp.rel, func(t *testing.T) {
			want, err := sp.c.leaves(frag)
			if err != nil {
				t.Fatalf("fragment does not parse: %v", err)
			}
			m, err := mergeKeys(sp.c, nil, want, nil, nil)
			if err != nil {
				t.Fatalf("merge into an empty file: %v", err)
			}
			got, err := sp.c.leaves(m.data)
			if err != nil {
				t.Fatalf("merged file does not parse: %v\n%s", err, m.data)
			}
			if !reflect.DeepEqual(leafValues(got), leafValues(want)) {
				t.Errorf("merged values differ\n%s", m.data)
			}
			again, err := mergeKeys(sp.c, m.data, want, m.keys, m.sections)
			if err != nil || string(again.data) != string(m.data) || len(again.notes) > 0 {
				t.Errorf("second merge changed the file or reported: %v %q", err, again.notes)
			}
			back, err := mergeKeys(sp.c, m.data, nil, m.keys, m.sections)
			if left, lerr := sp.c.leaves(back.data); err != nil || lerr != nil || len(left) != 0 {
				t.Errorf("undo left %q (%v)", back.data, err)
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
		{tomlCodec, "x = 1", "a = 1\n[t]\nb = 2\n"},
		{tomlCodec, "[t]\nx = 1", "[t]\nb = 2\n[u]\nc = 3\n"},
		{iniCodec, "[s]\nx = 1", "[s]\nb = 2\n[u]\nc = 3\n"},
		{yamlCodec, "x: 1", "a: 1\nm:\n  n: 2\n"},
		{batCodec, "--x=1", "--y=2\n"},
	}
	for _, c := range cases {
		want, err := leavesOf(c.c, []byte(c.frag))
		if err != nil {
			t.Fatal(err)
		}
		m, err := mergeKeys(c.c, []byte(c.in), want, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		back, err := mergeKeys(c.c, m.data, nil, m.keys, m.sections)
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
	m, err := mergeKeys(panicking{tomlCodec}, []byte("a = 1\n"), want, nil, nil)
	if err == nil || len(m.data) != 0 || mergeFailure("f", err) != "could not merge: f: editing panicked: boom" {
		t.Errorf("mergeKeys = %v, %v", m, err)
	}
}

// A codec that damages the file is caught by the engine, whatever the codec.
type damaging struct {
	codec
	emptyOnSet, changeUser bool
}

func (d damaging) set([]byte, leaf) ([]byte, error) {
	if d.emptyOnSet {
		return nil, nil
	}
	return []byte("a = 1\nuser = 99\n"), nil
}

func TestPostConditionCatchesADamagingCodec(t *testing.T) {
	want := []leaf{{ptr: "/a", val: 2.0, raw: "2"}}
	keys := map[string]any{"/a": 1.0}
	for _, d := range []damaging{{codec: tomlCodec, emptyOnSet: true}, {codec: tomlCodec, changeUser: true}} {
		m, err := mergeKeys(d, []byte("a = 1\nuser = 1\n"), want, keys, nil)
		if err == nil || m.data != nil {
			t.Errorf("%+v: mergeKeys = %q, %v; want an error and no data", d, m.data, err)
		}
	}
}
