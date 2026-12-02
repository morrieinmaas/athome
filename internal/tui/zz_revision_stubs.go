package tui

// Interface stubs for the TUI revision (build B), so the failing tests compile.
// They return zero values on purpose. The implementation replaces every item in
// this file and then deletes the file.

import (
	"context"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
)

// goHomeMsg: a screen asks the root to show home again.
type goHomeMsg struct{}

// editMsg: review asks the root to open the init form at step (0 based, 0 = Machine).
type editMsg struct{ step int }

// appConfig is what the root program hosts.
type appConfig struct {
	Home     HomeInfo
	Machines MachinesInfo
	Seed     Seed
}

// appModel is the one root program; screen is the screen sub-model on show.
type appModel struct{ screen tea.Model }

func newApp(cfg appConfig) *appModel                    { return &appModel{} }
func (a *appModel) Init() tea.Cmd                       { return nil }
func (a *appModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return a, nil }
func (a *appModel) View() string                        { return "" }

func newHome(info HomeInfo) *homeModel             { return &homeModel{info: info} }
func newMachines(info MachinesInfo) *machinesModel { return &machinesModel{info: info} }
func newReview(s *formState) *reviewModel          { return &reviewModel{text: s.reviewText()} }

func (m *reviewModel) exitCode() int   { return 0 }
func (m *progressModel) exitCode() int { return 0 }

// setFromHome marks a run started from home; setElapsed fixes the shown time.
func (m *progressModel) setFromHome(bool)         {}
func (m *progressModel) setElapsed(time.Duration) {}

// initModel hosts the init form as a sub-model; step opens it at that step.
type initModel struct{ form *huh.Form }

func newInitModel(ctx context.Context, s *formState, step int) *initModel {
	return &initModel{form: s.machinePage()}
}
func (m *initModel) Init() tea.Cmd { return m.form.Init() }
func (m *initModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.form.Update(msg)
	return m, cmd
}
func (m *initModel) View() string { return m.form.View() }

// buildForm is the whole init form: every group of the five steps.
func (s *formState) buildForm(ctx context.Context) *huh.Form { return s.machinePage() }

// newAddValues is what the add form starts from.
func newAddValues(info MachinesInfo) *addValues {
	user := info.User
	if user == "" {
		user = os.Getenv("USER")
	}
	return &addValues{user: user, port: "22", forward: "false", tag: info.Tag}
}
