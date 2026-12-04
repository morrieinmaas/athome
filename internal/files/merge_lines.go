package files

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// The line guard is independent of every codec: it compares the file before and
// after an edit by lines, and an original line that is removed or changed must
// be one athome wrote itself (record.lines). A line the user wrote, or changed
// after athome wrote it, can never be removed or changed by a merge.

// maxEdits bounds the lines an edit may change before the guard gives up; the
// edits of a merge are a few lines each.
const maxEdits = 2000

// splitLines is a file's lines without their endings; a last line ending does
// not make another line.
func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

func blankLine(l string) bool { return strings.TrimSpace(l) == "" }

// commaBeforeComment is the comma between a JSON member and a comment that ends
// its line.
var commaBeforeComment = regexp.MustCompile(`,(\s*(?://.*|/\*.*?\*/))\s*$`)

// jsonLineKey is a JSON line without the comma that follows a member (which an
// add or a delete of the next member moves), before a trailing comment or not.
func jsonLineKey(l string) string {
	return strings.TrimRight(commaBeforeComment.ReplaceAllString(l, "$1"), ", \t")
}

// lineKeyFor is how a codec's lines are compared: JSON lines by jsonLineKey.
func lineKeyFor(c codec) func(string) string {
	if _, ok := c.(jsoncC); ok {
		return jsonLineKey
	}
	return func(l string) string { return l }
}

// owns is true when every line of the text is one athome wrote for ptr.
func (m *merged) owns(ptr, text string) bool {
	for _, l := range splitLines([]byte(text)) {
		if !blankLine(l) && m.indexOf(ptr, l) < 0 {
			return false
		}
	}
	return true
}

// indexOf is where the line is among the lines athome wrote for ptr, or -1.
func (m *merged) indexOf(ptr, line string) int {
	return slices.IndexFunc(m.lines[ptr], func(o string) bool { return m.key(o) == m.key(line) })
}

// ownsNow is owns for the lines the value is on in the file as it is now, which
// earlier edits of the run may have changed.
func (m *merged) ownsNow(c codec, ptr string) bool {
	l, err := m.leafAt(c, ptr)
	return err == nil && m.owns(ptr, l.text)
}

// forget takes back the lines athome wrote for ptr: the key is the user's now.
func (m *merged) forget(ptr string) { delete(m.lines, ptr) }

func (m *merged) wrote(ptr string, lines ...string) {
	if len(lines) > 0 {
		m.lines[ptr] = append(m.lines[ptr], lines...)
	}
}

// guard decides an edit of the file to out, by lines. Each original line the
// edit removes or changes must be blank or one of the lines athome wrote for one
// of the pointers (and, when span is given, lie on the lines [lo, hi) of the
// pointer being edited); it leaves the record. A JSON line that only gained or
// lost a trailing comma is the user's line still. It returns the lines the edit
// adds, which the caller records for their pointers.
func (m *merged) guard(out []byte, pointers []string, span *[2]int) (added []string, err error) {
	a, b := splitLines(m.data), splitLines(out)
	del, ins, ok := diffLines(a, b)
	if !ok {
		return nil, fmt.Errorf("the edit changes more than %d lines", maxEdits)
	}
	commaOnly := map[string]int{} // added lines by their comma-less key
	if m.json {
		for _, i := range ins {
			commaOnly[m.key(b[i])]++
		}
	}
	moved := map[string]int{}
	for _, r := range del {
		line := a[r]
		switch k := m.key(line); {
		case blankLine(line):
		case (span == nil || r >= span[0] && r < span[1]) && m.consume(pointers, line):
		case m.json && commaOnly[k] > 0:
			commaOnly[k]--
			moved[k]++
		default:
			return nil, fmt.Errorf("line %d is not one athome wrote for %s", r+1, strings.Join(pointers, ", "))
		}
	}
	for _, i := range ins {
		if k := m.key(b[i]); blankLine(b[i]) {
		} else if moved[k] > 0 {
			moved[k]--
		} else {
			added = append(added, b[i])
		}
	}
	m.data = out
	return added, nil
}

// consume takes the line out of the lines athome wrote for the first pointer
// that has it.
func (m *merged) consume(pointers []string, line string) bool {
	for _, p := range pointers {
		if i := m.indexOf(p, line); i >= 0 {
			if m.lines[p] = slices.Delete(m.lines[p], i, i+1); len(m.lines[p]) == 0 {
				delete(m.lines, p)
			}
			return true
		}
	}
	return false
}

