package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
)

// formHost shows a huh form under the shared theme, with the same footer as the
// custom screens: the focused field's keys, then extra.
type formHost struct {
	form    *huh.Form
	extra   []key.Binding
	reserve int // lines the view adds under the form: its error line and any status
	size
}

func newFormHost(f *huh.Form, extra ...key.Binding) formHost {
	return formHost{form: f.WithTheme(huhTheme()).WithShowHelp(false), extra: extra, reserve: 2}
}

func (h *formHost) bindings() []key.Binding { return append(h.form.KeyBinds(), h.extra...) }

// update forwards msg to the form; a resize first fits the form to the screen.
func (h *formHost) update(msg tea.Msg) tea.Cmd {
	if h.resized(msg) {
		foot := len(footer(h.w, h.bindings()...))
		h.form.WithWidth(h.w).WithHeight(h.h - foot - h.reserve)
	}
	_, cmd := h.form.Update(msg)
	return cmd
}

// view is the form with status under it and the footer at the bottom.
func (h *formHost) view(status string) string {
	body := strings.Split(h.form.View(), "\n")
	if status != "" {
		body = append(body, status)
	}
	return frame(h.h, nil, body, footer(h.w, h.bindings()...))
}
