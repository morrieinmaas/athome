package files

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// leaf is one value athome can own in a file: a scalar or an array, found by
// its JSON Pointer. raw is the value as written in the source, so a value
// athome adds or updates keeps the fragment's own formatting.
type leaf struct {
	ptr   string
	val   any
	raw   string
	fixed bool // read for comparing only: never edited (YAML flow style)
}

// codec reads and splices one file format. leaves lists the values in document
// order, and every edit returns the file's bytes with only the touched bytes
// changed. add also names the outermost container it had to create ("" when
// none), prune removes a container that has no members left.
type codec interface {
	leaves(data []byte) ([]leaf, error)
	set(data []byte, l leaf) ([]byte, error)
	add(data []byte, l leaf) (out []byte, created string, err error)
	del(data []byte, ptr string) ([]byte, error)
	prune(data []byte, container string) ([]byte, error)
}

// Merge notes, as the reports print them.
const (
	noteKept         = "kept your value: "
	noteRemoved      = "removed by you: "
	reportUnparsable = "could not parse: "
	reportMerge      = "could not merge: "
)

// merged is the result of one key merge over a file.
type merged struct {
	data     []byte
	keys     map[string]any // pointer -> the value athome last wrote
	sections []string       // containers athome created
	notes    []string
}

// norm puts a value in the form JSON gives it back, so values from a file, a
// fragment and the state file compare with ==.
func norm(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(b, &out) != nil {
		return v
	}
	return out
}

func esc(k string) string { return strings.NewReplacer("~", "~0", "/", "~1").Replace(k) }

func unesc(k string) string { return strings.NewReplacer("~1", "/", "~0", "~").Replace(k) }

func ptrParts(ptr string) []string {
	var parts []string
	for _, p := range strings.Split(strings.TrimPrefix(ptr, "/"), "/") {
		parts = append(parts, unesc(p))
	}
	return parts
}

func splice(data []byte, s, e int, text string) []byte {
	return slices.Concat(data[:s], []byte(text), data[e:])
}

// endsLine is true for an empty file and one whose last byte is a newline.
func endsLine(data []byte) bool { return len(data) == 0 || data[len(data)-1] == '\n' }

// cut removes data[s:e]. When that was the file's last line and it had no line
// ending, the break athome added before it goes too, so removing what add put
// at the end gives the original bytes back.
func cut(data []byte, s, e int) []byte {
	out := splice(data, s, e, "")
	if e == len(data) && !endsLine(data) && bytes.HasSuffix(out, []byte("\n")) {
		out = bytes.TrimSuffix(bytes.TrimSuffix(out, []byte("\n")), []byte("\r"))
	}
	return out
}

// tailText is text to insert at offset at, written for a file's last line: a
// file with no final line ending keeps having none, and the break that ends its
// last line comes first.
func tailText(data []byte, at int, text, br string) string {
	if at == len(data) && !endsLine(data) {
		return br + strings.TrimSuffix(text, br)
	}
	return text
}

// errClash is returned by a codec that cannot add a key where the file's own
// shape is in the way; the key is the user's and is reported kept.
var errClash = errors.New("a value or flow collection is in the way")

// rootPtr marks a root object that add made in a blank file.
const rootPtr = "/"

// parseError is a file or fragment the codec could not read.
type parseError struct{ err error }

func (e *parseError) Error() string { return e.err.Error() }
func (e *parseError) Unwrap() error { return e.err }

func hasBareCR(data []byte) bool {
	for i, c := range data {
		if c == '\r' && (i+1 == len(data) || data[i+1] != '\n') {
			return true
		}
	}
	return false
}

// leavesOf reads a file's values through its codec. A pointer that appears
// twice (a repeated key) makes the file unparsable, as edits could not tell
// which one they hit.
func leavesOf(c codec, data []byte) (ls []leaf, err error) {
	defer func() {
		if r := recover(); r != nil {
			ls, err = nil, &parseError{fmt.Errorf("parser panic: %v", r)}
		}
	}()
	if hasBareCR(data) {
		return nil, &parseError{errors.New("a lone CR is not a line ending athome edits")}
	}
	ls, err = c.leaves(data)
	if err != nil {
		return nil, &parseError{err}
	}
	seen := map[string]bool{}
	for _, l := range ls {
		if seen[l.ptr] {
			return nil, &parseError{fmt.Errorf("repeated key %s", l.ptr)}
		}
		seen[l.ptr] = true
	}
	return ls, nil
}

