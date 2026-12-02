package tui

import (
	"fmt"
	"slices"

	tea "github.com/charmbracelet/bubbletea"
)

type HomeInfo struct {
	Version, MachineType, Hostname, Handle string
	SetUp                                  bool
	KeysReminder                           string // shown when set: rotation is due
}

// homeModel is the first screen. A machine that is not set up offers init, one
// that is offers update (the default) and init; both offer machines.
type homeModel struct {
	info   HomeInfo
	items  []string
	cursor int
	choice string // "init", "update", "machines" or "quit", once picked
	size
}

func newHome(info HomeInfo) *homeModel {
	m := &homeModel{info: info, items: []string{"init", "machines"}}
	if info.SetUp {
		m.items = []string{"init", "update", "machines"}
		m.cursor = slices.Index(m.items, "update")
	}
	return m
}

func (m *homeModel) Init() tea.Cmd { return nil }

func (m *homeModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.resized(msg) {
		return m, nil
	}
	m.cursor = moveCursor(msg, m.cursor, len(m.items))
	switch {
	case matches(msg, keyEnter):
		m.choice = m.items[m.cursor]
		if m.choice == "machines" {
			return m, nil // the app opens it
		}
		return m, tea.Quit
	case matches(msg, keyEsc):
		m.choice = "quit"
		return m, tea.Quit
	}
	return m, nil
}

func (m *homeModel) header() []string {
	st, i := newStyles(), m.info
	title := fmt.Sprintf("athome %s · not set up", i.Version)
	if i.SetUp {
		title = fmt.Sprintf("athome %s · %s · %s · @%s", i.Version, i.MachineType, i.Hostname, i.Handle)
	}
	head := []string{st.title.Render(title)}
	if i.KeysReminder != "" {
		head = append(head, st.warn.Render(i.KeysReminder))
	}
	return head
}

func (m *homeModel) View() string {
	body := cursorLines(m.items, m.cursor)
	return frame(m.h, m.header(), body, footer(m.w, keyMove, keySelect, quitHelp("quit"), keyCtrlC))
}

// cursorLines marks the cursor item with "> ".
func cursorLines(items []string, cursor int) []string {
	st := newStyles()
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = "  " + it
		if i == cursor {
			out[i] = st.cursor.Render("> ") + it
		}
	}
	return out
}
