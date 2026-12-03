package files

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// The YAML codec merges maps of scalars and block lists. A list is one value.
// Anything else (anchors, multiple documents, flow maps at the top, tabs) is
// reported as unparsable and left alone.

type yline struct {
	ls, le, indent int
	text           string // after the indent, without the line ending
}

// ynode is one map entry: its lines, and its value.
type ynode struct {
	key, ptr string
	ls, le   int // the entry: from its key line to the last line of its content
	vs, ve   int // the value: a scalar's text, or a list's item lines
	val      any
	kids     []*ynode // a map
	list     bool
	indent   int // of the key line
}

type ydoc struct {
	nodes  []*ynode
	indent int
	data   []byte
}

type yamlC struct{}

var yamlCodec yamlC

func yamlLines(data []byte) ([]yline, error) {
	var out []yline
	for ls := 0; ls < len(data); {
		le := lineEnd(data, ls)
		raw := strings.TrimRight(string(data[ls:le]), "\r\n")
		t := strings.TrimLeft(raw, " ")
		switch {
		case strings.HasPrefix(t, "\t"), t == "---", t == "...":
			return nil, errors.New("yaml: unsupported syntax")
		case t != "" && !strings.HasPrefix(t, "#"):
			out = append(out, yline{ls, le, len(raw) - len(t), strings.TrimRight(t, " \t")})
		}
		ls = le
	}
	return out, nil
}

func parseYAML(data []byte) (*ydoc, error) {
	lines, err := yamlLines(data)
	if err != nil || len(lines) == 0 {
		return &ydoc{data: data}, err
	}
	nodes, next, err := parseYMap(data, lines, 0, lines[0].indent, "")
	if err == nil && next < len(lines) {
		err = errors.New("yaml: bad indentation")
	}
	return &ydoc{nodes: nodes, indent: lines[0].indent, data: data}, err
}

func isItem(text string) bool { return text == "-" || strings.HasPrefix(text, "- ") }

// splitKey splits "key: value" into the key and the offset just past the colon.
func splitKey(text string) (key string, after int, ok bool) {
	if text != "" && (text[0] == '"' || text[0] == '\'') {
		end := strings.IndexByte(text[1:], text[0])
		if end < 0 || end+2 >= len(text) || text[end+2] != ':' {
			return "", 0, false
		}
		return text[1 : end+1], end + 3, true
	}
	i := strings.Index(text, ": ")
	if i < 0 && strings.HasSuffix(text, ":") {
		i = len(text) - 1
	}
	if i <= 0 {
		return "", 0, false
	}
	return text[:i], i + 1, true
}

// stripComment drops a trailing " # comment" outside quotes, and trailing space.
func stripComment(s string) string {
	var q byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case q != 0:
			if c == '\\' && q == '"' {
				i++
			} else if c == q {
				q = 0
			}
		case (c == '"' || c == '\'') && (i == 0 || s[i-1] == ' '):
			q = c
		case c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return strings.TrimRight(s[:i], " \t")
		}
	}
	return strings.TrimRight(s, " \t")
}

func yamlScalar(s string) any {
	switch {
	case s == "" || s == "~" || s == "null":
		return nil
	case s == "true":
		return true
	case s == "false":
		return false
	case len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"':
		return yamlDoubleQuoted(s[1 : len(s)-1])
	case len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'':
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	var v any
	if (s[0] == '[' || s[0] == '{') && json.Unmarshal([]byte(s), &v) == nil {
		return v
	}
	return s
}

var yamlEscapes = map[byte]string{'0': "\x00", 'a': "\a", 'b': "\b", 't': "\t", '\t': "\t", 'n': "\n", 'v': "\v", 'f': "\f",
	'r': "\r", 'e': "\x1b", ' ': " ", '"': "\"", '/': "/", '\\': "\\", 'N': "\u0085", '_': "\u00a0", 'L': "\u2028", 'P': "\u2029"}

// yamlDoubleQuoted decodes the escapes of a YAML double-quoted scalar.
func yamlDoubleQuoted(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			sb.WriteByte(s[i])
			continue
		}
		i++
		if r, ok := yamlEscapes[s[i]]; ok {
			sb.WriteString(r)
			continue
		}
		width := map[byte]int{'x': 2, 'u': 4, 'U': 8}[s[i]]
		if n, err := strconv.ParseUint(s[i+1:min(i+1+width, len(s))], 16, 32); width > 0 && err == nil {
			sb.WriteRune(rune(n))
			i += width
		} else {
			sb.WriteString(s[i-1 : i+1])
		}
	}
	return sb.String()
}