// mergeKeys applies the merge rule per key path (spec, "Merge rule per key
// path"): want is athome's desired values, keys what it last wrote. With no
// want it undoes the keys still at their recorded value, which is teardown.
// Nothing is returned for a file the merge would damage (see check).
func mergeKeys(c codec, data []byte, want []leaf, keys map[string]any, sections []string) (m merged, err error) {
	defer func() { // a codec that panics leaves the file as it was
		if r := recover(); r != nil {
			m, err = merged{}, fmt.Errorf("editing panicked: %v", r)
		}
	}()
	cur, err := leavesOf(c, data)
	if err != nil {
		return merged{}, err
	}
	m = merged{data: data, keys: maps.Clone(keys), sections: slices.Clone(sections)}
	if m.keys == nil {
		m.keys = map[string]any{}
	}
	wanted := map[string]bool{}
	for _, w := range want {
		if w.fixed {
			return merged{}, errors.New("a fragment cannot use flow style: " + w.ptr)
		}
		wanted[w.ptr] = true
	}
	if err := m.dropUnwanted(c, cur, wanted); err != nil {
		return merged{}, err
	}
	if cur, err = leavesOf(c, m.data); err != nil { // the drops changed the file
		return merged{}, err
	}
	v := newView(cur)
	for _, w := range want {
		if err := m.apply(c, v, keys, w); err != nil {
			return merged{}, err
		}
	}
	if err := m.check(c, cur, keys); err != nil {
		return merged{}, err
	}
	if len(m.keys) == 0 {
		m.keys = nil
	}
	if len(m.sections) == 0 {
		m.sections = nil
	}
	return m, nil
}

// view is a file's values by pointer, and which of them are never edited.
type view struct {
	have  map[string]any
	fixed map[string]bool
}

func newView(ls []leaf) view {
	v := view{have: leafValues(ls), fixed: map[string]bool{}}
	for _, l := range ls {
		v.fixed[l.ptr] = l.fixed
	}
	return v
}

// dropUnwanted removes the keys athome recorded and no longer wants, while the
// user has not changed them.
func (m *merged) dropUnwanted(c codec, cur []leaf, wanted map[string]bool) error {
	v := newView(cur)
	for _, ptr := range slices.Sorted(maps.Keys(m.keys)) {
		if wanted[ptr] {
			continue
		}
		if have, there := v.have[ptr]; there && !v.fixed[ptr] && reflect.DeepEqual(have, m.keys[ptr]) {
			if err := m.drop(c, ptr); err != nil {
				return err
			}
		}
		delete(m.keys, ptr)
	}
	return nil
}

// apply brings one wanted key in line: the merge rule. An edit the codec
// refuses for the file's shape (errClash) leaves the key the user's.
func (m *merged) apply(c codec, v view, keys map[string]any, w leaf) error {
	rec, recorded := keys[w.ptr]
	have, there := v.have[w.ptr]
	var err error
	switch {
	case v.fixed[w.ptr]:
		if !reflect.DeepEqual(have, w.val) {
			m.notes = append(m.notes, noteKept+w.ptr)
		}
	case !there && clash(v, w.ptr):
		m.notes = append(m.notes, noteKept+w.ptr)
	case !there && !recorded:
		err = m.insert(c, w)
	case !there:
		m.notes = append(m.notes, noteRemoved+w.ptr)
	case !recorded:
	case reflect.DeepEqual(have, rec):
		err = m.update(c, w, have)
	case reflect.DeepEqual(have, w.val):
		m.keys[w.ptr] = w.val
	default:
		m.notes = append(m.notes, noteKept+w.ptr)
	}
	if errors.Is(err, errClash) {
		m.notes, err = append(m.notes, noteKept+w.ptr), nil
	}
	return err
}

// update sets a key athome wrote to its new value; the file and the record
// change only when the edit worked.
func (m *merged) update(c codec, w leaf, have any) error {
	if !reflect.DeepEqual(have, w.val) {
		out, err := c.set(m.data, w)
		if err != nil {
			return err
		}
		m.data = out
	}
	m.keys[w.ptr] = w.val
	return nil
}

func isEmptyMap(v any) bool {
	m, ok := v.(map[string]any)
	return ok && len(m) == 0
}

// check is the post-condition of every merge, whatever the codec: the result
// reads back, every value that is not athome's (before or after) is as it was,
// and every key athome wrote this time is in the file with the value recorded.
func (m *merged) check(c codec, before []leaf, keys map[string]any) error {
	after, err := leavesOf(c, m.data)
	if err != nil {
		return fmt.Errorf("the merge would leave an unparsable file: %v", err)
	}
	got := leafValues(after)
	for _, l := range before {
		_, was := keys[l.ptr]
		_, is := m.keys[l.ptr]
		if was || is || isEmptyMap(l.val) {
			continue // athome's, or an empty object that may be filled
		}
		if v, there := got[l.ptr]; !there || !reflect.DeepEqual(v, l.val) {
			return fmt.Errorf("the merge would change %s, which is not athome's", l.ptr)
		}
	}
	for ptr, want := range m.keys {
		if v, there := got[ptr]; !reflect.DeepEqual(keys[ptr], want) && (!there || !reflect.DeepEqual(v, want)) {
			return fmt.Errorf("the merge would not leave %s as recorded", ptr)
		}
	}
	return nil
}

// clash is true when the file holds a container where ptr is a value, or a
// value where ptr needs a container; such a key is the user's and left alone.
func clash(v view, ptr string) bool {
	for p, val := range v.have {
		if strings.HasPrefix(p, ptr+"/") || strings.HasPrefix(ptr, p+"/") && (v.fixed[p] || !isEmptyMap(val)) {
			return true
		}
	}
	return false
}

