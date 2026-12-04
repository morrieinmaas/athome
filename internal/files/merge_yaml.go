package files

import (
	"bytes"
	"errors"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// The YAML codec merges maps of scalars and block lists through yaml.v3, which
// reads the values and says where each node starts; edits splice bytes at
// those positions. A list or a flow collection is one value. Anchors, aliases,
// tags, merge keys and a repeated key at any depth make the file unparsable.

// yent is one value: a scalar, a list or a flow collection.
type yent struct {
	leaf
	vs, ve, ls, le int
	list           bool // a block list
	indent         int  // of the key
	block          bool // a block scalar
	itemIndent     int
}

// ycont is a block map that new keys can be added to.
type ycont struct{ indent, end int }

type ydoc struct {
	data  []byte
	lines lineIndex
	ents  []yent
	conts map[string]ycont
	err   error
}

type yamlC struct{}

var yamlCodec yamlC

func parseYAML(data []byte) (*ydoc, error) {
	d := &ydoc{data: data, conts: map[string]ycont{"": {end: len(data)}}, lines: newLineIndex(data)}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if err == io.EOF {
			return d, nil
		}
		return nil, err
	}
	if err := dec.Decode(&yaml.Node{}); err != io.EOF {
		return nil, errors.New("yaml: more than one document")
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode || root.Style&yaml.FlowStyle != 0 || len(root.Content) == 0 {
		return nil, errors.New("yaml: not a block map")
	}
	if err := checkYAML(root); err != nil {
		return nil, err
	}
	d.conts[""] = ycont{indent: root.Content[0].Column - 1, end: len(data)}
	d.mapping(root, "")
	return d, d.err
}

// checkYAML rejects what is not merged: aliases, anchors, tags, merge keys and
// a key repeated in any map.
func checkYAML(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 {
		return errors.New("yaml: anchors, aliases and tags are not supported")
	}
	seen := map[string]bool{}
	for i, c := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 {
			if c.Kind != yaml.ScalarNode || c.Value == "<<" || seen[c.Value] {
				return errors.New("yaml: repeated, merge or complex key " + c.Value)
			}
			seen[c.Value] = true
		}
		if err := checkYAML(c); err != nil {
			return err
		}
	}
	return nil
}

// off is the byte offset of a node's first character.
func (d *ydoc) off(n *yaml.Node) int {
	i := d.lines[n.Line-1]
	for c := 1; c < n.Column; c++ {
		_, w := utf8.DecodeRune(d.data[i:])
		i += w
	}
	return i
}

func emptyNull(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag == "!!null" && n.Value == ""
}

// mapping reads the entries of a block map.
func (d *ydoc) mapping(m *yaml.Node, ptr string) {
	for i := 0; i < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		p := ptr + "/" + esc(k.Value)
		ind := k.Column - 1
		if v.Kind == yaml.MappingNode && len(v.Content) > 0 {
			d.conts[p] = d.cont(v, ind)
			d.mapping(v, p)
			continue
		}
		if v.Kind != yaml.ScalarNode && (v.Style&yaml.FlowStyle != 0 || v.Kind == yaml.SequenceNode && hasFlow(v)) {
			val, err := yamlValue(v) // flow text is never scanned or edited
			d.ents = append(d.ents, yent{leaf: leaf{ptr: p, val: norm(val), fixed: true}})
			d.fail(err)
			continue
		}
		e := yent{leaf: leaf{ptr: p}, indent: ind, ls: d.lines[k.Line-1], list: v.Kind == yaml.SequenceNode}
		switch {
		case emptyNull(v):
			e.vs = d.colon(k)
			e.ve = e.vs
		case e.list:
			e.vs, e.ve, e.itemIndent = d.lines[v.Line-1], lineEnd(d.data, d.endOf(v, ind)), v.Column-1
		default:
			e.vs = d.off(v)
			e.ve = d.endOf(v, ind)
		}
		e.block = v.Kind == yaml.ScalarNode && v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0
		e.le = e.ve
		if !e.list {
			e.le = lineEnd(d.data, e.ve)
		}
		val, err := yamlValue(v)
		d.fail(err)
		if emptyNull(v) { // a key with no value text is an empty map, as `{}` is in JSON
			val = map[string]any{}
		}
		e.val, e.raw = norm(val), string(d.data[e.vs:e.ve])
		e.text, e.line = d.lines.at(d.data, e.ls, e.le)
		d.ents = append(d.ents, e)
	}
}

