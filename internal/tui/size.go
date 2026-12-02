package tui

import (
	"math"

	tea "github.com/charmbracelet/bubbletea"
)

// size is the terminal size a screen last heard of; 0 until the first WindowSizeMsg.
type size struct{ w, h int }

// resized records a WindowSizeMsg and reports whether msg was one.
func (s *size) resized(msg tea.Msg) bool {
	ws, ok := msg.(tea.WindowSizeMsg)
	if ok {
		s.w, s.h = ws.Width, ws.Height
	}
	return ok
}

// room is how many lines are left once used lines are taken, at least 1; with
// no height known there is no limit.
func (s size) room(used int) int {
	if s.h == 0 {
		return math.MaxInt
	}
	return max(1, s.h-used)
}
