package files

import (
	"fmt"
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

// lineKey is a line as the guard compares it: JSON lines without the comma that
// follows a member, which an add or a delete of the next member moves.
func (m *merged) lineKey(l string) string {
	if m.json {
		return strings.TrimRight(strings.TrimSpace(l), ",")
	}
	return l
}

// owns is true when every line of the text is one athome wrote.
func (m *merged) owns(text string) bool {
	for _, l := range splitLines([]byte(text)) {
		if !blankLine(l) && !slices.ContainsFunc(m.lines, func(o string) bool { return m.lineKey(o) == m.lineKey(l) }) {
			return false
		}
	}
	return true
}

// write makes out the file, if the guard allows it: each original line the edit
// removes or changes is a blank line or one of athome's (which then leaves the
// record), and each line it adds is athome's from now on. A JSON line that only
// gained or lost a trailing comma is the user's line still.
func (m *merged) write(out []byte) error {
	a, b := splitLines(m.data), splitLines(out)
	del, ins, ok := diffLines(a, b)
	if !ok {
		return fmt.Errorf("the edit changes more than %d lines", maxEdits)
	}
	commaOnly := map[string]int{} // added lines by their comma-less key, for a changed comma
	if m.json {
		for _, i := range ins {
			commaOnly[m.lineKey(b[i])]++
		}
	}
	userAdded := map[string]int{}
	for _, r := range del {
		line := a[r]
		if blankLine(line) {
			continue
		}
		if i := slices.IndexFunc(m.lines, func(o string) bool { return o == line }); i >= 0 {
			m.lines = slices.Delete(m.lines, i, i+1)
			continue
		}
		if k := m.lineKey(line); m.json && commaOnly[k] > 0 {
			commaOnly[k]--
			userAdded[k]++
			continue
		}
		return fmt.Errorf("line %d is not one athome wrote", r+1)
	}
	for _, i := range ins {
		if k := m.lineKey(b[i]); !blankLine(b[i]) {
			if userAdded[k] > 0 {
				userAdded[k]--
				continue
			}
			m.lines = append(m.lines, b[i])
		}
	}
	m.data = out
	return nil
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
