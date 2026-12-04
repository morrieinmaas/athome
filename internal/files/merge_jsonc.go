package files

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/tailscale/hujson"
)

// The JSONC codec reads and edits JSON with comments and trailing commas through
// hujson's syntax tree, which packs back to the same bytes except where an edit
// touched it. An object is a container; scalars, arrays and an empty object are
// values. A repeated key at any depth makes the file unparsable.

type jdoc struct {
	root *hujson.Value // nil for a blank file
	bom  []byte
	body []byte
	ix   lineIndex
}

type jsoncC struct{}

var jsoncCodec jsoncC

var utf8BOM = []byte("\xef\xbb\xbf")

func parseJSONC(data []byte) (*jdoc, error) {
	d := &jdoc{body: bytes.TrimPrefix(data, utf8BOM)}
	d.bom, d.ix = data[:len(data)-len(d.body)], newLineIndex(d.body)
	if blankBytes(d.body) {
		return d, nil
	}
	v, err := hujson.Parse(d.body)
	if err != nil {
		return nil, err
	}
	if _, ok := v.Value.(*hujson.Object); !ok {
		return nil, errors.New("jsonc: not an object")
	}
	d.root = &v
	return d, checkJSONKeys(v)
}

func blankBytes(b []byte) bool { return len(bytes.TrimSpace(b)) == 0 }

func (d *jdoc) pack() []byte { return append(slices.Clone(d.bom), d.root.Pack()...) }

func jsonKey(m hujson.ObjectMember) string {
	var key string
	json.Unmarshal(m.Name.Value.(hujson.Literal), &key)
	return key
}

// checkJSONKeys rejects a repeated key in any object, at any depth.
func checkJSONKeys(v hujson.Value) error {
	var err error
	for x := range v.All() {
		if o, ok := x.Value.(*hujson.Object); ok {
			seen := map[string]bool{}
			for _, m := range o.Members {
				if k := jsonKey(m); seen[k] {
					err = errors.New("jsonc: repeated key " + k)
				} else {
					seen[k] = true
				}
			}
		}
	}
	return err
}

func jsonDecode(v hujson.Value) (out any, err error) {
	c := hujson.Value{Value: v.Value}.Clone()
	c.Standardize()
	dec := json.NewDecoder(bytes.NewReader(c.Pack()))
	dec.UseNumber()
	return out, dec.Decode(&out)
}

func (jsoncC) leaves(data []byte) (out []leaf, err error) {
	d, err := parseJSONC(data)
	if err != nil || d.root == nil {
		return nil, err
	}
	var walk func(host *hujson.Value, ptr string) error
	walk = func(host *hujson.Value, ptr string) error {
		o := host.Value.(*hujson.Object)
		for i, m := range o.Members {
			p := ptr + "/" + esc(jsonKey(m))
			if sub, ok := m.Value.Value.(*hujson.Object); ok && len(sub.Members) > 0 {
				if err := walk(&o.Members[i].Value, p); err != nil {
					return err
				}
				continue
			}
			val, err := jsonDecode(m.Value)
			if err != nil {
				return err
			}
			text, line := d.ix.at(d.body, m.Name.StartOffset, m.Value.EndOffset)
			out = append(out, leaf{ptr: p, val: norm(val), raw: string(hujson.Value{Value: m.Value.Value}.Pack()), text: text, line: line, shared: d.sharesBraces(host, m)})
		}
		return nil
	}
	return out, walk(d.root, "")
}