// hasFlow is true when a node or one below it is written in flow style.
func hasFlow(n *yaml.Node) bool {
	if n.Kind != yaml.ScalarNode && n.Style&yaml.FlowStyle != 0 {
		return true
	}
	return slices.ContainsFunc(n.Content, hasFlow)
}

// cont is where keys can be added to a block map: after its last line, which
// is unknown (end -1) when that line ends in flow text.
func (d *ydoc) cont(m *yaml.Node, ind int) ycont {
	end := d.endOf(m, ind)
	if end >= 0 {
		end = lineEnd(d.data, end)
	}
	return ycont{indent: m.Content[0].Column - 1, end: end}
}

// fail keeps the first error met while reading positions.
func (d *ydoc) fail(err error) {
	if d.err == nil {
		d.err = err
	}
}

// yamlValue decodes a node; a NaN or infinity, which JSON cannot hold, is its text.
func yamlValue(n *yaml.Node) (any, error) {
	var v any
	err := n.Decode(&v)
	if f, ok := v.(float64); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
		return n.Value, err
	}
	return v, err
}

// colon is the offset just past the colon after a key.
func (d *ydoc) colon(k *yaml.Node) int {
	i := d.endOf(k, 0)
	for i < len(d.data) && d.data[i] == ' ' {
		i++
	}
	if i >= len(d.data) || d.data[i] != ':' {
		d.err = errors.New("yaml: colon not found")
	}
	return i + 1
}

// endOf is the offset just past a node, before any comment, or -1 for flow
// text, which is never scanned. ind is the indent of the key that holds a block
// scalar.
func (d *ydoc) endOf(n *yaml.Node, ind int) int {
	s := d.off(n)
	switch {
	case n.Kind != yaml.ScalarNode && n.Style&yaml.FlowStyle != 0:
		return -1
	case n.Kind == yaml.SequenceNode:
		return d.endOf(n.Content[len(n.Content)-1], n.Column-1)
	case n.Kind == yaml.MappingNode:
		k, v := n.Content[len(n.Content)-2], n.Content[len(n.Content)-1]
		if emptyNull(v) {
			return d.colon(k)
		}
		return d.endOf(v, k.Column-1)
	case n.Style&yaml.DoubleQuotedStyle != 0:
		i := s + 1
		for ; i < len(d.data) && d.data[i] != '"'; i++ {
			if d.data[i] == '\\' {
				i++
			}
		}
		return i + 1
	case n.Style&yaml.SingleQuotedStyle != 0:
		i := s + 1
		for ; i < len(d.data); i++ {
			if d.data[i] == '\'' {
				if i+1 >= len(d.data) || d.data[i+1] != '\'' {
					break
				}
				i++
			}
		}
		return i + 1
	case n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		if bytes.ContainsRune(blockIndicator(d.data[s:]), '+') { // keep-chomping: trailing blank lines are the value
			d.fail(errors.New("yaml: keep-chomping block scalars are not supported"))
		}
		return d.blockEnd(s, ind)
	}
	if !bytes.HasPrefix(d.data[s:], []byte(n.Value)) {
		d.err = errors.New("yaml: multi-line plain scalar")
	}
	return s + len(n.Value)
}

// blockIndicator is the header token of a block scalar: `|`, `>` and their
// chomping and indent marks, up to the first space.
func blockIndicator(b []byte) []byte {
	if i := bytes.IndexAny(b, " \t\r\n"); i >= 0 {
		return b[:i]
	}
	return b
}

// blockEnd is the end of a block scalar: its last content line and the blank
// lines after it, which a new key must not be put in front of.
func (d *ydoc) blockEnd(s, ind int) int {
	end := trimRight(d.data, lineEnd(d.data, s)-1)
	for at := lineEnd(d.data, s); at < len(d.data); at = lineEnd(d.data, at) {
		line := bytes.TrimRight(d.data[at:lineEnd(d.data, at)], "\r\n")
		if len(bytes.TrimLeft(line, " ")) > 0 && len(line)-len(bytes.TrimLeft(line, " ")) <= ind {
			break
		}
		end = at + len(line)
	}
	return end
}

func (yamlC) leaves(data []byte) ([]leaf, error) {
	d, err := parseYAML(data)
	if err != nil {
		return nil, err
	}
	out := make([]leaf, len(d.ents))
	for i, e := range d.ents {
		out[i] = e.leaf
	}
	return out, nil
}

func (d *ydoc) find(ptr string) *yent {
	for i := range d.ents {
		if d.ents[i].ptr == ptr {
			return &d.ents[i]
		}
	}
	return nil
}

func blockList(raw string) bool {
	t := strings.TrimSpace(raw)
	return t == "-" || strings.HasPrefix(t, "- ")
}

