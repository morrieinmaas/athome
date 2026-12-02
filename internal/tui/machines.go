package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/morrieinmaas/athome/internal/machines"
)

// MachineRow is one line of the inventory.
type MachineRow struct{ Name, Host, State string }

// MachinesInfo is what the machines view shows: the inventory rows and the
// athome tag a new machine gets ("" asks). User is the add form's default user.
type MachinesInfo struct {
	Err  string // the inventory could not be read: shown instead of the rows
	Rows []MachineRow
	Tag  string
	User string
}

func (i MachinesInfo) names() []string {
	names := make([]string, len(i.Rows))
	for n, r := range i.Rows {
		names[n] = r.Name
	}
	return names
}

// MachinesResult is the chosen action. Machine is set for "add"; Name for
// "sync" and "remove". Action is "sync all" for the all-machines pick, and
// "back" when nothing is to run.
type MachinesResult struct {
	Action  string
	Name    string
	Machine machines.Machine
}

const allMachines = "all machines"

type machinesModel struct {
	info    MachinesInfo
	actions []string
	cursor  int
	stage   string // "", "pick" or "confirm"
	picks   []string
	pick    int
	pending string // the action waiting on a machine pick
	result  MachinesResult
	size
}

func newMachines(info MachinesInfo) *machinesModel {
	m := &machinesModel{info: info, actions: []string{"add"}}
	if len(info.Rows) > 0 {
		m.actions = []string{"add", "sync", "remove"}
	}
	return m
}

func (m *machinesModel) Init() tea.Cmd { return nil }

func (m *machinesModel) finish(r MachinesResult) (tea.Model, tea.Cmd) {
	m.result = r
	return m, nil
}

func (m *machinesModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.resized(msg) {
		return m, nil
	}
	switch m.stage {
	case "pick":
		m.updatePick(msg)
	case "confirm":
		switch {
		case matches(msg, keyYes):
			return m.finish(MachinesResult{Action: "remove", Name: m.picks[m.pick]})
		case isKey(msg):
			m.stage = "pick"
		}
	default:
		m.cursor = moveCursor(msg, m.cursor, len(m.actions))
		switch {
		case matches(msg, keyEsc):
			return m.finish(MachinesResult{Action: "back"})
		case matches(msg, keyEnter):
			return m.choose(m.actions[m.cursor])
		}
	}
	return m, nil
}

func (m *machinesModel) choose(a string) (tea.Model, tea.Cmd) {
	if a == "add" {
		return m.finish(MachinesResult{Action: a})
	}
	m.stage, m.pending, m.picks, m.pick = "pick", a, m.info.names(), 0
	if a == "sync" {
		m.picks, m.pick = append([]string{allMachines}, m.picks...), min(1, len(m.picks))
	}
	return m, nil
}

func (m *machinesModel) updatePick(msg tea.Msg) {
	m.pick = moveCursor(msg, m.pick, len(m.picks))
	switch {
	case matches(msg, keyEsc):
		m.stage = ""
	case matches(msg, keyEnter):
		switch name := m.picks[m.pick]; {
		case m.pending == "remove":
			m.stage = "confirm"
		case name == allMachines:
			m.result = MachinesResult{Action: "sync all"}
		default:
			m.result = MachinesResult{Action: m.pending, Name: name}
		}
	}
}

func (m *machinesModel) View() string {
	st := newStyles()
	header := []string{st.title.Render("machines")}
	foot := footer(m.w, keyMove, keySelect, quitHelp("back"), keyCtrlC)
	switch m.stage {
	case "pick":
		body := append([]string{m.pending + " which machine?"}, window(cursorLines(m.picks, m.pick), m.pick, m.room(len(header)+len(foot)+1))...)
		return frame(m.h, header, body, foot)
	case "confirm":
		body := []string{fmt.Sprintf("remove %s? This revokes its GitHub keys [y/N]", m.picks[m.pick])}
		return frame(m.h, header, body, footer(m.w, withHelp(keyYes, "y", "confirm"), withHelp(keyEsc, "n/esc/q", "back"), keyCtrlC))
	}
	menu := cursorLines(m.actions, m.cursor)
	var body []string
	switch {
	case m.info.Err != "":
		body = append([]string{st.bad.Render(m.info.Err), ""}, menu...)
	case len(m.info.Rows) == 0:
		body = append([]string{st.dim.Render("no machines yet"), ""}, menu...)
	default:
		room := m.room(len(header) + len(foot) + len(menu) + 1) // and the separator
		body = append(append(m.listing(room), ""), menu...)
	}
	return frame(m.h, header, body, foot)
}

// listing renders the rows as aligned columns, cut to room lines with a note
// for the rows left out and to the terminal width.
func (m *machinesModel) listing(room int) []string {
	var nameW, hostW int
	for _, r := range m.info.Rows {
		nameW, hostW = max(nameW, lipgloss.Width(r.Name)), max(hostW, lipgloss.Width(r.Host))
	}
	name, host := lipgloss.NewStyle().Width(nameW), lipgloss.NewStyle().Width(hostW)
	cut := lipgloss.NewStyle().MaxWidth(m.w)
	if m.w == 0 {
		cut = lipgloss.NewStyle()
	}
	var out []string
	for _, r := range m.info.Rows {
		out = append(out, cut.Render(strings.TrimRight(name.Render(r.Name)+"  "+host.Render(r.Host)+"  "+r.State, " ")))
	}
	if room > 0 && len(out) > room {
		out = append(out[:room-1], newStyles().dim.Render(fmt.Sprintf("… %d more", len(out)-room+1)))
	}
	return out
}
