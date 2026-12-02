package tui

import (
	"os"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
)

// palette is the one set of colours every screen and the huh theme draw from.
// It uses the terminal's own 16 colours, so no terminal query is ever sent
// (a query would swallow the first key typed), and with NO_COLOR set it has
// none at all.
type palette struct {
	accent, ok, bad, warn, dim lipgloss.TerminalColor
}

// noColor reports NO_COLOR as the convention has it: set and not empty.
func noColor() bool { return os.Getenv("NO_COLOR") != "" }

func colors() palette {
	if noColor() {
		n := lipgloss.NoColor{}
		return palette{n, n, n, n, n}
	}
	return palette{accent: lipgloss.Color("5"), ok: lipgloss.Color("2"), bad: lipgloss.Color("1"), warn: lipgloss.Color("3"), dim: lipgloss.Color("8")}
}

// styles are the lipgloss styles the custom screens use.
type styles struct {
	title, cursor, ok, bad, warn, dim lipgloss.Style
}

func newStyles() styles {
	p := colors()
	fg := func(c lipgloss.TerminalColor) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	return styles{
		title:  fg(p.accent).Bold(true),
		cursor: fg(p.accent),
		ok:     fg(p.ok),
		bad:    fg(p.bad),
		warn:   fg(p.warn),
		dim:    fg(p.dim),
	}
}

// huhTheme is the huh form theme drawn from the same palette.
func huhTheme() *huh.Theme {
	p := colors()
	t := huh.ThemeBase()
	fg := func(c lipgloss.TerminalColor) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	for _, f := range []*huh.FieldStyles{&t.Focused, &t.Blurred} {
		f.Title = fg(p.accent).Bold(true)
		f.NoteTitle = f.Title.MarginBottom(1)
		f.Description = fg(p.dim)
		f.ErrorIndicator = fg(p.bad).SetString(" *")
		f.ErrorMessage = fg(p.bad).SetString(" *")
		f.SelectSelector = fg(p.accent).SetString("> ")
		f.SelectedOption = fg(p.ok)
		f.FocusedButton = lipgloss.NewStyle().Padding(0, 2).MarginRight(1).Reverse(true)
		f.BlurredButton = lipgloss.NewStyle().Padding(0, 2).MarginRight(1)
		f.TextInput.Cursor = fg(p.accent)
		f.TextInput.Placeholder = fg(p.dim)
		f.TextInput.Prompt = fg(p.accent)
	}
	t.Focused.Base = t.Focused.Base.BorderForeground(p.dim)
	t.Group.Title = t.Focused.Title
	t.Group.Description = t.Focused.Description
	return t
}
