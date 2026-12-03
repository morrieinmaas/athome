package files

import (
	"bytes"
	"errors"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// secLeaf is a leaf with the byte ranges a splice needs: the value, and the
// whole entry (its lines).
type secLeaf struct {
	leaf
	vs, ve, ls, le int
	tbl            string // pointer of the table it sits in; "" for the top level
}

type secTable struct {
	hs, he int // header line
	last   int // end of the table's last entry, else of its header
	end    int // start of the next header, or the end of the file
}

// secDoc is a file of top-level entries followed by tables or sections.
type secDoc struct {
	leaves   []secLeaf
	tables   map[string]*secTable
	rootEnd  int // end of the last top-level entry; -1 when there is none
	firstHdr int // start of the first header line; the file's length when none
	data     []byte
}

// secBuilder collects a secDoc while a format's scanner walks the file.
type secBuilder struct {
	doc  *secDoc
	cur  string
	skip bool
}

func newSecBuilder(data []byte) *secBuilder {
	return &secBuilder{doc: &secDoc{tables: map[string]*secTable{}, rootEnd: -1, firstHdr: len(data), data: data}}
}

func (b *secBuilder) closeTable(at int) {
	if t := b.doc.tables[b.cur]; t != nil {
		t.end = at
	}
}

// table starts the table at ptr, whose header is data[hs:he].
func (b *secBuilder) table(ptr string, hs, he int) {
	b.closeTable(hs)
	b.doc.firstHdr = min(b.doc.firstHdr, hs)
	b.doc.tables[ptr] = &secTable{hs: hs, he: he, last: he, end: len(b.doc.data)}
	b.cur, b.skip = ptr, false
}

// unsupported starts a table whose entries are never merged.
func (b *secBuilder) unsupported(hs int) {
	b.closeTable(hs)
	b.doc.firstHdr = min(b.doc.firstHdr, hs)
	b.cur, b.skip = "\x00", true
}

// entry adds a leaf named by key parts in the current table.
func (b *secBuilder) entry(parts []string, val any, vs, ve, ls, le int) {
	if b.skip {
		return
	}
	l := secLeaf{vs: vs, ve: ve, ls: ls, le: le, tbl: b.cur}
	l.ptr, l.val, l.raw = b.cur+ptrOf(parts), norm(val), string(b.doc.data[vs:ve])
	b.doc.leaves = append(b.doc.leaves, l)
	if t := b.doc.tables[b.cur]; t != nil {
		t.last = le
	} else {
		b.doc.rootEnd = le
	}
}

func ptrOf(parts []string) string {
	var sb strings.Builder
	for _, p := range parts {
		sb.WriteString("/" + esc(p))
	}
	return sb.String()
}

// lineEnd is the offset just past the newline of the line holding i.
func lineEnd(data []byte, i int) int {
	if j := bytes.IndexByte(data[i:], '\n'); j >= 0 {
		return i + j + 1
	}
	return len(data)
}

// sectioned is the codec of a format that is top-level entries then tables or
// sections (TOML and INI); a format supplies how to scan, quote and head.
type sectioned struct {
	scan   func(data []byte) (*secDoc, error)
	key    func(name string) string
	header func(table []string) string
}

func (s sectioned) leaves(data []byte) ([]leaf, error) {
	d, err := s.scan(data)
	if err != nil {
		return nil, err
	}
	out := make([]leaf, len(d.leaves))
	for i, l := range d.leaves {
		out[i] = l.leaf
	}
	return out, nil
}

func (d *secDoc) find(ptr string) (secLeaf, error) {
	for _, l := range d.leaves {
		if l.ptr == ptr {
			return l, nil
		}
	}
	return secLeaf{}, errors.New("no such key: " + ptr)
}

func (s sectioned) set(data []byte, l leaf) ([]byte, error) {
	d, err := s.scan(data)
	if err != nil {
		return nil, err
	}
	old, err := d.find(l.ptr)
	if err != nil {
		return nil, err
	}
	return splice(data, old.vs, old.ve, l.raw), nil
}

func (s sectioned) del(data []byte, ptr string) ([]byte, error) {
	d, err := s.scan(data)
	if err != nil {
		return nil, err
	}
	old, err := d.find(ptr)
	if err != nil {
		return nil, err
	}
	return splice(data, old.ls, old.le, ""), nil
}

func (s sectioned) add(data []byte, l leaf) ([]byte, string, error) {
	d, err := s.scan(data)
	if err != nil {
		return nil, "", err
	}
	parts := ptrParts(l.ptr)
	table, name := parts[:len(parts)-1], parts[len(parts)-1]
	br := lineBreak(data)
	line := s.key(name) + " = " + l.raw + br
	at := -1
	switch t := d.tables[ptrOf(table)]; {
	case len(table) == 0:
		at = d.firstHdr
		if d.rootEnd >= 0 {
			at = d.rootEnd
		}
	case t != nil:
		at = t.last
	}
	if at >= 0 {
		if at > 0 && data[at-1] != '\n' {
			line = br + line
		}
		return splice(data, at, at, line), "", nil
	}
	text := s.header(table) + br + line
	if len(data) > 0 {
		if !endsLine(data) {
			text = br + text
		}
		if !bytes.HasSuffix(data, []byte("\n\n")) && !bytes.HasSuffix(data, []byte("\n\r\n")) {
			text = br + text
		}
	}
	return splice(data, len(data), len(data), text), ptrOf(table), nil
}

// prune removes the table at ptr when nothing but blank lines is in it, with
// the blank line before its header.
func (s sectioned) prune(data []byte, ptr string) ([]byte, error) {
	d, err := s.scan(data)
	if err != nil {
		return nil, err
	}
	t := d.tables[ptr]
	if t == nil || len(bytes.TrimSpace(data[t.he:t.end])) > 0 {
		return data, nil
	}
	start := t.hs
	if prev := bytes.LastIndexByte(data[:max(start-1, 0)], '\n') + 1; start > 0 && len(bytes.TrimSpace(data[prev:start])) == 0 {
		start = prev
	}
	return splice(data, start, t.he, ""), nil
}

// TOML.

var tomlCodec = sectioned{scan: scanTOML, key: tomlKey, header: func(table []string) string {
	keys := make([]string, len(table))
	for i, k := range table {
		keys[i] = tomlKey(k)
	}
	return "[" + strings.Join(keys, ".") + "]"
}}

func tomlKey(k string) string {
	if k != "" && strings.Trim(k, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") == "" {
		return k
	}
	return strconv.Quote(k)
}

// scanTOML finds where each value sits. The values come from the TOML decoder,
// which also rejects a file that is not TOML. Entries under an array of tables
// are not merged.
func scanTOML(data []byte) (*secDoc, error) {
	var tree map[string]any
	if _, err := toml.Decode(string(data), &tree); err != nil {
		return nil, err
	}
	b := newSecBuilder(data)
	var arrays []string
	var table []string
	for ls := 0; ls < len(data); {
		le := lineEnd(data, ls)
		t := bytes.TrimLeft(data[ls:le], " \t")
		at := le - len(t)
		switch {
		case len(bytes.TrimSpace(t)) == 0 || t[0] == '#':
		case t[0] == '[':
			isArray := bytes.HasPrefix(t, []byte("[["))
			parts, _, err := tomlKeyParts(data, at+1+btoi(isArray), ']')
			if err != nil {
				return nil, err
			}
			ptr := ptrOf(parts)
			if isArray {
				arrays = append(arrays, ptr)
			}
			if isArray || underAny(arrays, ptr) {
				b.unsupported(ls)
				break
			}
			table = parts
			b.table(ptr, ls, le)
		default:
			parts, vs, err := tomlKeyParts(data, at, '=')
			if err != nil {
				return nil, err
			}
			ve := tomlValueEnd(data, vs)
			le = lineEnd(data, ve)
			if !b.skip {
				val, ok := tomlLookup(tree, append(append([]string{}, table...), parts...))
				if !ok {
					return nil, errors.New("toml: no value for " + strings.Join(parts, "."))
				}
				b.entry(parts, val, vs, ve, ls, le)
			}
		}
		ls = le
	}
	b.closeTable(len(data))
	return b.doc, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func underAny(prefixes []string, ptr string) bool {
	for _, p := range prefixes {
		if ptr == p || strings.HasPrefix(ptr, p+"/") {
			return true
		}
	}
	return false
}

func tomlLookup(tree map[string]any, parts []string) (any, bool) {
	var v any = tree
	for _, p := range parts {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = m[p]; !ok {
			return nil, false
		}
	}
	return v, true
}

// tomlKeyParts reads a dotted key from i up to the byte end, and returns the
// index after it (and after the spaces that follow an '=').
func tomlKeyParts(data []byte, i int, end byte) (parts []string, next int, err error) {
	for i < len(data) {
		for i < len(data) && (data[i] == ' ' || data[i] == '\t') {
			i++
		}
		if i >= len(data) {
			break
		}
		switch c := data[i]; {
		case c == end:
			i++
			for end == '=' && i < len(data) && (data[i] == ' ' || data[i] == '\t') {
				i++
			}
			return parts, i, nil
		case c == '.':
			i++
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(data) && data[j] != c && data[j] != '\n' {
				j += 1 + btoi(c == '"' && data[j] == '\\')
			}
			if j >= len(data) || data[j] != c {
				return nil, 0, errors.New("toml: unterminated key")
			}
			k := string(data[i+1 : j])
			if c == '"' {
				if k, err = strconv.Unquote(`"` + k + `"`); err != nil {
					return nil, 0, err
				}
			}
			parts, i = append(parts, k), j+1
		default:
			j := i
			for j < len(data) && strings.IndexByte("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-", data[j]) >= 0 {
				j++
			}
			if j == i {
				return nil, 0, errors.New("toml: bad key")
			}
			parts, i = append(parts, string(data[i:j])), j
		}
	}
	return nil, 0, errors.New("toml: key without end")
}

// tomlValueEnd is the offset just past the value that starts at i: strings
// (multi-line too) and brackets are matched, and a comment or the newline at
// the outermost level ends it.
func tomlValueEnd(d []byte, i int) int {
	depth := 0
	for i < len(d) {
		switch c := d[i]; {
		case c == '"' || c == '\'':
			q := string([]byte{c, c, c})
			if bytes.HasPrefix(d[i:], []byte(q)) {
				j := bytes.Index(d[i+3:], []byte(q))
				if j < 0 {
					return len(d)
				}
				i += 3 + j + 3
				for i < len(d) && d[i] == c { // a quote may close the string right before the delimiter
					i++
				}
				continue
			}
			i++
			for i < len(d) && d[i] != c && d[i] != '\n' {
				i += 1 + btoi(c == '"' && d[i] == '\\')
			}
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			depth--
		case c == '#' && depth == 0, c == '\n' && depth == 0:
			return trimRight(d, i)
		case c == '#':
			for i < len(d) && d[i] != '\n' {
				i++
			}
			continue
		}
		i++
	}
	return trimRight(d, len(d))
}

// trimRight moves end back over spaces, tabs and a CR.
func trimRight(d []byte, end int) int {
	for end > 0 && (d[end-1] == ' ' || d[end-1] == '\t' || d[end-1] == '\r') {
		end--
	}
	return end
}

// INI: [section] headers, key = value or key: value lines, # and ; comments.

var iniCodec = sectioned{scan: scanINI, key: func(k string) string { return k }, header: func(t []string) string { return "[" + t[0] + "]" }}

func scanINI(data []byte) (*secDoc, error) {
	b := newSecBuilder(data)
	for ls := 0; ls < len(data); {
		le := lineEnd(data, ls)
		t := bytes.TrimLeft(data[ls:le], " \t")
		at := le - len(t)
		line := string(bytes.TrimRight(t, "\r\n"))
		switch {
		case line == "" || line[0] == '#' || line[0] == ';':
		case line[0] == '[':
			name, _, ok := strings.Cut(line[1:], "]")
			if !ok {
				return nil, errors.New("ini: bad section header")
			}
			b.table("/"+esc(strings.TrimSpace(name)), ls, le)
		default:
			i := strings.IndexAny(line, "=:")
			if i <= 0 {
				return nil, errors.New("ini: line without a key")
			}
			vs := at + i + 1
			for vs < len(data) && (data[vs] == ' ' || data[vs] == '\t') {
				vs++
			}
			ve := trimRight(data, at+len(line))
			ve = max(ve, vs)
			b.entry([]string{strings.TrimSpace(line[:i])}, string(data[vs:ve]), vs, ve, ls, le)
		}
		ls = le
	}
	b.closeTable(len(data))
	return b.doc, nil
}
