package files

import (
	"bytes"
	"strings"
)

// doc is a file as lines. Each line keeps its own line ending (a trailing "\r"
// on a CRLF line); cr is the first line's, which inserted lines use.
type doc struct {
	lines []string
	cr    string
}

func parse(b []byte) doc {
	s := string(b)
	var d doc
	if s == "" {
		return d
	}
	d.lines = strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if lineBreak(b) == "\r\n" {
		d.cr = "\r"
	}
	return d
}

// lineBreak is the file's line ending: "\r\n" when its first line has one.
func lineBreak(data []byte) string {
	if i := bytes.IndexByte(data, '\n'); i > 0 && data[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

func render(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// bare is a line without its line ending.
func bare(l string) string { return strings.TrimSuffix(l, "\r") }

func blank(l string) bool { return strings.TrimSpace(l) == "" }

// withCR gives each new line the file's line ending.
func withCR(cr string, lines ...string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l + cr
	}
	return out
}

// appendChunk adds lines after a blank separator, except to an empty file.
func appendChunk(lines []string, cr string, chunk ...string) []string {
	if len(lines) > 0 {
		lines = append(lines, cr)
	}
	return append(lines, withCR(cr, chunk...)...)
}

const marker = "# athome"

func isMarker(l string) bool { return strings.TrimSpace(l) == marker }
