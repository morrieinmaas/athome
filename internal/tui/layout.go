package tui

import "strings"

// frame lays a screen out: header lines on top, footer lines at the bottom and
// the body between them, cut or padded so the whole is exactly height lines.
// Without a height (no WindowSizeMsg yet) it is just the three parts in a row.
func frame(height int, header, body, foot []string) string {
	if height > 0 {
		room := max(0, height-len(header)-len(foot))
		body = append([]string(nil), body[:min(len(body), room)]...)
		for len(body) < room {
			body = append(body, "")
		}
	}
	all := append(append(append([]string(nil), header...), body...), foot...)
	return strings.Join(all, "\n")
}

// window picks h of the lines around focus.
func window(lines []string, focus, h int) []string {
	if h >= len(lines) {
		return lines
	}
	start := min(max(focus-h/2, 0), len(lines)-h)
	return lines[start : start+h]
}