// yamlAdvanced is syntax this codec does not merge: anchors, aliases, tags and
// merge keys.
func yamlAdvanced(key, value string) bool {
	return key == "<<" || value != "" && strings.ContainsRune("&*!", rune(value[0]))
}

func parseYMap(data []byte, lines []yline, i, indent int, parent string) (nodes []*ynode, next int, err error) {
	for i < len(lines) && lines[i].indent == indent {
		n, err := parseYEntry(data, lines, &i, parent)
		if err != nil {
			return nil, 0, err
		}
		nodes = append(nodes, n)
	}
	if i < len(lines) && lines[i].indent > indent {
		return nil, 0, errors.New("yaml: bad indentation")
	}
	return nodes, i, nil
}

// parseYEntry reads the key at lines[*i] and its value, a scalar or a block.
func parseYEntry(data []byte, lines []yline, i *int, parent string) (*ynode, error) {
	ln := lines[*i]
	key, after, ok := splitKey(ln.text)
	if !ok {
		return nil, errors.New("yaml: not a key: " + ln.text)
	}
	n := &ynode{key: key, ptr: parent + "/" + esc(key), ls: ln.ls, le: ln.le, indent: ln.indent}
	rest := strings.TrimLeft(ln.text[after:], " ")
	text := stripComment(rest)
	if yamlAdvanced(key, text) {
		return nil, errors.New("yaml: anchors, aliases, tags and merge keys are not supported")
	}
	n.vs = ln.ls + ln.indent + len(ln.text) - len(rest)
	n.ve = n.vs
	*i++
	switch {
	case text == "":
		n.vs = ln.ls + ln.indent + after
		n.ve = n.vs
		return n, parseYBlock(data, lines, i, n)
	case text[0] == '|' || text[0] == '>':
		for *i < len(lines) && lines[*i].indent > ln.indent {
			n.le = lines[*i].le
			*i++
		}
		n.ve = trimRight(data, n.le)
		n.val = string(data[n.vs:n.ve])
	default:
		n.ve = n.vs + len(text)
		n.val = yamlScalar(text)
	}
	return n, nil
}

// parseYBlock reads what follows a key with no value on its line: a list, a
// map, or nothing (a null).
func parseYBlock(data []byte, lines []yline, i *int, n *ynode) (err error) {
	if *i >= len(lines) {
		return nil
	}
	next := lines[*i]
	switch {
	case isItem(next.text) && next.indent >= n.indent:
		return parseYList(data, lines, i, n)
	case next.indent > n.indent:
		if n.kids, *i, err = parseYMap(data, lines, *i, next.indent, n.ptr); err == nil {
			n.le = n.kids[len(n.kids)-1].le
		}
	}
	return err
}

// parseYList reads the block list at lines[*i] into n.
func parseYList(data []byte, lines []yline, i *int, n *ynode) error {
	indent := lines[*i].indent
	n.list, n.vs, n.val = true, lines[*i].ls, []any{}
	for *i < len(lines) && lines[*i].indent == indent && isItem(lines[*i].text) {
		ln := lines[*i]
		rest := strings.TrimLeft(strings.TrimPrefix(ln.text, "-"), " ")
		sub := []yline{{ln.ls, ln.le, indent + len(ln.text) - len(rest), rest}}
		for *i++; *i < len(lines) && lines[*i].indent > indent; *i++ {
			sub = append(sub, lines[*i])
		}
		v, err := yamlItem(data, sub)
		if err != nil {
			return err
		}
		n.val = append(n.val.([]any), v)
		n.le, n.ve = sub[len(sub)-1].le, sub[len(sub)-1].le
	}
	return nil
}

// yamlItem is the value of one list item: a scalar or a map of scalars.
func yamlItem(data []byte, sub []yline) (any, error) {
	first := sub[0]
	if first.text == "" && len(sub) > 1 {
		first, sub = sub[1], sub[1:]
	}
	if _, _, isKey := splitKey(first.text); !isKey {
		if len(sub) > 1 || isItem(first.text) {
			return nil, errors.New("yaml: unsupported list item")
		}
		text := stripComment(first.text)
		if yamlAdvanced("", text) {
			return nil, errors.New("yaml: anchors, aliases and tags are not supported")
		}
		return yamlScalar(text), nil
	}
	kids, next, err := parseYMap(data, sub, 0, first.indent, "")
	if err == nil && next < len(sub) {
		err = errors.New("yaml: bad list item")
	}
	return yValue(kids), err
}

