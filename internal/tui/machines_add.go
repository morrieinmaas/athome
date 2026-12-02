package tui

import (
	"errors"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"

	"github.com/morrieinmaas/athome/internal/machines"
)

// machineField builds a Machine around one field so the inventory's own
// validation judges it, and returns its message.
func machineField(set func(*machines.Machine)) error {
	m := machines.Machine{Name: "m", Scope: "work/x", Target: "h", User: "u", Port: 22, Athome: "v0.0.0"}
	set(&m)
	err := m.Validate()
	if err == nil {
		return nil
	}
	// "machine m: field: why" -> "field: why"
	msg := err.Error()
	if i := strings.Index(msg, ": "); i >= 0 && strings.HasPrefix(msg, "machine ") {
		msg = msg[i+2:]
	}
	return errors.New(msg)
}

func fieldValidator(set func(*machines.Machine, string)) func(string) error {
	return func(v string) error { return machineField(func(m *machines.Machine) { set(m, v) }) }
}

func validPort(v string) error {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return errors.New("port: must be a number")
	}
	return machineField(func(m *machines.Machine) { m.Port = n })
}

type addValues struct {
	name, scope, target, user, port, jump, account, tag string
	forward                                             string // "true" or "false"
}

// newAddValues is what the add form starts from.
func newAddValues(info MachinesInfo) *addValues {
	return &addValues{user: info.User, port: "22", forward: "false", tag: info.Tag}
}

func (a *addValues) machine() machines.Machine {
	port, _ := strconv.Atoi(strings.TrimSpace(a.port))
	return machines.Machine{
		Name: strings.TrimSpace(a.name), Scope: strings.TrimSpace(a.scope), Target: strings.TrimSpace(a.target),
		User: strings.TrimSpace(a.user), Port: port, Jump: strings.TrimSpace(a.jump),
		GitHubAccount: strings.TrimSpace(a.account), Athome: strings.TrimSpace(a.tag), ForwardAgent: a.forward == "true",
	}
}

func addForm(a *addValues, askTag bool) *huh.Form {
	trim := func(f func(*machines.Machine, string)) func(string) error {
		return fieldValidator(func(m *machines.Machine, v string) { f(m, strings.TrimSpace(v)) })
	}
	fields := []huh.Field{
		huh.NewInput().Title("Name").Description("lowercase, e.g. box1").Value(&a.name).
			Validate(trim(func(m *machines.Machine, v string) { m.Name = v })),
		huh.NewInput().Title("Scope").Description("work/<path>, personal/<path> or sidebiz/<path>").Value(&a.scope).
			Validate(trim(func(m *machines.Machine, v string) { m.Scope = v })),
		huh.NewInput().Title("Target").Description("host, mesh name or IPv4 address").Value(&a.target).
			Validate(trim(func(m *machines.Machine, v string) { m.Target = v })),
		huh.NewInput().Title("User").Value(&a.user).
			Validate(trim(func(m *machines.Machine, v string) { m.User = v })),
		huh.NewInput().Title("Port").Value(&a.port).Validate(validPort),
		huh.NewInput().Title("Jump host").Description("empty = none").Value(&a.jump).
			Validate(trim(func(m *machines.Machine, v string) { m.Jump = v })),
		huh.NewInput().Title("GitHub account").Description("empty = the box's default").Value(&a.account).
			Validate(trim(func(m *machines.Machine, v string) { m.GitHubAccount = v })),
		huh.NewSelect[string]().Title("Forward the ssh agent").Options(
			huh.NewOption("no", "false"), huh.NewOption("yes", "true")).Value(&a.forward),
	}
	if askTag {
		fields = append(fields, huh.NewInput().Title("athome tag").Description("this build has no release tag, e.g. v0.4.0").Value(&a.tag).
			Validate(trim(func(m *machines.Machine, v string) { m.Athome = v })))
	}
	return huh.NewForm(huh.NewGroup(fields...).Title("Add a machine"))
}

// addDoneMsg: the add form was submitted.
type addDoneMsg struct{}

// addModel hosts the add-machine form. ctrl-c cancels it (the app returns to
// machines), so its help says so.
type addModel struct {
	vals *addValues
	host formHost
}

func newAddModel(info MachinesInfo) *addModel {
	a := newAddValues(info)
	f := addForm(a, info.Tag == "")
	f.SubmitCmd = func() tea.Msg { return addDoneMsg{} }
	return &addModel{vals: a, host: newFormHost(f, withHelp(keyCtrlC, "ctrl-c", "cancel"))}
}

func (m *addModel) Init() tea.Cmd                           { return m.host.form.Init() }
func (m *addModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) { return m, m.host.update(msg) }
func (m *addModel) View() string                            { return m.host.view("") }
