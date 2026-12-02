package tui

import (
	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The key contract of the custom screens. Each binding both matches the keys
// and carries the footer text, so a footer lists exactly the keys that work.
var (
	keyUp      = key.NewBinding(key.WithKeys("up", "k"))
	keyDown    = key.NewBinding(key.WithKeys("down", "j"))
	keyMove    = key.NewBinding(key.WithKeys("up", "k", "down", "j"), key.WithHelp("j/k", "move"))
	keyEnter   = key.NewBinding(key.WithKeys("enter"))
	keyEsc     = key.NewBinding(key.WithKeys("esc", "q"))
	keyQOnly   = key.NewBinding(key.WithKeys("q"))
	keyEscOnly = key.NewBinding(key.WithKeys("esc"))
	keySubmit  = key.NewBinding(key.WithKeys("enter", "tab")) // enter or tab: the form moves on
	keyCtrlC   = key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl-c", "quit"))
	keyYes     = key.NewBinding(key.WithKeys("y"))
	keyLog     = key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "log"))
	keyEdit    = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit"))
	keySelect  = withHelp(keyEnter, "enter", "select")
	keyApply   = withHelp(keyEnter, "enter", "apply")
)

// withHelp is b with other footer text.
func withHelp(b key.Binding, k, desc string) key.Binding {
	return key.NewBinding(key.WithKeys(b.Keys()...), key.WithHelp(k, desc))
}

func quitHelp(desc string) key.Binding { return withHelp(keyEsc, "q/esc", desc) }
func isCtrlC(msg tea.Msg) bool         { k, ok := msg.(tea.KeyMsg); return ok && key.Matches(k, keyCtrlC) }

// isKey reports whether msg is any key press.
func isKey(msg tea.Msg) bool { _, ok := msg.(tea.KeyMsg); return ok }

func matches(msg tea.Msg, b key.Binding) bool {
	k, ok := msg.(tea.KeyMsg)
	return ok && key.Matches(k, b)
}

// footerHelp renders bindings the way every screen shows them.
func footerHelp() help.Model {
	s := newStyles()
	h := help.New()
	h.ShortSeparator = " · "
	h.Styles.ShortKey, h.Styles.ShortDesc, h.Styles.ShortSeparator = s.title.Bold(false), s.dim, s.dim
	return h
}

// footer lays the bindings out in as many lines as the width needs, never
// truncating a key. It leaves one column spare: a line that fills the last
// column wraps on some terminals.
func footer(width int, bindings ...key.Binding) []string {
	h := footerHelp()
	fits := func(bs []key.Binding) bool { return width <= 0 || lipgloss.Width(h.ShortHelpView(bs)) < width }
	var lines []string
	for start := 0; start < len(bindings); {
		end := start + 1
		for end < len(bindings) && fits(bindings[start:end+1]) {
			end++
		}
		lines = append(lines, h.ShortHelpView(bindings[start:end]))
		start = end
	}
	return lines
}

// moveCursor applies the up and down keys to a cursor over n lines, wrapping.
func moveCursor(msg tea.Msg, cursor, n int) int {
	switch {
	case n == 0:
	case matches(msg, keyUp):
		return (cursor + n - 1) % n
	case matches(msg, keyDown):
		return (cursor + 1) % n
	}
	return cursor
}
