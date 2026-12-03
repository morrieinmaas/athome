package files

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/tailscale/hujson"
)

// The JSONC codec reads JSON with comments and trailing commas through hujson.
// An object is a container; scalars, arrays and an empty object are values.
// Edits splice bytes and so keep the comments and the commas the file has.

type jnode struct {
	key, ptr string
	ks       int // start of the key
	vs, ve   int // value
	val      any
	obj      bool
	members  []*jnode
	comma    int // offset of the comma after this member, or -1
}

type jdoc struct {
	root *jnode // nil for a blank file
	data []byte
}

type jsoncC struct{}

var jsoncCodec jsoncC

var utf8BOM = []byte("\xef\xbb\xbf")

func parseJSONC(data []byte) (*jdoc, error) {
	d := &jdoc{data: data}
	off := 0
	if bytes.HasPrefix(data, utf8BOM) {
		off = len(utf8BOM)
	}
	if len(bytes.TrimSpace(data[off:])) == 0 {
		return d, nil
	}
	v, err := hujson.Parse(data[off:])
	if err != nil {
		return nil, err
	}
	if _, ok := v.Value.(*hujson.Object); !ok {
		return nil, errors.New("jsonc: not an object")
	}
	d.root, err = jnodeOf(data, off, &v, "")
	return d, err
}

// jnodeOf converts a hujson value; off is the offset hujson counts from.
func jnodeOf(data []byte, off int, v *hujson.Value, ptr string) (*jnode, error) {
	n := &jnode{ptr: ptr, vs: off + v.StartOffset, ve: off + v.EndOffset, comma: -1}
	obj, ok := v.Value.(*hujson.Object)
	if !ok {
		c := v.Clone()
		c.Standardize()
		return n, json.Unmarshal(c.Pack(), &n.val)
	}
	n.obj = true
	for i := range obj.Members {
		m := &obj.Members[i]
		var key string
		if err := json.Unmarshal(m.Name.Value.(hujson.Literal), &key); err != nil {
			return nil, err
		}
		child, err := jnodeOf(data, off, &m.Value, ptr+"/"+esc(key))
		if err != nil {
			return nil, err
		}
		child.key, child.ks = key, off+m.Name.StartOffset
		if at := child.ve + len(m.Value.AfterExtra); at < len(data) && data[at] == ',' {
			child.comma = at
		}
		n.members = append(n.members, child)
	}
	if len(n.members) == 0 {
		n.val = map[string]any{}
	}
	return n, nil
}

// locate finds a value and the object it is a member of.
func (d *jdoc) locate(ptr string) (n, parent *jnode, idx int) {
	for c := d.root; c != nil && len(c.members) > 0; {
		i := slices.IndexFunc(c.members, func(m *jnode) bool { return m.ptr == ptr || strings.HasPrefix(ptr, m.ptr+"/") })
		if i < 0 {
			return nil, nil, 0
		}
		if c.members[i].ptr == ptr {
			return c.members[i], c, i
		}
		c = c.members[i]
	}
	return nil, nil, 0
}

func (jsoncC) leaves(data []byte) ([]leaf, error) {
	d, err := parseJSONC(data)
	if err != nil || d.root == nil {
		return nil, err
	}
	var out []leaf
	var walk func(ms []*jnode)
	walk = func(ms []*jnode) {
		for _, m := range ms {
			if len(m.members) > 0 {
				walk(m.members)
			} else {
				out = append(out, leaf{ptr: m.ptr, val: norm(m.val), raw: string(data[m.vs:m.ve])})
			}
		}
	}
	walk(d.root.members)
	return out, nil
}

func (jsoncC) set(data []byte, l leaf) ([]byte, error) {
	d, err := parseJSONC(data)
	if err != nil {
		return nil, err
	}
	n, _, _ := d.locate(l.ptr)
	if n == nil {
		return nil, errors.New("no such key: " + l.ptr)
	}
	return splice(data, n.vs, n.ve, l.raw), nil
}

func lineStart(data []byte, i int) int { return bytes.LastIndexByte(data[:i], '\n') + 1 }

func blankBytes(b []byte) bool { return len(bytes.TrimSpace(b)) == 0 }