// member finds the member at ptr, a value and never a container, and the object
// it is in, and the value that holds that object.
func (d *jdoc) member(ptr string) (*hujson.Object, int, *hujson.Value) {
	if d.root == nil {
		return nil, 0, nil
	}
	host := d.root
	o := host.Value.(*hujson.Object)
	parts := ptrParts(ptr)
	for i, part := range parts {
		at := slices.IndexFunc(o.Members, func(m hujson.ObjectMember) bool { return jsonKey(m) == part })
		if at < 0 {
			return nil, 0, nil
		}
		sub, isObj := o.Members[at].Value.Value.(*hujson.Object)
		switch {
		case i == len(parts)-1 && (!isObj || len(sub.Members) == 0):
			return o, at, host
		case !isObj || i == len(parts)-1:
			return nil, 0, nil
		}
		host, o = &o.Members[at].Value, sub
	}
	return nil, 0, nil
}

// sharesBraces is true when the member's lines also hold a brace of the object
// it is in, which an edit of the member would rewrite.
func (d *jdoc) sharesBraces(host *hujson.Value, m hujson.ObjectMember) bool {
	first, last := d.ix.of(m.Name.StartOffset), d.ix.of(max(m.Value.EndOffset-1, m.Name.StartOffset))
	open, shut := d.ix.of(host.StartOffset), d.ix.of(host.EndOffset-1)
	return open >= first && open <= last || shut >= first && shut <= last
}

func jsonRaw(raw string) (hujson.ValueTrimmed, error) {
	v, err := hujson.Parse([]byte(raw))
	return v.Value, err
}

func (jsoncC) set(data []byte, l leaf) ([]byte, error) {
	d, err := parseJSONC(data)
	if err != nil {
		return nil, err
	}
	o, i, host := d.member(l.ptr)
	if o == nil {
		return nil, errors.New("no such key: " + l.ptr)
	}
	if d.sharesBraces(host, o.Members[i]) {
		return nil, errClash
	}
	if o.Members[i].Value.Value, err = jsonRaw(withBreak(l.raw, lineBreak(data))); err != nil {
		return nil, err
	}
	return d.pack(), nil
}

// commentsOf is what of an Extra is more than whitespace, without the layout
// around it, so it can move to a neighbour when a member goes.
func commentsOf(e hujson.Extra) string {
	if e.IsStandard() {
		return ""
	}
	return strings.TrimRight(string(e), " \t\r\n")
}

// joinExtra puts kept comments before what follows them; a line comment must
// still end in a newline, or it would swallow what comes next.
func joinExtra(keep, next string) hujson.Extra {
	last := keep[strings.LastIndex(keep, "\n")+1:]
	if strings.Contains(last, "//") && !strings.HasPrefix(strings.TrimLeft(next, " \t"), "\n") && !strings.HasPrefix(strings.TrimLeft(next, " \t"), "\r") {
		keep += "\n"
	}
	return hujson.Extra(keep + next)
}

func (jsoncC) del(data []byte, ptr string) ([]byte, error) {
	d, err := parseJSONC(data)
	if err != nil {
		return nil, err
	}
	o, i, host := d.member(ptr)
	if o == nil {
		return nil, errors.New("no such key: " + ptr)
	}
	if d.sharesBraces(host, o.Members[i]) {
		return nil, errClash
	}
	keep := commentsOf(o.Members[i].Name.BeforeExtra)
	trailing := o.Members[i].Value.AfterExtra != nil
	switch {
	case i < len(o.Members)-1:
		next := &o.Members[i+1].Name
		next.BeforeExtra = joinExtra(keep, string(next.BeforeExtra))
	case i > 0 && trailing: // the member before it takes over the trailing comma
		prev := &o.Members[i-1].Value
		if prev.AfterExtra == nil {
			prev.AfterExtra = hujson.Extra{}
		}
		o.AfterExtra = joinExtra(keep, string(o.AfterExtra))
	case i > 0:
		prev := &o.Members[i-1].Value
		o.AfterExtra = joinExtra(keep, string(prev.AfterExtra)+string(o.AfterExtra))
		prev.AfterExtra = nil
	default:
		o.AfterExtra = joinExtra(keep, string(o.AfterExtra))
	}
	o.Members = slices.Delete(o.Members, i, i+1)
	return d.pack(), nil
}

func jsonStr(s string) hujson.Literal { return hujson.String(s) }

