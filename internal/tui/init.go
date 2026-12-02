package tui

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
)

// initDoneMsg: the init form was submitted.
type initDoneMsg struct{}

// checkDoneMsg is the result of one network check; id tells a cancelled one apart.
type checkDoneMsg struct {
	id         int
	key, value string
	err        error
}

// runningCheck is the one check in flight; it freezes the form until it ends.
type runningCheck struct {
	id     int
	cancel context.CancelFunc
	host   string
}

// initModel hosts the init form as a sub-model. It intercepts the submit of a
// checked field (GitHub handle, Bitwarden vault URL) and runs the check as a
// command behind a spinner; the form only gets the key once the check allows it.
type initModel struct {
	ctx    context.Context
	s      *formState
	plan   []group
	step   int
	host   formHost
	spin   spinner.Model
	check  *runningCheck
	nextID int
	notice string            // the last check's message, under the form
	bad    bool              // the notice is an error that cannot be overridden
	accept [2]string         // key and value of an unavailable check that a second enter accepts
	passed map[string]string // key to the value that passed its check
}

// newInitModel opens the form at step (0 based, 0 = Machine) with every answer in s kept.
func newInitModel(ctx context.Context, s *formState, step int) *initModel {
	plan := s.plan(ctx)
	form := formOf(plan)
	form.SubmitCmd = func() tea.Msg { return initDoneMsg{} }
	m := &initModel{
		ctx: ctx, s: s, plan: plan, step: step, host: newFormHost(form, keyCtrlC),
		spin:   spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(newStyles().cursor)),
		passed: map[string]string{},
	}
	m.host.reserve = 3
	return m
}

func (m *initModel) Init() tea.Cmd {
	cmds := []tea.Cmd{m.host.form.Init()}
	m.s.back = true // walking past groups is not answering them
	cmds = append(cmds, openAt(m.host.form, m.plan, m.step)...)
	m.s.back = false
	return tea.Batch(cmds...)
}

// openAt moves the form to the first visible group of step. It walks each group
// before it to its last field first, so shift+tab from the next group lands there.
func openAt(f *huh.Form, plan []group, step int) []tea.Cmd {
	var cmds []tea.Cmd
	for _, g := range plan {
		if g.step >= step {
			break
		}
		if g.hidden() {
			continue
		}
		for range g.fields {
			f.NextField() // its own commands would move on to the next group by themselves
		}
		cmds = append(cmds, f.NextGroup())
	}
	return cmds
}

func (m *initModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case checkDoneMsg:
		return m, m.checked(msg)
	case spinner.TickMsg:
		if m.check == nil {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, m.host.update(msg)
}

func (m *initModel) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.s.back = msg.Type == tea.KeyShiftTab
	switch {
	case m.check != nil: // frozen: only esc, which cancels the check
		if matches(msg, keyEscOnly) {
			m.check.cancel()
			m.check = nil
		}
		return m, nil
	case matches(msg, keySubmit):
		if cmd := m.submit(msg); cmd != nil {
			return m, cmd
		}
	default:
		m.notice = ""
	}
	return m, m.host.update(msg)
}

// checkFor is the network check of a field and its validator, nil for the others.
func (m *initModel) checkFor(k string) (check func(context.Context, string) error, format func(string) error) {
	switch k {
	case "githubHandle":
		return m.s.seed.CheckHandle, validHandle
	case "bitwardenUrl":
		return m.s.seed.CheckURL, validBitwardenURL
	}
	return nil, nil
}

// submit starts the check of the focused field when it has one that has not
// passed for this value. A nil command means the key goes on to the form.
func (m *initModel) submit(msg tea.KeyMsg) tea.Cmd {
	f := m.host.form.GetFocusedField()
	k, v := f.GetKey(), fmt.Sprint(f.GetValue())
	check, format := m.checkFor(k)
	if check == nil || v == "" || format(v) != nil || m.passed[k] == v || m.accept == [2]string{k, v} {
		m.notice = ""
		return nil
	}
	m.notice, m.nextID = "", m.nextID+1
	ctx, cancel := context.WithCancel(m.ctx)
	id := m.nextID
	m.check = &runningCheck{id: id, cancel: cancel, host: checkHost(k, v)}
	return tea.Batch(m.spin.Tick, func() tea.Msg { return checkDoneMsg{id, k, v, check(ctx, v)} })
}

// checkHost is the host a check talks to, for the message.
func checkHost(k, v string) string {
	if k == "githubHandle" {
		return "github.com"
	}
	if u, err := url.Parse(v); err == nil && u.Host != "" {
		return u.Host
	}
	return v
}

// checked takes a check's result; one that was cancelled meanwhile is ignored.
func (m *initModel) checked(r checkDoneMsg) tea.Cmd {
	if m.check == nil || m.check.id != r.id {
		return nil
	}
	host := m.check.host
	m.check.cancel()
	m.check = nil
	switch {
	case r.err == nil:
		m.passed[r.key] = r.value
		return m.host.update(tea.KeyMsg{Type: tea.KeyEnter})
	case errors.Is(r.err, ErrCheckUnavailable):
		m.accept, m.bad = [2]string{r.key, r.value}, false
		m.notice = fmt.Sprintf("could not reach %s: enter uses it anyway, esc edits", host)
	default:
		m.notice, m.bad = r.err.Error(), true
	}
	return nil
}

func (m *initModel) View() string {
	st := newStyles()
	status := m.notice
	switch {
	case m.check != nil:
		status = m.spin.View() + " checking " + m.check.host + "…"
	case m.bad:
		status = st.bad.Render(m.notice)
	case m.notice != "":
		status = st.warn.Render(m.notice)
	}
	return m.host.view(status)
}