func (jsoncC) del(data []byte, ptr string) ([]byte, error) {
	d, err := parseJSONC(data)
	if err != nil {
		return nil, err
	}
	m, parent, i := d.locate(ptr)
	if m == nil {
		return nil, errors.New("no such key: " + ptr)
	}
	ms, last := parent.members, i == len(parent.members)-1
	end := m.ve
	if m.comma >= 0 {
		end = m.comma + 1
	}
	ls, le := lineStart(data, m.ks), lineEnd(data, end)
	rest := bytes.TrimSpace(data[end:le])
	switch {
	case blankBytes(data[ls:m.ks]) && (len(rest) == 0 || bytes.HasPrefix(rest, []byte("//"))):
		out := splice(data, ls, le, "")
		if last && m.comma < 0 && i > 0 {
			out = splice(out, ms[i-1].comma, ms[i-1].comma+1, "")
		}
		return out, nil
	case !last:
		return splice(data, m.ks, ms[i+1].ks, ""), nil
	case i > 0:
		return splice(data, ms[i-1].comma, end, ""), nil
	}
	return splice(data, m.ks, end, ""), nil
}

func jsonStr(s string) string { return string(hujson.String(s)) }

// jsonMember renders `"names...": {... "key": raw}`, one nested object per
// missing name, one line per member when multi.
func jsonMember(names []string, key, raw, ind string, multi bool, br string) string {
	if len(names) == 0 {
		return jsonStr(key) + ": " + raw
	}
	inner := jsonMember(names[1:], key, raw, ind+"  ", multi, br)
	if multi {
		return jsonStr(names[0]) + ": {" + br + ind + "  " + inner + br + ind + "}"
	}
	return jsonStr(names[0]) + ": {" + inner + "}"
}

func (jsoncC) add(data []byte, l leaf) ([]byte, string, error) {
	d, err := parseJSONC(data)
	if err != nil {
		return nil, "", err
	}
	parts := ptrParts(l.ptr)
	key, br := parts[len(parts)-1], lineBreak(data)
	if d.root == nil {
		member := jsonMember(parts[:len(parts)-1], key, l.raw, "  ", true, br)
		return splice(data, 0, len(data), "{"+br+"  "+member+br+"}"+br), created(parts, 0), nil
	}
	c, depth := d.root, 0
	for ; depth < len(parts)-1; depth++ {
		i := slices.IndexFunc(c.members, func(m *jnode) bool { return m.key == parts[depth] })
		if i < 0 {
			break
		}
		if !c.members[i].obj {
			return nil, "", errors.New("jsonc: cannot add under a value: " + c.members[i].ptr)
		}
		c = c.members[i]
	}
	names := parts[depth : len(parts)-1]
	var out []byte
	if len(c.members) == 0 {
		out = fillObject(data, c, names, key, l.raw, br)
	} else {
		out = appendMember(data, c, names, key, l.raw, br)
	}
	return out, created(parts, depth), nil
}

// fillObject puts the first member into an empty object, on its own line when
// the object spans lines.
func fillObject(data []byte, c *jnode, names []string, key, raw, br string) []byte {
	ind := string(data[lineStart(data, c.vs):c.vs])
	ind = ind[:len(ind)-len(strings.TrimLeft(ind, " \t"))]
	text := "{" + jsonMember(names, key, raw, "", false, br) + "}"
	if bytes.IndexByte(data[c.vs:c.ve], '\n') >= 0 {
		text = "{" + br + ind + "  " + jsonMember(names, key, raw, ind+"  ", true, br) + br + ind + "}"
	}
	return splice(data, c.vs, c.ve, text)
}

// appendMember adds a member after the last one, on a new line when the last
// member is alone on its line, keeping the object's trailing comma style.
func appendMember(data []byte, c *jnode, names []string, key, raw, br string) []byte {
	last := c.members[len(c.members)-1]
	trailing := last.comma >= 0
	after := last.ve
	if trailing {
		after = last.comma + 1
	}
	ls := lineStart(data, last.ks)
	if nl := bytes.IndexByte(data[after:], '\n'); blankBytes(data[ls:last.ks]) && nl >= 0 && after+nl+1 <= c.ve {
		ind := string(data[ls:last.ks])
		text := ind + jsonMember(names, key, raw, ind, true, br)
		if trailing {
			text += ","
		}
		out := splice(data, after+nl+1, after+nl+1, text+br)
		if !trailing {
			out = splice(out, last.ve, last.ve, ",")
		}
		return out
	}
	member := jsonMember(names, key, raw, "", false, br)
	if trailing {
		return splice(data, after, after, " "+member+",")
	}
	return splice(data, last.ve, last.ve, ", "+member)
}

// created is the outermost container add made, when it made any.
func created(parts []string, depth int) string {
	if depth < len(parts)-1 {
		return ptrOf(parts[:depth+1])
	}
	return ""
}

// prune removes a container that has been emptied.
func (j jsoncC) prune(data []byte, ptr string) ([]byte, error) {
	d, err := parseJSONC(data)
	if err != nil {
		return nil, err
	}
	if n, _, _ := d.locate(ptr); n != nil && n.obj && len(n.members) == 0 {
		return j.del(data, ptr)
	}
	return data, nil
}