// writeLeaf makes out the file for an edit of the value at ptr, which stays on
// the lines it was on; the lines added are its own.
func (m *merged) writeLeaf(c codec, out []byte, ptr string) error {
	l, err := m.leafAt(c, ptr)
	if err != nil {
		return err
	}
	added, err := m.guard(out, []string{ptr}, &[2]int{l.line, l.line + len(splitLines([]byte(l.text)))})
	m.wrote(ptr, added...)
	return err
}

// writeInsert makes out the file for a new value at ptr, which removes no line:
// the lines of the value are its own, any other line added (a header or brace of
// a container athome made) belongs to the container named created.
func (m *merged) writeInsert(c codec, out []byte, ptr, created string) error {
	added, err := m.guard(out, []string{ptr}, &[2]int{})
	if err != nil {
		return err
	}
	l, err := leafIn(c, out, ptr)
	if err != nil {
		return err
	}
	own := splitLines([]byte(l.text))
	for _, line := range added {
		if i := slices.Index(own, line); i >= 0 {
			own = slices.Delete(own, i, i+1)
			m.wrote(ptr, line)
		} else {
			m.wrote(cmp.Or(created, ptr), line)
		}
	}
	return nil
}

// onlyAthomes is true when every line left in the file is a blank one or one
// athome wrote (a container it made), so that nothing of the user's is in it.
func (m *merged) onlyAthomes() bool {
	pool := &merged{record: m.record.clone(), key: m.key}
	for _, l := range splitLines(m.data) {
		if !blankLine(l) && !pool.consume(slices.Collect(maps.Keys(pool.lines)), l) {
			return false
		}
	}
	return true
}

// leafAt is the value at ptr in the file as it is now.
func (m *merged) leafAt(c codec, ptr string) (leaf, error) { return leafIn(c, m.data, ptr) }

// readBack names a failure to read athome's own output again: the merge failed,
// not the user's file.
func readBack(err error) error {
	return fmt.Errorf("the edit leaves a file that does not read: %v", err)
}

func leafIn(c codec, data []byte, ptr string) (leaf, error) {
	ls, err := leavesOf(c, data)
	if err != nil {
		return leaf{}, readBack(err)
	}
	if i := slices.IndexFunc(ls, func(l leaf) bool { return l.ptr == ptr }); i >= 0 {
		return ls[i], nil
	}
	return leaf{}, errors.New("no such key: " + ptr)
}

// diffLines is the lines of a that are gone from b and the lines of b that are
// new (by index), by the shortest edit script. ok is false for an edit of more
// than maxEdits lines.
func diffLines(a, b []string) (del, ins []int, ok bool) {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	del, ins, ok = myers(a[pre:len(a)-suf], b[pre:len(b)-suf])
	for i := range del {
		del[i] += pre
	}
	for i := range ins {
		ins[i] += pre
	}
	return del, ins, ok
}

// myers is the shortest edit script (Myers 1986) of a to b.
func myers(a, b []string) (del, ins []int, ok bool) {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil, nil, true
	}
	limit := min(n+m, maxEdits)
	off := limit + 1
	v := make([]int, 2*off+2)
	var trace [][]int
	for d := 0; d <= limit; d++ {
		trace = append(trace, slices.Clone(v))
		for k := -d; k <= d; k += 2 {
			x := v[off+k+1]
			if k != -d && (k == d || v[off+k-1] >= v[off+k+1]) {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x, y = x+1, y+1
			}
			v[off+k] = x
			if x >= n && y >= m {
				del, ins = backtrack(trace, off, d, n, m)
				return del, ins, true
			}
		}
	}
	return nil, nil, false
}

func backtrack(trace [][]int, off, d, x, y int) (del, ins []int) {
	for ; d > 0; d-- {
		v := trace[d]
		k := x - y
		prevK := k - 1
		if k == -d || k != d && v[off+k-1] < v[off+k+1] {
			prevK = k + 1
		}
		prevX := v[off+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x, y = x-1, y-1
		}
		if x == prevX {
			ins = append(ins, prevY)
		} else {
			del = append(del, prevX)
		}
		x, y = prevX, prevY
	}
	return del, ins
}
