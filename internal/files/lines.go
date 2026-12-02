package files

import "strings"

// doc is a file as lines, so edits keep its line endings.
type doc struct {
	lines []string
	eol   string
}

func parse(b []byte) doc {
	s := string(b)
	d := doc{eol: "\n"}
	if strings.Contains(s, "\r\n") {
		d.eol = "\r\n"
	}
	if s == "" {
		return d
	}
	d.lines = strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i, l := range d.lines {
		d.lines[i] = strings.TrimSuffix(l, "\r")
	}
	return d
}

func render(lines []string, eol string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, eol) + eol
}

func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// appendChunk adds lines after a blank separator, except to an empty file.
func appendChunk(lines []string, chunk ...string) []string {
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	return append(lines, chunk...)
}

const marker = "# athome"

func isMarker(l string) bool { return strings.TrimSpace(l) == marker }
