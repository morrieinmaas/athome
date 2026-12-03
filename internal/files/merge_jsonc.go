package files

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// The JSONC codec reads JSON with comments and trailing commas. An object is a
// container; scalars, arrays and an empty object are values. Edits splice bytes
// and so keep the comments and the commas the file already has.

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

// skipJ returns the offset of the next byte that is not space or a comment.
func skipJ(b []byte, i int) int {
	for i < len(b) {
		switch {
		case b[i] == ' ' || b[i] == '\t' || b[i] == '\r' || b[i] == '\n':
			i++
		case bytes.HasPrefix(b[i:], []byte("//")):
			j := bytes.IndexByte(b[i:], '\n')
			if j < 0 {
				return len(b)
			}
			i += j
		case bytes.HasPrefix(b[i:], []byte("/*")):
			j := bytes.Index(b[i+2:], []byte("*/"))
			if j < 0 {
				return len(b)
			}
			i += j + 4
		default:
			return i
		}
	}
	return i
}

// strEnd is the offset just past the string that starts at i.
func strEnd(b []byte, i int) int {
	for j := i + 1; j < len(b); j++ {
		switch b[j] {
		case '\\':
			j++
		case '"':
			return j + 1
		}
	}
	return len(b)
}

// jsonc2json drops comments and trailing commas.
func jsonc2json(b []byte) []byte {
	var out []byte
	for i := 0; i < len(b); {
		switch j := skipJ(b, i); {
		case j > i:
			out = append(out, ' ')
			i = j
		case b[i] == '"':
			e := strEnd(b, i)
			out = append(out, b[i:e]...)
			i = e
		case b[i] == ',' && skipJ(b, i+1) < len(b) && (b[skipJ(b, i+1)] == ']' || b[skipJ(b, i+1)] == '}'):
			i++
		default:
			out = append(out, b[i])
			i++
		}
	}
	return out
}

type jparser struct {
	b []byte
	i int
}

func (p *jparser) value(ptr string) (*jnode, error) {
	p.i = skipJ(p.b, p.i)
	if p.i >= len(p.b) {
		return nil, errors.New("jsonc: value expected")
	}
	n := &jnode{ptr: ptr, vs: p.i, comma: -1}
	switch p.b[p.i] {
	case '{':
		return n, p.object(n)
	case '[':
		depth := 0
		for ; p.i < len(p.b); p.i++ {
			switch c := p.b[p.i]; {
			case c == '"':
				p.i = strEnd(p.b, p.i) - 1
			case c == '/':
				if j := skipJ(p.b, p.i); j > p.i {
					p.i = j - 1
				}
			case c == '[':
				depth++
			case c == ']':
				depth--
			}
			if depth == 0 {
				p.i++
				break
			}
		}
	case '"':
		p.i = strEnd(p.b, p.i)
	default:
		for p.i < len(p.b) && !strings.ContainsRune(",}] \t\r\n/", rune(p.b[p.i])) {
			p.i++
		}
	}
	n.ve = p.i
	if err := json.Unmarshal(jsonc2json(p.b[n.vs:n.ve]), &n.val); err != nil {
		return nil, err
	}
	return n, nil
}

func (p *jparser) object(n *jnode) error {
	p.i++
	for {
		p.i = skipJ(p.b, p.i)
		switch {
		case p.i >= len(p.b):
			return errors.New("jsonc: unterminated object")
		case p.b[p.i] == '}':
			p.i++
			n.obj, n.ve = true, p.i
			if len(n.members) == 0 {
				n.val = map[string]any{}
			}
			return nil
		case p.b[p.i] != '"':
			return errors.New("jsonc: key expected")
		}
		ks := p.i
		var key string
		p.i = strEnd(p.b, ks)
		if err := json.Unmarshal(p.b[ks:p.i], &key); err != nil {
			return err
		}
		if p.i = skipJ(p.b, p.i); p.i >= len(p.b) || p.b[p.i] != ':' {
			return errors.New("jsonc: colon expected")
		}
		p.i++
		m, err := p.value(n.ptr + "/" + esc(key))
		if err != nil {
			return err
		}
		m.key, m.ks = key, ks
		n.members = append(n.members, m)
		if p.i = skipJ(p.b, p.i); p.i < len(p.b) && p.b[p.i] == ',' {
			m.comma = p.i
			p.i++
		} else if p.i >= len(p.b) || p.b[p.i] != '}' {
			return errors.New("jsonc: comma expected")
		}
	}
}

func parseJSONC(data []byte) (*jdoc, error) {
	d := &jdoc{data: data}
	if skipJ(data, 0) >= len(data) {
		return d, nil
	}
	p := &jparser{b: data}
	root, err := p.value("")
	if err != nil {
		return nil, err
	}
	if !root.obj || skipJ(data, p.i) < len(data) {
		return nil, errors.New("jsonc: not a single object")
	}
	d.root = root
	return d, nil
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

func jsonStr(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return strings.TrimSpace(buf.String())
}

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
	br := lineBreak(data)
	if d.root == nil {
		member := jsonMember(parts[:len(parts)-1], parts[len(parts)-1], l.raw, "  ", true, br)
		text := "{" + br + "  " + member + br + "}" + br
		return splice(data, 0, len(data), text), created(parts, 0), nil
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
	names, key := parts[depth:len(parts)-1], parts[len(parts)-1]
	if len(c.members) == 0 {
		ind := string(data[lineStart(data, c.vs):c.vs])
		ind = ind[:len(ind)-len(strings.TrimLeft(ind, " \t"))]
		multi := bytes.IndexByte(data[c.vs:c.ve], '\n') >= 0
		text := "{" + jsonMember(names, key, l.raw, "", false, br) + "}"
		if multi {
			text = "{" + br + ind + "  " + jsonMember(names, key, l.raw, ind+"  ", true, br) + br + ind + "}"
		}
		return splice(data, c.vs, c.ve, text), created(parts, depth), nil
	}
	last := c.members[len(c.members)-1]
	trailing := last.comma >= 0
	after := last.ve
	if trailing {
		after = last.comma + 1
	}
	ls := lineStart(data, last.ks)
	if nl := bytes.IndexByte(data[after:], '\n'); blankBytes(data[ls:last.ks]) && nl >= 0 && after+nl+1 <= c.ve {
		ind := string(data[ls:last.ks])
		text := ind + jsonMember(names, key, l.raw, ind, true, br)
		if trailing {
			text += ","
		}
		out := splice(data, after+nl+1, after+nl+1, text+br)
		if !trailing {
			out = splice(out, last.ve, last.ve, ",")
		}
		return out, created(parts, depth), nil
	}
	member := jsonMember(names, key, l.raw, "", false, br)
	if trailing {
		return splice(data, after, after, " "+member+","), created(parts, depth), nil
	}
	return splice(data, last.ve, last.ve, ", "+member), created(parts, depth), nil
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
