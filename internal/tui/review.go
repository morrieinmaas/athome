package tui

import (
	"github.com/charmbracelet/lipgloss"

	tea "github.com/charmbracelet/bubbletea"
)

// editMsg: review asks the app to open the init form at step (0 based).
type editMsg struct{ step int }

type reviewEntry struct {
	step         int
	label, value string
}

// reviewLines are the answers review shows, in order: the human label and the
// step of the question. An answer the form's own flow hides is left out.
var reviewLines = []struct {
	key, label string
	step       int
}{
	{"machineType", "Machine type", 0}, {"hostname", "Hostname", 0},
	{"githubHandle", "GitHub username", 1}, {"personalName", "Personal git name", 1},
	{"workEmail", "Work git email", 1}, {"workName", "Work git name", 1},
	{"sidebizEmail", "Side-business git email", 1}, {"sidebizName", "Side-business git name", 1},
	{"useBitwarden", "Use Bitwarden", 2}, {"sshKey", "ssh key", 2}, {"uploadSshKeys", "Upload keys to GitHub", 2},
	{"bitwardenUrl", "Bitwarden server URL", 2}, {"restoreSecrets", "Restore secrets from Bitwarden", 2},
	{"bwBackupSshKey", "Store the ssh key in Bitwarden", 2},
	{"meshProvider", "Mesh VPN", 3}, {"nordvpnCountry", "NordVPN country", 3}, {"netbirdManagementUrl", "NetBird management URL", 3},
	{"includeAgents", "Agent skills", 4}, {"agentsRepo", "Agents repo", 4}, {"extraPackages", "Extra packages", 4},
	{"slackDefaultWorkspace", "Slack workspace", 4}, {"slackTeamId", "Slack team id", 4},
	{"matterhornHost", "Matterhorn host", 4}, {"matterhornUser", "Matterhorn login", 4},
}

func (s *formState) reviewEntries() []reviewEntry {
	a := s.answers()
	a["sshKey"] = s.ssh
	hidden := map[string]bool{
		"restoreSecrets":       a["useBitwarden"] == "false",
		"nordvpnCountry":       a["meshProvider"] != "meshnet",
		"netbirdManagementUrl": a["meshProvider"] != "netbird",
	}
	var out []reviewEntry
	for _, l := range reviewLines {
		if v, ok := a[l.key]; ok && !hidden[l.key] {
			out = append(out, reviewEntry{l.step, l.label, v})
		}
	}
	return out
}

// reviewModel lists every answer grouped by step: enter applies, e edits the
// cursor line's step, q or esc asks before discarding.
type reviewModel struct {
	entries []reviewEntry
	cursor  int
	asking  bool
	choice  string // "apply" or "quit", once decided
	size
}

func newReview(s *formState) *reviewModel { return &reviewModel{entries: s.reviewEntries()} }

// exitCode: discarding the answers is a normal quit.
func (m *reviewModel) exitCode() int { return 0 }

func (m *reviewModel) Init() tea.Cmd { return nil }

func (m *reviewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.resized(msg) {
		return m, nil
	}
	if m.asking {
		switch {
		case matches(msg, keyYes):
			m.choice = "quit"
			return m, tea.Quit
		case isKey(msg):
			m.asking = false
		}
		return m, nil
	}
	m.cursor = moveCursor(msg, m.cursor, len(m.entries))
	switch {
	case matches(msg, keyEnter):
		m.choice = "apply"
		return m, tea.Quit
	case matches(msg, keyEdit):
		step := m.entries[m.cursor].step
		return m, func() tea.Msg { return editMsg{step} }
	case matches(msg, keyEsc):
		m.asking = true
	}
	return m, nil
}

func (m *reviewModel) View() string {
	st := newStyles()
	var labelW int
	for _, e := range m.entries {
		labelW = max(labelW, lipgloss.Width(e.label))
	}
	label := lipgloss.NewStyle().Width(labelW)
	var body []string
	cursorAt, step := 0, -1
	for i, e := range m.entries {
		if e.step != step {
			step = e.step
			body = append(body, st.title.Render(stepNames[step]))
		}
		prefix, value := "  ", e.value
		if i == m.cursor {
			prefix, cursorAt = st.cursor.Render("> "), len(body)
		}
		if value == "" {
			value = st.dim.Render("(empty)")
		}
		body = append(body, prefix+label.Render(e.label)+"  "+value)
	}
	foot := footer(m.w, keyMove, keyEdit, keyApply, quitHelp("quit"), keyCtrlC)
	if m.asking {
		foot = footer(m.w, withHelp(keyYes, "y", "discard"), withHelp(keyEsc, "n/esc/q", "keep"), keyCtrlC)
	}
	header := []string{st.title.Render("Review")}
	room := m.room(len(header) + len(foot) + 2)
	body = window(body, cursorAt, room)
	if m.asking {
		body = append(body, "", "discard answers? [y/N]")
	}
	return frame(m.h, header, body, foot)
}