// reindent puts a block of lines at an indent, keeping their relative indent.
func reindent(raw string, to int, br string) string {
	lines := strings.Split(strings.TrimRight(raw, "\r\n"), "\n")
	from := -1
	var sb strings.Builder
	for _, l := range lines {
		l = strings.TrimRight(l, "\r")
		t := strings.TrimLeft(l, " ")
		if t != "" && from < 0 {
			from = len(l) - len(t)
		}
		if t != "" {
			sb.WriteString(strings.Repeat(" ", to+max(len(l)-len(t)-from, 0)) + t)
		}
		sb.WriteString(br)
	}
	return sb.String()
}

var plainKey = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

func yamlKey(k string) string {
	if plainKey.MatchString(k) {
		return k
	}
	return strconv.Quote(k)
}

// yamlEntry is the lines of one key at an indent. A value that spans lines and
// is not a list (a block scalar) is not written.
func yamlEntry(key string, l leaf, indent int, br string) (string, error) {
	pad := strings.Repeat(" ", indent) + yamlKey(key) + ":"
	switch {
	case blockList(l.raw):
		return pad + br + reindent(l.raw, indent+2, br), nil
	case strings.Contains(l.raw, "\n"):
		return "", errors.New("yaml: cannot write a multi-line value: " + l.ptr)
	case l.raw == "":
		return pad + br, nil
	}
	return pad + " " + l.raw + br, nil
}

func (yamlC) set(data []byte, l leaf) ([]byte, error) {
	d, err := parseYAML(data)
	if err != nil {
		return nil, err
	}
	e := d.find(l.ptr)
	switch {
	case e == nil:
		return nil, errors.New("no such key: " + l.ptr)
	case e.list != blockList(l.raw): // a flip rewrites the entry where it is
		br := lineBreak(data)
		entry, err := yamlEntry(ptrParts(l.ptr)[len(ptrParts(l.ptr))-1], l, e.indent, br)
		if e.le == len(data) && !endsLine(data) {
			entry = strings.TrimSuffix(entry, br)
		}
		return splice(data, e.ls, e.le, entry), err
	case e.list:
		return splice(data, e.vs, e.ve, reindent(l.raw, e.itemIndent, lineBreak(data))), nil
	case strings.Contains(l.raw, "\n"):
		return nil, errors.New("yaml: cannot write a multi-line value: " + l.ptr)
	case l.raw == "": // back to a key with no value: the colon stays, the space goes
		at := e.vs
		for at > 0 && data[at-1] == ' ' {
			at--
		}
		return splice(data, at, e.ve, ""), nil
	case e.vs == e.ve:
		return splice(data, e.vs, e.ve, " "+l.raw), nil
	}
	return splice(data, e.vs, e.ve, l.raw), nil
}

func (yamlC) del(data []byte, ptr string) ([]byte, error) {
	d, err := parseYAML(data)
	if err != nil {
		return nil, err
	}
	e := d.find(ptr)
	if e == nil {
		return nil, errors.New("no such key: " + ptr)
	}
	return cut(data, e.ls, e.le), nil
}

func (yamlC) add(data []byte, l leaf) ([]byte, string, error) {
	d, err := parseYAML(data)
	if err != nil {
		return nil, "", err
	}
	parts := ptrParts(l.ptr)
	cur, depth := d.conts[""], 0
	for ; depth < len(parts)-1; depth++ {
		next, ok := d.conts[ptrOf(parts[:depth+1])]
		if e := d.find(ptrOf(parts[:depth+1])); !ok && e != nil {
			if e.list || e.fixed || !isEmptyMap(e.val) || e.vs != e.ve {
				return nil, "", errClash
			}
			next = ycont{indent: e.indent + 2, end: e.le} // a key with no value is an empty map
		} else if !ok {
			break
		}
		cur = next
	}
	// A block scalar that ends the file without a line ending would take the break
	// a new key needs into its value.
	if cur.end < 0 || !endsLine(data) && slices.ContainsFunc(d.ents, func(e yent) bool { return e.block && e.ve == len(data) }) {
		return nil, "", errClash
	}
	br, indent, created := lineBreak(data), cur.indent, createdAt(parts, depth)
	var sb strings.Builder
	for ; depth < len(parts)-1; depth++ {
		sb.WriteString(strings.Repeat(" ", indent) + yamlKey(parts[depth]) + ":" + br)
		indent += 2
	}
	entry, err := yamlEntry(parts[len(parts)-1], l, indent, br)
	sb.WriteString(entry)
	return splice(data, cur.end, cur.end, tailText(data, cur.end, sb.String(), br)), created, err
}
