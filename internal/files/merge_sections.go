package files

import (
	"bytes"
	"errors"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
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
	rootEnd  int      // end of the last top-level entry; -1 when there is none
	firstHdr int      // start of the first header line; the file's length when none
	arrays   []string // arrays of tables, which are not merged
	data     []byte
	ix       lineIndex
}

// secBuilder collects a secDoc while a format's scanner walks the file.
type secBuilder struct {
	doc  *secDoc
	cur  string
	skip bool
}

func newSecBuilder(data []byte) *secBuilder {
	return &secBuilder{doc: &secDoc{tables: map[string]*secTable{}, rootEnd: -1, firstHdr: len(data), data: data, ix: newLineIndex(data)}}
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
	l.text, l.line = b.doc.ix.at(b.doc.data, ls, le)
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
	ref    func(data []byte) (any, error) // an independent decoder, if there is one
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
	return cut(data, old.ls, old.le), nil
}

// taken is true when the table at ptr has no header but is defined some other
// way: by dotted keys outside it, or as an inline table or value above it. A
// header for it would be invalid.
func (d *secDoc) taken(ptr string) bool {
	if ptr == "" || d.tables[ptr] != nil {
		return false
	}
	for _, l := range d.leaves {
		if strings.HasPrefix(ptr+"/", l.ptr+"/") ||
			strings.HasPrefix(l.ptr, ptr+"/") && l.tbl != ptr && !strings.HasPrefix(l.tbl, ptr+"/") {
			return true
		}
	}
	return false
}

func (s sectioned) add(data []byte, l leaf) ([]byte, string, error) {
	d, err := s.scan(data)
	if err != nil {
		return nil, "", err
	}
	parts := ptrParts(l.ptr)
	table, name := parts[:len(parts)-1], parts[len(parts)-1]
	if d.tables[l.ptr] != nil || underAny(d.arrays, ptrOf(table)) || d.taken(ptrOf(table)) {
		return nil, "", errClash
	}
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
	created := ""
	if at < 0 {
		at, created = len(data), ptrOf(table)
		line = s.header(table) + br + line
		if len(data) > 0 {
			line = br + line // the blank line prune takes away again
		}
	}
	return splice(data, at, at, tailText(data, at, line, br)), created, nil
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
	return cut(data, start, t.he), nil
}

// TOML.

var tomlCodec = sectioned{ref: tomlReference, scan: scanTOML, key: tomlKey, header: func(table []string) string {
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

// tomlScan walks the expressions of a TOML file. Values come from the decoder
// (which also rejects what is not TOML), positions from the parser. Entries under
// an array of tables are not merged.
type tomlScan struct {
	b      *secBuilder
	data   []byte
	tree   map[string]any
	arrays []string
	table  []string
}

func scanTOML(data []byte) (*secDoc, error) {
	s := &tomlScan{b: newSecBuilder(data), data: data}
	if err := toml.Unmarshal(data, &s.tree); err != nil {
		return nil, err
	}
	var p unstable.Parser
	p.Reset(data)
	for p.NextExpression() {
		e := p.Expression()
		parts, keyEnd := tomlKeyOf(&p, e)
		var err error
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			s.header(parts, e.Kind == unstable.ArrayTable, keyEnd)
		case unstable.KeyValue:
			err = s.entry(&p, e, parts, keyEnd)
		}
		if err != nil {
			return nil, err
		}
	}
	s.b.closeTable(len(data))
	s.b.doc.arrays = s.arrays
	return s.b.doc, p.Error()
}

// tomlKeyOf is the parts of an expression's key and the offset where it ends.
func tomlKeyOf(p *unstable.Parser, e *unstable.Node) (parts []string, end int) {
	for it := e.Key(); it.Next(); {
		n := it.Node()
		parts = append(parts, string(n.Data))
		end = int(n.Raw.Offset + n.Raw.Length)
	}
	return parts, end
}

func (s *tomlScan) header(parts []string, isArray bool, keyEnd int) {
	ptr := ptrOf(parts)
	hs := lineStart(s.data, keyEnd-1)
	if isArray {
		s.arrays = append(s.arrays, ptr)
	}
	if isArray || underAny(s.arrays, ptr) {
		s.b.unsupported(hs)
		return
	}
	s.table = parts
	s.b.table(ptr, hs, lineEnd(s.data, keyEnd))
}

func (s *tomlScan) entry(p *unstable.Parser, e *unstable.Node, parts []string, keyEnd int) error {
	if s.b.skip {
		return nil
	}
	val, ok := tomlLookup(s.tree, append(append([]string{}, s.table...), parts...))
	if !ok {
		return errors.New("toml: no value for " + strings.Join(parts, "."))
	}
	start := int(e.Raw.Offset)
	vs := keyEnd
	for vs < len(s.data) && strings.IndexByte(" \t=", s.data[vs]) >= 0 {
		vs++
	}
	ve := start + int(e.Raw.Length)
	s.b.entry(parts, val, vs, ve, lineStart(s.data, start), lineEnd(s.data, ve))
	return nil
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

// trimRight moves end back over spaces, tabs and a CR.
func trimRight(d []byte, end int) int {
	for end > 0 && (d[end-1] == ' ' || d[end-1] == '\t' || d[end-1] == '\r') {
		end--
	}
	return end
}

// INI: [section] headers, key = value or key: value lines (whichever separator
// comes first), # and ; comments. A line that is none of these, an indented
// continuation line included, makes the file unparsable.

var iniCodec = sectioned{scan: scanINI, key: func(k string) string { return k }, header: func(t []string) string { return "[" + t[0] + "]" }}

func scanINI(data []byte) (*secDoc, error) {
	b := newSecBuilder(data)
	for ls := 0; ls < len(data); {
		le := lineEnd(data, ls)
		line := string(bytes.TrimRight(data[ls:le], "\r\n"))
		trimmed := strings.TrimSpace(line)
		sep := strings.IndexAny(line, "=:")
		if m := awsHeader.FindStringSubmatch(line); m != nil {
			b.table("/"+esc(strings.TrimSpace(m[1])), ls, le)
		} else if trimmed != "" && trimmed[0] != '#' && trimmed[0] != ';' {
			if line[0] == ' ' || line[0] == '\t' || sep <= 0 {
				return nil, errors.New("ini: not a key line (continuation lines are not supported)")
			}
			v := strings.TrimSpace(line[sep+1:])
			vs := ls + sep + 1 + len(line[sep+1:]) - len(strings.TrimLeft(line[sep+1:], " \t"))
			b.entry([]string{strings.TrimSpace(line[:sep])}, v, vs, vs+len(v), ls, le)
		}
		ls = le
	}
	b.closeTable(len(data))
	return b.doc, nil
}
