package files

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// record is what the state keeps of one merge target: the value athome last
// wrote for each key, the containers it created, and the exact lines it wrote
// for each pointer (a container's header and braces under its own). A line that
// athome did not write for the pointer being edited is the user's, even when
// the same text is athome's elsewhere.
type record struct {
	keys     map[string]any
	sections []string
	lines    map[string][]string
}

func (r record) clone() record {
	lines := make(map[string][]string, len(r.lines))
	for p, ls := range r.lines {
		lines[p] = slices.Clone(ls)
	}
	keys := maps.Clone(r.keys)
	if keys == nil {
		keys = map[string]any{}
	}
	return record{keys: keys, sections: slices.Clone(r.sections), lines: lines}
}

// merged is the result of one key merge over a file.
type merged struct {
	record
	data  []byte
	notes []string
	plan  map[string]any  // pointers this run adds or sets, with the value planned
	gone  map[string]bool // pointers this run deletes, containers it empties included
	json  bool            // a trailing comma is not a change of a line
}

// mergeKeys applies the merge rule per key path (spec, "Merge rule per key
// path"): want is athome's desired values, rec what it last wrote. With no
// want it undoes the keys still as athome wrote them, which is teardown. Every
// edit is checked by lines against what athome wrote (guard), and the result
// against an independent decoder (check); nothing is returned for a merge that
// fails either.
func mergeKeys(c codec, data []byte, want []leaf, rec record) (m merged, err error) {
	defer func() { // a codec that panics leaves the file as it was
		if r := recover(); r != nil {
			m, err = merged{}, fmt.Errorf("editing panicked: %v", r)
		}
	}()
	orig, err := leavesOf(c, data)
	if err != nil {
		return merged{}, err
	}
	_, isJSON := c.(jsoncC)
	m = merged{data: data, plan: map[string]any{}, gone: map[string]bool{}, json: isJSON, record: rec.clone()}
	wanted := map[string]bool{}
	for _, w := range want {
		if w.fixed {
			return merged{}, errors.New("a fragment cannot use flow style: " + w.ptr)
		}
		wanted[w.ptr] = true
	}
	if err := m.dropUnwanted(c, orig, wanted); err != nil {
		return merged{}, err
	}
	cur, err := leavesOf(c, m.data) // the drops changed the file
	if err != nil {
		return merged{}, err
	}
	v := newView(cur)
	for _, w := range want {
		if err := m.apply(c, v, rec.keys, w); err != nil {
			return merged{}, err
		}
	}
	if err := m.check(c, data, orig); err != nil {
		return merged{}, err
	}
	if len(m.keys) == 0 {
		m.keys = nil
	}
	if len(m.sections) == 0 {
		m.sections = nil
	}
	if len(m.lines) == 0 {
		m.lines = nil
	}
	return m, nil
}

// view is a file's values by pointer, which of them are never edited, and the
// lines each is written on.
type view struct {
	have  map[string]any
	fixed map[string]bool
	text  map[string]string
}

func newView(ls []leaf) view {
	v := view{have: leafValues(ls), fixed: map[string]bool{}, text: map[string]string{}}
	for _, l := range ls {
		v.fixed[l.ptr], v.text[l.ptr] = l.fixed, l.text
	}
	return v
}

// dropUnwanted removes the keys athome recorded and no longer wants, while they
// are still as athome wrote them.
func (m *merged) dropUnwanted(c codec, cur []leaf, wanted map[string]bool) error {
	v := newView(cur)
	for _, ptr := range slices.Sorted(maps.Keys(m.keys)) {
		if wanted[ptr] {
			continue
		}
		if have, there := v.have[ptr]; there && !v.fixed[ptr] && reflect.DeepEqual(have, m.keys[ptr]) && m.owns(ptr, v.text[ptr]) {
			if err := m.drop(c, ptr); err != nil {
				return err
			}
		}
		delete(m.keys, ptr)
		m.forget(ptr)
	}
	return nil
}

// apply brings one wanted key in line: the merge rule. An edit the codec
// refuses for the file's shape (errClash) leaves the key the user's, and so
// does a line the user changed after athome wrote it.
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
		m.forget(w.ptr)
	case !recorded:
	case reflect.DeepEqual(have, rec) && m.owns(w.ptr, v.text[w.ptr]):
		err = m.update(c, w, have)
	case reflect.DeepEqual(have, w.val): // the user's value is the wanted one, and stays theirs
		delete(m.keys, w.ptr)
		m.forget(w.ptr)
	default:
		m.notes = append(m.notes, noteKept+w.ptr)
		m.forget(w.ptr)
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
		if err := m.writeLeaf(c, out, w.ptr); err != nil {
			return err
		}
		m.plan[w.ptr] = w.val
	}
	m.keys[w.ptr] = w.val
	return nil
}

// insert adds w to the file and records it.
func (m *merged) insert(c codec, w leaf) error {
	out, created, err := c.add(m.data, w)
	if err != nil {
		return err
	}
	if err := m.writeInsert(c, out, w.ptr, created); err != nil {
		return err
	}
	m.keys[w.ptr], m.plan[w.ptr] = w.val, w.val
	if created != "" && !slices.Contains(m.sections, created) {
		m.sections = append(m.sections, created)
	}
	return nil
}

// drop removes a key athome wrote and, deepest first, the containers around it
// that athome created and that this leaves empty.
func (m *merged) drop(c codec, ptr string) error {
	out, err := c.del(m.data, ptr)
	if err != nil {
		return err
	}
	if err := m.writeLeaf(c, out, ptr); err != nil {
		return err
	}
	m.gone[ptr] = true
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
			if string(pruned) == string(m.data) {
				continue
			}
			if err := m.writePrune(pruned, at); err != nil {
				return err
			}
			m.gone[at] = true
			if at == sec || root && at == "" {
				m.sections = slices.DeleteFunc(m.sections, func(s string) bool { return s == sec })
			}
		}
	}
	return nil
}

// check is the post-condition on values, read with a decoder that is not the
// codec's scanner: the result reads back, every value the run did not plan to
// touch decodes the same as before, and every planned value is there. The line
// guard cannot see an edit that changes a value without changing a line (a key
// put inside a block scalar).
func (m *merged) check(c codec, data []byte, orig []leaf) error {
	after, err := leavesOf(c, m.data)
	if err != nil {
		return fmt.Errorf("the merge would leave an unparsable file: %v", err)
	}
	out := map[string]leaf{}
	for _, l := range after {
		out[l.ptr] = l
	}
	same, err := independentView(c, data, m.data)
	if err != nil {
		return err
	}
	for _, l := range orig {
		if _, planned := m.plan[l.ptr]; planned || m.gone[l.ptr] {
			continue
		}
		_, there := out[l.ptr]
		if filled := !there && isEmptyMap(l.val) && m.filled(l.ptr); !filled && !(there && same(l.ptr)) {
			return fmt.Errorf("the merge would change %s, which it does not own", l.ptr)
		}
	}
	for ptr, want := range m.plan {
		if o, there := out[ptr]; !there || !reflect.DeepEqual(o.val, want) {
			return fmt.Errorf("the merge would not leave %s as planned", ptr)
		}
	}
	return nil
}

// filled is true when the run put a key under the empty object at ptr.
func (m *merged) filled(ptr string) bool {
	for p := range m.plan {
		if strings.HasPrefix(p, ptr+"/") {
			return true
		}
	}
	return false
}

func isEmptyMap(v any) bool {
	m, ok := v.(map[string]any)
	return ok && len(m) == 0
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

func parentPtr(ptr string) string { return ptr[:strings.LastIndex(ptr, "/")] }
