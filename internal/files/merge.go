package files

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// leaf is one value athome can own in a file: a scalar or an array, found by
// its JSON Pointer. raw is the value as written in the source, so a value
// athome adds or updates keeps the fragment's own formatting.
type leaf struct {
	ptr    string
	val    any
	raw    string
	fixed  bool   // read for comparing only: never edited (YAML flow style)
	text   string // the source lines of the entry, as found
	line   int    // the number of the first of them
	shared bool   // the lines also hold a brace of the container the value is in
}

// codec reads and splices one file format. leaves lists the values in document
// order, and every edit returns the file's bytes with only the touched bytes
// changed. add also names the outermost container it had to create ("" when
// none).
type codec interface {
	leaves(data []byte) ([]leaf, error)
	set(data []byte, l leaf) ([]byte, error)
	add(data []byte, l leaf) (out []byte, created string, err error)
	del(data []byte, ptr string) ([]byte, error)
}

// Merge notes, as the reports print them.
const (
	noteKept         = "kept your value: "
	noteRemoved      = "removed by you: "
	reportUnparsable = "could not parse: "
	reportMerge      = "could not merge: "
)

// norm puts a value in the one form values are compared in, so a value read from
// a file, a fragment or the state file compares with DeepEqual: numbers keep
// their digits (json.Number, never a float64 that would round a big integer),
// strings keep their bytes, and collections are []any and map[string]any.
func norm(v any) any {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Invalid:
		return nil
	case reflect.Bool:
		return rv.Bool()
	case reflect.String:
		if n, ok := v.(json.Number); ok {
			return n
		}
		return strings.ReplaceAll(rv.String(), "\r\n", "\n") // a file with CRLF decodes a multi-line string with them
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return json.Number(strconv.FormatInt(rv.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return json.Number(strconv.FormatUint(rv.Uint(), 10))
	case reflect.Float32, reflect.Float64:
		text := strconv.FormatFloat(rv.Float(), 'g', -1, 64)
		if math.IsNaN(rv.Float()) || math.IsInf(rv.Float(), 0) {
			return text // JSON cannot hold it
		}
		return json.Number(text)
	case reflect.Slice, reflect.Array:
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = norm(rv.Index(i).Interface())
		}
		return out
	case reflect.Map:
		out := make(map[string]any, rv.Len())
		for it := rv.MapRange(); it.Next(); {
			out[fmt.Sprint(it.Key().Interface())] = norm(it.Value().Interface())
		}
		return out
	}
	b, err := json.Marshal(v) // a date or time: its text
	if err != nil {
		return fmt.Sprint(v)
	}
	var out any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if dec.Decode(&out) != nil {
		return fmt.Sprint(v)
	}
	return out
}

var (
	escaper   = strings.NewReplacer("~", "~0", "/", "~1")
	unescaper = strings.NewReplacer("~1", "/", "~0", "~")
)

func esc(k string) string { return escaper.Replace(k) }

func unesc(k string) string { return unescaper.Replace(k) }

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

// fragmentLeaves reads what a fragment wants. A TOML fragment may not use arrays
// of tables, which a merge does not carry: it would lose them without a word.
func fragmentLeaves(c codec, data []byte) ([]leaf, error) {
	ls, err := leavesOf(c, data)
	if err != nil {
		return nil, err
	}
	if s, ok := c.(sectioned); ok {
		if d, err := s.scan(data); err == nil && len(d.arrays) > 0 {
			return nil, &parseError{errors.New("a fragment cannot use [[array]] tables")}
		}
	}
	return ls, nil
}

// withBreak gives a multi-line value the file's line ending.
func withBreak(raw, br string) string {
	return strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\n", br)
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

// lineIndex holds the offset where each line of a file starts.
type lineIndex []int

func newLineIndex(data []byte) lineIndex {
	ix := lineIndex{0}
	for i, c := range data {
		if c == '\n' {
			ix = append(ix, i+1)
		}
	}
	return ix
}

// of is the number of the line an offset is on.
func (ix lineIndex) of(off int) int { return sort.SearchInts(ix, off+1) - 1 }

// at is the text of the lines data[from:to] sits on, and the number of the first.
func (ix lineIndex) at(data []byte, from, to int) (string, int) {
	return linesText(data, from, to), ix.of(from)
}

// linesText is the text of the lines that data[from:to] sits on, without the
// line ending at the end.
func linesText(data []byte, from, to int) string {
	return strings.TrimRight(string(data[lineStart(data, from):lineEnd(data, max(to-1, from))]), "\r\n")
}

func lineStart(data []byte, i int) int { return bytes.LastIndexByte(data[:i], '\n') + 1 }

// createdAt is the outermost container add made when it walked depth levels
// down parts, if it had to make any.
func createdAt(parts []string, depth int) string {
	if depth < len(parts)-1 {
		return ptrOf(parts[:depth+1])
	}
	return ""
}
