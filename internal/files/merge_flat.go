package files

import (
	"bytes"
	"errors"
	"strings"
)

// batC is bat's config: one flag per line. A flag is keyed by its name, and a
// batRepeatable one (--map-syntax) by its name and first argument.
type batC struct{}

var batCodec batC

var batRepeatable = map[string]bool{"--map-syntax": true}

type batLine struct {
	ptr, text string
	ls, le    int
}

func scanBat(data []byte) []batLine {
	var out []batLine
	for ls := 0; ls < len(data); {
		le := lineEnd(data, ls)
		text := strings.TrimSpace(string(data[ls:le]))
		if text != "" && !strings.HasPrefix(text, "#") {
			name, arg, _ := strings.Cut(text, "=")
			if i := strings.IndexAny(text, " \t"); i > 0 && i < len(name) {
				name, arg = text[:i], text[i:]
			}
			ptr := "/" + esc(name)
			if batRepeatable[name] {
				ptr += "/" + esc(firstArg(arg))
			}
			out = append(out, batLine{ptr, text, ls, le})
		}
		ls = le
	}
	return out
}

// firstArg is a flag's first argument: a quoted one whole, else up to a space.
func firstArg(arg string) string {
	arg = strings.TrimSpace(arg)
	if arg != "" && (arg[0] == '"' || arg[0] == '\'') {
		if end := strings.IndexByte(arg[1:], arg[0]); end >= 0 {
			return arg[1 : end+1]
		}
	}
	first, _, _ := strings.Cut(arg, " ")
	return first
}

func (batC) leaves(data []byte) ([]leaf, error) {
	var out []leaf
	ix := newLineIndex(data)
	for _, l := range scanBat(data) {
		text, line := ix.at(data, l.ls, l.le)
		out = append(out, leaf{ptr: l.ptr, val: l.text, raw: l.text, text: text, line: line})
	}
	return out, nil
}

func (batC) line(data []byte, ptr string) (batLine, error) {
	for _, l := range scanBat(data) {
		if l.ptr == ptr {
			return l, nil
		}
	}
	return batLine{}, errors.New("no such flag: " + ptr)
}

func (b batC) set(data []byte, l leaf) ([]byte, error) {
	old, err := b.line(data, l.ptr)
	return splice(data, old.ls, old.ls+len(bytes.TrimRight(data[old.ls:old.le], "\r\n")), l.raw), err
}

func (b batC) del(data []byte, ptr string) ([]byte, error) {
	old, err := b.line(data, ptr)
	return cut(data, old.ls, old.le), err
}

func (batC) add(data []byte, l leaf) ([]byte, string, error) {
	br := lineBreak(data)
	return splice(data, len(data), len(data), tailText(data, len(data), l.raw+br, br)), "", nil
}

func (batC) prune(data []byte, _ string) ([]byte, error) { return data, nil }

// wholeC treats the file as one value, keyed "": it is replaced only while it
// is what athome last wrote.
type wholeC struct{}

var wholeCodec wholeC

func (wholeC) leaves(data []byte) ([]leaf, error) {
	if len(data) == 0 {
		return nil, nil
	}
	return []leaf{{ptr: "", val: string(data), raw: string(data), text: string(data)}}, nil
}

func (wholeC) set(_ []byte, l leaf) ([]byte, error) { return []byte(l.raw), nil }

func (wholeC) add(_ []byte, l leaf) ([]byte, string, error) { return []byte(l.raw), "", nil }

func (wholeC) del([]byte, string) ([]byte, error) { return nil, nil }

func (wholeC) prune(data []byte, _ string) ([]byte, error) { return data, nil }
