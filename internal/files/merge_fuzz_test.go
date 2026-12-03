package files

import (
	"bytes"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// fuzzRoundTrip is the property every codec keeps, for any file, checked here
// without the engine's own guard: merging a fixed fragment in either fails and
// leaves the file alone, or gives a file the codec still reads with every value
// of the user's in place (same source text) and every recorded key in the file.
// Then the user edits or deletes one recorded key (mode 1, 2), a second merge
// brings a changed fragment (new values, list/scalar flips, dropped keys) and
// must keep the user's edit; and undoing the merges keeps the user's values, and
// without a user edit gives the original bytes back. It never panics.
func fuzzRoundTrip(t *testing.T, c codec, first, second string, in []byte, mode uint8) {
	frag := func(text string) []leaf {
		ls, err := leavesOf(c, []byte(text))
		if err != nil {
			t.Fatalf("the fragment does not parse: %v", err)
		}
		return ls
	}
	before, err := leavesOf(c, in)
	if err != nil {
		return // reported unparsable and left alone
	}
	read := func(data []byte) map[string]leaf {
		t.Helper()
		got, err := leavesOf(c, data)
		if err != nil {
			t.Fatalf("file does not parse: %v\nin  %q\nout %q", err, in, data)
		}
		out := map[string]leaf{}
		for _, l := range got {
			out[l.ptr] = l
		}
		return out
	}
	// userIntact: what the file held at the start is there, unless athome's,
	// compared with the reference decoder (the source text for a format without
	// one), never with the codec's own scanner.
	refOf := func(data []byte) (any, bool) {
		r, ok := c.(referenced)
		if !ok {
			return nil, false
		}
		v, err := r.reference(data)
		if errors.Is(err, errNoReference) {
			return nil, false
		}
		if err != nil {
			t.Fatalf("the reference decoder rejects a file the codec reads: %v\n%q", err, data)
		}
		return v, true
	}
	refBefore, hasRef := refOf(in)
	_, json := c.(jsoncC)
	lineKey := func(l string) string {
		if json {
			return strings.TrimRight(l, ", \t")
		}
		return l
	}
	// keptLines is the line rule: every line the file started with is still there.
	keptLines := func(data []byte) {
		t.Helper()
		have := map[string]int{}
		for _, l := range splitLines(data) {
			have[lineKey(l)]++
		}
		for _, l := range splitLines(in) {
			if k := lineKey(l); !blankLine(l) {
				if have[k]--; have[k] < 0 {
					t.Fatalf("the user's line %q is gone\nin  %q\nout %q", l, in, data)
				}
			}
		}
	}
	userIntact := func(data []byte, ours ...map[string]any) {
		t.Helper()
		keptLines(data)
		got := read(data)
		refAfter, _ := refOf(data)
	next:
		for _, l := range before {
			for _, o := range ours {
				if _, is := o[l.ptr]; is {
					continue next
				}
			}
			o, there := got[l.ptr]
			if !there && isEmptyMap(l.val) && slices.ContainsFunc(slices.Collect(maps.Keys(got)), func(p string) bool { return strings.HasPrefix(p, l.ptr+"/") }) {
				continue // an empty object that was filled
			}
			same := there && (hasRef || o.raw == l.raw) // the source text, where no decoder reads the value
			if hasRef {
				bv, bok := refAt(refBefore, l.ptr)
				av, aok := refAt(refAfter, l.ptr)
				same = same && bok == aok && reflect.DeepEqual(bv, av)
			}
			if !same {
				t.Fatalf("user value %s changed\nin  %q\nout %q", l.ptr, in, data)
			}
		}
	}
	recorded := func(data []byte, keys, prev map[string]any) {
		t.Helper()
		got := read(data)
		for p, v := range keys {
			if o, there := got[p]; !reflect.DeepEqual(prev[p], v) && (!there || !reflect.DeepEqual(o.val, v)) {
				t.Fatalf("recorded %s = %v is not in the file\nin  %q\nout %q", p, v, in, data)
			}
		}
	}
	m, err := mergeKeys(c, in, frag(first), record{})
	if err != nil {
		return // a failed merge writes nothing
	}
	userIntact(m.data, m.keys)
	recorded(m.data, m.keys, nil)
	data, edited := m.data, ""
	var editedLeaf leaf
	var editedRef any
	if mode%3 != 0 && len(m.keys) > 0 {
		ptr := slices.Sorted(maps.Keys(m.keys))[0]
		if out, ok := userEdit(c, data, ptr, mode%3 == 2); ok {
			data, edited, editedLeaf = out, ptr, read(out)[ptr]
			if hasRef {
				doc, _ := refOf(out)
				editedRef, _ = refAt(doc, ptr)
			}
		}
	}
	// editKept: what the user edited stays as they left it: the value, the lines,
	// and what the reference decoder reads; a deleted key stays deleted.
	editKept := func(after []byte) {
		t.Helper()
		if edited == "" {
			return
		}
		o, there := read(after)[edited]
		if there != (mode%3 == 1) {
			t.Fatalf("the user's edit of %s (mode %d) was undone\nin  %q\nout %q", edited, mode, in, after)
		}
		if !there {
			return
		}
		have := map[string]int{}
		for _, l := range splitLines(after) {
			have[lineKey(l)]++
		}
		for _, l := range splitLines([]byte(editedLeaf.text)) {
			if have[lineKey(l)]--; have[lineKey(l)] < 0 {
				t.Fatalf("the user's edited line %q of %s is gone\nin  %q\nout %q", l, edited, in, after)
			}
		}
		if doc, _ := refOf(after); hasRef {
			if v, _ := refAt(doc, edited); !reflect.DeepEqual(v, editedRef) {
				t.Fatalf("the user's edited value of %s changed to %v\nin  %q\nout %q", edited, v, in, after)
			}
		} else if o.raw != editedLeaf.raw {
			t.Fatalf("the user's edited value of %s changed\nin  %q\nout %q", edited, in, after)
		}
	}
	last := merged{data: data, record: m.record}
	if m2, err := mergeKeys(c, data, frag(second), m.record); err == nil {
		userIntact(m2.data, m.keys, m2.keys)
		recorded(m2.data, m2.keys, m.keys)
		editKept(m2.data)
		last = m2
	}
	back, err := mergeKeys(c, last.data, nil, last.record)
	if err != nil {
		t.Fatalf("undo failed: %v\nin  %q\nmid %q", err, in, last.data)
	}
	userIntact(back.data)
	editKept(back.data)
	if edited == "" && !bytes.Equal(back.data, in) {
		t.Fatalf("undo gave %q\nin  %q\nmid %q", back.data, in, last.data)
	}
}

// userEdit changes (or deletes) one recorded key the way a user would.
func userEdit(c codec, data []byte, ptr string, remove bool) ([]byte, bool) {
	if remove {
		out, err := c.del(data, ptr)
		return out, err == nil
	}
	raw := "99"
	if c == batCodec { // a flag's line, keeping its name; a repeatable flag's name is more than the flag
		if len(ptrParts(ptr)) > 1 {
			return nil, false
		}
		raw = ptrParts(ptr)[0] + "=99"
	}
	out, err := c.set(data, leaf{ptr: ptr, raw: raw})
	return out, err == nil
}

func fuzzCodec(f *testing.F, c codec, first, second string, seeds []string) {
	for _, s := range seeds {
		for mode := uint8(0); mode < 3; mode++ {
			f.Add([]byte(s), mode)
		}
	}
	f.Fuzz(func(t *testing.T, in []byte, mode uint8) { fuzzRoundTrip(t, c, first, second, in, mode) })
}

func FuzzMergeRoundTripTOML(f *testing.F) {
	fuzzCodec(f, tomlCodec, "b = 2\n[t]\nx = [1, 2]\np = \"s\"\n[u.v]\ny = \"s\"\n", "b = \"two\"\n[t]\nx = 5\np = [1]\n[w]\nq = 1\n", []string{
		"a = 1 # c\nb = \"x\" # d\n",
		"[t]\r\na = 1 # c\r\n",
		"a = [\n  1, # one\n  2,\n]\n",
		"a.b = 1\n",
		"[t]\nx.y = 1\nz = 2\n",
		"a = 1\r\n[t]\r\nx = 1",
		"\xef\xbb\xbfa = 1\n",
		"a = 1 # c\n",
		"a.x = 1\n",
		"a = {x = 1}\n",
		"a = {}\n",
		"s = \"\"\"\nhi\n\"\"\"\n",
		"\"büro\" = 1\n",
		"",
		"# hi\n",
		"# about t\n[t]\nx = 1\n",
		"[a.b]\nx = 1\n",
		"[[a]]\nx = 1\n",
		"[t]\nx = 1\n# end of t\n\n[u]\n",
		"x = 1",
		"[a]\nx = 1\n",
		"a = 1\n",
		"theme = \"x\"\n[a]\nb = 1\n",
		"[a]\nb = 1\n\n[c]\n",
		"x = [\n  1,\n  2, # two\n]\ny = 1\n",
		"a = = 1\n",
		"name = \"büro-π\" # ✓\n",
	})
}

func FuzzMergeRoundTripYAML(f *testing.F) {
	fuzzCodec(f, yamlCodec, "b: 2\nn:\n  y: 1\n  p: x\n  l:\n    - a\n    - b\n", "b: two\nn:\n  y: 3\n  p:\n    - q\n  l: x\nm:\n  k: 1\n", []string{
		"a: 1 # c\nb: 'x' # d\n",
		"a: # c\n",
		"a:\n  - 1\nz: 1\n",
		"a: 1\nz: 1\n",
		"n:\n    l:\n      - a: 1\n        b: 2\n    z: 1\n",
		"a: |\n  x\n  y\nz: 1\n",
		"# about a\na: 1\nz: 1\n",
		"k: [a, # x ]\n  b]\nz: 1\n",
		"a: 1",
		"a: 1\r\nn:\r\n  x: 1\r\n",
		"\xef\xbb\xbfa: 1\n",
		"\xef\xbb\xbfn:\n  x: 1\n",
		"ünï: π # ✓\nn:\n  ä: 1\n",
		"",
		"# hi\n",
		"---\na: 1\n",
		"a: 1\n...\n",
		"a: 1\n---\nb: 1\n",
		"n: {x: 1}\n",
		"{a: 1}\n",
		"n:\n    x: 1\n",
		"l:\n- a\n- b\nz: 1\n",
		"n:\n  x: 1\n  # last\nz: 1\n",
		"n:\n  s: |\n    hi\n\n  # c\nz: 1\n",
		"n:\n  s: |+\n    hi\n\nz: 1\n",
		"n:\nz: 1\n",
		"a: 1\n",
		"k: [a, # x ]\n  b]\n",
		"\"a b\": 1\n",
		"a: [it's, b]\n",
		"a: {k: don't}\n",
		"a: [x, # it's\n  b]\n",
		"a: 'it''s # x' # c\n",
		"editor : vim\n",
		"a: .nan\n",
		"a: |\n  x\n  # kept\nb: 1\n",
		"a:\n  b: 1\n  b: 2\n",
		"gui:\n  a: 1\n",
		"gui: 1\n",
		"l:\n  - a: 1\n    a: 2\n",
		"git_protocol: https\nprompt: enabled\n",
		"aliases:\n  - a: 1\n",
	})
}

func FuzzMergeRoundTripJSONC(f *testing.F) {
	fuzzCodec(f, jsoncCodec, "{\"b\": 2, \"n\": {\"x\": 1, \"m\": {\"z\": [1]}}}", "{\"b\": \"two\", \"n\": {\"x\": [2], \"m\": 1}, \"k\": {}}", []string{
		"{\n  \"a\": 1, // c\n  \"b\": 2\n}\n",
		"{\n  // about a\n  \"a\": 1,\n  \"b\": 2\n}\n",
		"{\n  \"a\": 1 // c\n}\n",
		"{\"a\": [1, /* keep */ 2]}",
		"{\n  \"a\": 1\n}\n",
		"{\n  /* c */ \"a\": 1\n}\n",
		"{\n  \"a\": 1, // c\n}\n",
		"{}\n",
		"{\n}\n",
		"",
		"{\r\n  \"a\": 1\r\n}\r\n",
		"{\n  \"n\": {}\n}\n",
		"{\"ä\": \"π\"}",
		"{\n\t\"a\": 1\n}\n",
		"{\n  \"a\": 1\n  // tail\n}\n",
		"{\"a\\/b\": 1}",
		"{\n  \"a\": 1\n  /* tail\n  */\n}\n",
		"{\"a\": {\"b\": 1, \"b\": 2}}\n",
		"\xef\xbb\xbf{\n  \"a\": 1\n}\n",
		"{\n  // c\n  \"a\": 1,\n}\n",
		"{\"a\": 1}\n",
		"\n  \n",
	})
}

func FuzzMergeRoundTripINI(f *testing.F) {
	fuzzCodec(f, iniCodec, "x = 1\n[s]\nb = 2\n[t]\nc = 3\n", "x = 5\n[s]\nb = 3\n[u]\nd = 1\n", []string{
		"[s]\na = 1 ; c\n",
		"[s]\na = 1\n[s]\nb = 1\n",
		"[s]\na = 1",
		"[s]\na: 1\n",
		"[s]\r\na = 1\r\n",
		"",
		"[s]\na = 1\n\n[t]\n",
		"[s]\na = 1\na = 2\n",
	})
}

func FuzzMergeRoundTripBat(f *testing.F) {
	fuzzCodec(f, batCodec, "--theme=\"b\"\n--map-syntax \"*.x:Go\"\n", "--theme=\"c\"\n--other=1\n", []string{
		"--theme=\"a\"  \n",
		"--theme=\"a\" # mine\n",
		"--style=plain",
		"--style=plain\r\n",
		"--style=plain\n--theme=\"a\"\n",
		"--map-syntax \"*.conf:INI\"\n",
		"--map-syntax \"a b:Go\"\n--map-syntax \"a c:Go\"\n",
		"--x=1\n--x=2\n",
	})
}
