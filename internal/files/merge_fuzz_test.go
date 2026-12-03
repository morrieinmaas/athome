package files

import (
	"bytes"
	"reflect"
	"testing"
)

// fuzzRoundTrip is the property every codec keeps, for any file: merging a
// fixed fragment in either fails and leaves the file alone, or gives a file the
// codec still reads with every value of the user's unchanged; so does a second
// merge of a changed fragment (new values, list/scalar flips, dropped keys); and
// undoing the merges gives the original bytes back. It never panics.
func fuzzRoundTrip(t *testing.T, c codec, first, second string, in []byte) {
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
	m, err := mergeKeys(c, in, frag(first), nil, nil)
	if err != nil {
		return // a failed merge writes nothing
	}
	userKept := func(after []byte, ours ...map[string]any) {
		t.Helper()
		got, err := leavesOf(c, after)
		if err != nil {
			t.Fatalf("merged file does not parse: %v\nin  %q\nout %q", err, in, after)
		}
		have := leafValues(got)
	next:
		for _, l := range before {
			for _, o := range ours {
				if _, is := o[l.ptr]; is {
					continue next
				}
			}
			if !isEmptyMap(l.val) && !reflect.DeepEqual(have[l.ptr], l.val) { // an empty object may be filled
				t.Fatalf("user value %s changed\nin  %q\nout %q", l.ptr, in, after)
			}
		}
	}
	userKept(m.data, m.keys)
	last := m
	if m2, err := mergeKeys(c, m.data, frag(second), m.keys, m.sections); err == nil {
		userKept(m2.data, m.keys, m2.keys)
		last = m2
	}
	back, err := mergeKeys(c, last.data, nil, last.keys, last.sections)
	if err != nil || !bytes.Equal(back.data, in) {
		t.Fatalf("undo gave %q (%v)\nin  %q\nmid %q", back.data, err, in, last.data)
	}
}

func fuzzCodec(f *testing.F, c codec, first, second string, seeds []string) {
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, in []byte) { fuzzRoundTrip(t, c, first, second, in) })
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