// jsonNest renders the value of the first name of a chain of missing objects,
// raw at the bottom, one member per line.
func jsonNest(chain []string, raw, ind, br string) string {
	if len(chain) == 1 {
		return raw
	}
	in := ind + "  "
	return "{" + br + in + string(jsonStr(chain[1])) + ": " + jsonNest(chain[1:], raw, in, br) + br + ind + "}"
}

// indentAt is the indent of the line holding the offset.
func indentAt(body []byte, at int) string {
	line := body[bytes.LastIndexByte(body[:at], '\n')+1 : at]
	return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
}

func (jsoncC) add(data []byte, l leaf) ([]byte, string, error) {
	d, err := parseJSONC(data)
	if err != nil {
		return nil, "", err
	}
	br := lineBreak(data)
	parts, created := ptrParts(l.ptr), ""
	if d.root == nil { // the object goes after the blank bytes
		d.body = append(d.body, "{"+br+"}"+br...)
		root, err := hujson.Parse(d.body)
		if err != nil {
			return nil, "", err
		}
		d.root, created = &root, rootPtr
	}
	host, depth := d.root, 0
	for ; depth < len(parts)-1; depth++ {
		o := host.Value.(*hujson.Object)
		i := slices.IndexFunc(o.Members, func(m hujson.ObjectMember) bool { return jsonKey(m) == parts[depth] })
		if i < 0 {
			break
		}
		if _, ok := o.Members[i].Value.Value.(*hujson.Object); !ok {
			return nil, "", errClash
		}
		host = &o.Members[i].Value
	}
	err = addMember(host, d.body, parts[depth:], l.raw, br)
	if created == "" {
		created = createdAt(parts, depth)
	}
	return d.pack(), created, err
}

// addMember appends the chain (missing objects, then the key) as a member of
// the object in host: after the last member in its style and trailing comma, or
// into an empty one. An object whose lines it would have to change (members or
// the closing brace sharing a line) is the user's: errClash.
func addMember(host *hujson.Value, body []byte, chain []string, raw, br string) error {
	o := host.Value.(*hujson.Object)
	if !strings.Contains(string(o.AfterExtra), "\n") {
		return errClash
	}
	ind, trailing := indentAt(body, host.StartOffset)+"  ", false
	if n := len(o.Members); n > 0 {
		last := o.Members[n-1]
		lead := string(last.Name.BeforeExtra)
		if !strings.Contains(lead, "\n") {
			return errClash
		}
		ind, trailing = lead[strings.LastIndex(lead, "\n")+1:], last.Value.AfterExtra != nil
		ind = ind[:len(ind)-len(strings.TrimLeft(ind, " \t"))]
	}
	val, err := jsonRaw(jsonNest(chain, withBreak(raw, br), ind, br))
	if err != nil {
		return err
	}
	// A comment that ends the last member's line stays on that line, after the comma.
	before := br + ind
	if end := strings.Index(string(o.AfterExtra), "\n"); end > 0 && !hujson.Extra(o.AfterExtra[:end]).IsStandard() {
		if open := strings.LastIndex(string(o.AfterExtra[:end]), "/*"); open >= 0 && !strings.Contains(string(o.AfterExtra[open:end]), "*/") {
			return errClash // a block comment that goes on past the line
		}
		end = len(strings.TrimSuffix(string(o.AfterExtra[:end]), "\r")) // the line ending stays with the brace
		before, o.AfterExtra = string(o.AfterExtra[:end])+before, o.AfterExtra[end:]
	}
	m := hujson.ObjectMember{Name: hujson.Value{BeforeExtra: hujson.Extra(before), Value: jsonStr(chain[0])}, Value: hujson.Value{BeforeExtra: hujson.Extra(" "), Value: val}}
	if trailing {
		m.Value.AfterExtra = hujson.Extra{}
	}
	o.Members = append(o.Members, m)
	return nil
}