func yValue(kids []*ynode) map[string]any {
	m := map[string]any{}
	for _, k := range kids {
		if k.kids != nil {
			m[k.key] = yValue(k.kids)
		} else {
			m[k.key] = k.val
		}
	}
	return m
}

func (d *ydoc) find(ptr string) *ynode {
	var walk func(ns []*ynode) *ynode
	walk = func(ns []*ynode) *ynode {
		for _, n := range ns {
			if n.ptr == ptr {
				return n
			}
			if strings.HasPrefix(ptr, n.ptr+"/") {
				return walk(n.kids)
			}
		}
		return nil
	}
	return walk(d.nodes)
}

func (d *ydoc) leaves() []leaf {
	var out []leaf
	var walk func(ns []*ynode)
	walk = func(ns []*ynode) {
		for _, n := range ns {
			if n.kids != nil {
				walk(n.kids)
				continue
			}
			raw := string(d.data[n.vs:n.ve])
			out = append(out, leaf{ptr: n.ptr, val: norm(n.val), raw: raw})
		}
	}
	walk(d.nodes)
	return out
}

func (yamlC) leaves(data []byte) ([]leaf, error) {
	d, err := parseYAML(data)
	if err != nil {
		return nil, err
	}
	return d.leaves(), nil
}

func blockList(raw string) bool { return isItem(strings.TrimSpace(raw)) }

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

// entry is the lines of one key at an indent.
func yamlEntry(key string, l leaf, indent int, br string) string {
	pad := strings.Repeat(" ", indent) + yamlKey(key) + ":"
	switch {
	case blockList(l.raw):
		return pad + br + reindent(l.raw, indent+2, br)
	case l.raw == "":
		return pad + br
	}
	return pad + " " + l.raw + br
}

func (y yamlC) set(data []byte, l leaf) ([]byte, error) {
	d, err := parseYAML(data)
	if err != nil {
		return nil, err
	}
	n := d.find(l.ptr)
	switch {
	case n == nil:
		return nil, errors.New("no such key: " + l.ptr)
	case n.list != blockList(l.raw):
		out, err := y.del(data, l.ptr)
		if err != nil {
			return nil, err
		}
		out, _, err = y.add(out, l)
		return out, err
	case n.list:
		return splice(data, n.vs, n.ve, reindent(l.raw, d.itemIndent(n), lineBreak(data))), nil
	case n.vs == n.ve:
		return splice(data, n.vs, n.ve, " "+l.raw), nil
	}
	return splice(data, n.vs, n.ve, l.raw), nil
}

// itemIndent is the indent of a list's items.
func (d *ydoc) itemIndent(n *ynode) int {
	rest := d.data[n.vs:]
	return len(rest) - len(bytes.TrimLeft(rest, " "))
}

func (yamlC) del(data []byte, ptr string) ([]byte, error) {
	d, err := parseYAML(data)
	if err != nil {
		return nil, err
	}
	n := d.find(ptr)
	if n == nil {
		return nil, errors.New("no such key: " + ptr)
	}
	return cut(data, n.ls, n.le), nil
}

func (yamlC) add(data []byte, l leaf) ([]byte, string, error) {
	d, err := parseYAML(data)
	if err != nil {
		return nil, "", err
	}
	parts := ptrParts(l.ptr)
	nodes, indent, at, depth := d.nodes, d.indent, len(data), 0
	for ; depth < len(parts)-1; depth++ {
		var n *ynode
		for _, c := range nodes {
			if c.key == parts[depth] {
				n = c
			}
		}
		if n == nil {
			break
		}
		if n.kids == nil {
			return nil, "", errors.New("yaml: cannot add under a value: " + n.ptr)
		}
		nodes, indent, at = n.kids, n.kids[0].indent, n.le
	}
	br := lineBreak(data)
	var sb strings.Builder
	created := ""
	if depth < len(parts)-1 {
		created = ptrOf(parts[:depth+1])
	}
	for ; depth < len(parts)-1; depth++ {
		sb.WriteString(strings.Repeat(" ", indent) + yamlKey(parts[depth]) + ":" + br)
		indent += 2
	}
	sb.WriteString(yamlEntry(parts[len(parts)-1], l, indent, br))
	return splice(data, at, at, tailText(data, at, sb.String(), br)), created, nil
}

func (yamlC) prune(data []byte, ptr string) ([]byte, error) {
	d, err := parseYAML(data)
	if err != nil {
		return nil, err
	}
	if n := d.find(ptr); n != nil && n.kids == nil && !n.list && n.val == nil && n.vs == n.ve {
		return cut(data, n.ls, n.le), nil
	}
	return data, nil
}