// insert adds w to the file and records it.
func (m *merged) insert(c codec, w leaf) error {
	out, created, err := c.add(m.data, w)
	if err != nil {
		return err
	}
	m.data, m.keys[w.ptr] = out, w.val
	if created != "" && !slices.Contains(m.sections, created) {
		m.sections = append(m.sections, created)
	}
	return nil
}

// drop removes a key athome wrote and, deepest first, the containers around it
// that athome created and that this leaves empty.
func (m *merged) drop(c codec, ptr string) (err error) {
	if m.data, err = c.del(m.data, ptr); err != nil {
		return err
	}
	for _, sec := range slices.Clone(m.sections) {
		root := sec == rootPtr
		for at := ptr; at != ""; {
			if at = parentPtr(at); !root && !(at == sec || strings.HasPrefix(at, sec+"/")) {
				break
			}
			pruned, err := c.prune(m.data, at)
			if err != nil {
				return err
			}
			if (at == sec || root && at == "") && !bytes.Equal(pruned, m.data) {
				m.sections = slices.DeleteFunc(m.sections, func(s string) bool { return s == sec })
			}
			m.data = pruned
		}
	}
	return nil
}

func parentPtr(ptr string) string { return ptr[:strings.LastIndex(ptr, "/")] }

// mergeSpec is one user file athome keeps keys in: the target, the fragment
// chezmoi renders for it, and the file's format.
type mergeSpec struct {
	rel, frag string
	c         codec
}

func mergeTarget(tool, rel string, c codec) mergeSpec {
	return mergeSpec{rel: rel, frag: ".config/athome/files/" + tool + "/" + rel[strings.LastIndex(rel, "/")+1:], c: c}
}

// mergeSpecs are the tools with no include of their own (spec, "Scope").
var mergeSpecs = []mergeSpec{
	mergeTarget("starship", ".config/starship.toml", tomlCodec),
	mergeTarget("bottom", ".config/bottom/bottom.toml", tomlCodec),
	mergeTarget("btm", ".config/btm/btm.toml", tomlCodec),
	mergeTarget("superfile", ".config/superfile/config.toml", tomlCodec),
	mergeTarget("worktrunk", ".config/worktrunk/config.toml", tomlCodec),
	mergeTarget("direnv", ".config/direnv/direnv.toml", tomlCodec),
	mergeTarget("gh", ".config/gh/config.yml", yamlCodec),
	mergeTarget("lazygit", ".config/lazygit/config.yml", yamlCodec),
	mergeTarget("lazydocker", ".config/lazydocker/config.yml", yamlCodec),
	mergeTarget("zed", ".config/zed/settings.json", jsoncCodec),
	mergeTarget("opencode", ".config/opencode/opencode.json", jsoncCodec),
	mergeTarget("opensessions", ".config/opensessions/config.json", jsoncCodec),
	mergeTarget("fastfetch", ".config/fastfetch/config.jsonc", jsoncCodec),
	mergeTarget("matterhorn", ".config/matterhorn/config.ini", iniCodec),
	mergeTarget("bat", ".config/bat/config", batCodec),
	mergeTarget("zed", ".config/zed/keymap.json", wholeCodec),
	mergeTarget("smug", ".config/smug/misc.yaml", wholeCodec),
	mergeTarget("smug", ".config/smug/personal.yaml", wholeCodec),
	mergeTarget("smug", ".config/smug/sidebiz.yaml", wholeCodec),
	mergeTarget("smug", ".config/smug/work.yaml", wholeCodec),
}

// leafValues maps each pointer of a file to its value.
func leafValues(ls []leaf) map[string]any {
	m := make(map[string]any, len(ls))
	for _, l := range ls {
		m[l.ptr] = l.val
	}
	return m
}

// adopt is the seeding of a file that was edited before athome gave up writing
// it: a key whose value is already athome's desired one becomes athome's, any
// other key the user holds is theirs and is reported.
func adopt(have, want []leaf) (keys map[string]any, notes []string) {
	cur := leafValues(have)
	keys = map[string]any{}
	for _, w := range want {
		if v, there := cur[w.ptr]; there && reflect.DeepEqual(v, w.val) {
			keys[w.ptr] = w.val
		} else if there {
			notes = append(notes, noteKept+w.ptr)
		}
	}
	return keys, notes
}

func firstLine(s string) string { return strings.SplitN(s, "\n", 2)[0] }

func lineStart(data []byte, i int) int { return bytes.LastIndexByte(data[:i], '\n') + 1 }

// createdAt is the outermost container add made when it walked depth levels
// down parts, if it had to make any.
func createdAt(parts []string, depth int) string {
	if depth < len(parts)-1 {
		return ptrOf(parts[:depth+1])
	}
	return ""
}

// mergeFailure is the report of a file that could not be merged: unreadable
// (with the cause) or an edit that failed.
func mergeFailure(rel string, err error) string {
	var bad *parseError
	if errors.As(err, &bad) {
		return reportUnparsable + rel + " (" + firstLine(bad.Error()) + ")"
	}
	return reportMerge + rel + ": " + firstLine(err.Error())
}
