package tui

import (
	"strings"
	"testing"
)

// leftAltScreen checks that the last alt-screen entry is followed by an exit.
func leftAltScreen(t *testing.T, out string) {
	t.Helper()
	if in, left := strings.LastIndex(out, "\x1b[?1049h"), strings.LastIndex(out, "\x1b[?1049l"); in < 0 || left < in {
		t.Errorf("the alt screen was not left: %q", out)
	}
}
