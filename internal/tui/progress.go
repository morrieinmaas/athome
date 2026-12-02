package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/morrieinmaas/athome/internal/steps"
)

type (
	eventMsg steps.Event
	logMsg   struct{}
	doneMsg  struct {
		rep steps.Report
		err error
	}
	// resumedMsg: a suspended step is over and the screen is back.
	resumedMsg struct{}
	// goHomeMsg: a screen asks to show home again.
	goHomeMsg struct{}
)

// ErrBackHome is what RunProgress returns when the user went back to home from
// a run that was started there.
var ErrBackHome = errors.New("back to home")

type fromHomeKey struct{}

// WithFromHome marks a run as started from home, so its progress screen offers
// esc to go back there.
func WithFromHome(ctx context.Context) context.Context {
	return context.WithValue(ctx, fromHomeKey{}, true)
}

type row struct {
	name, state string
	err         error
}

// logBuf collects what env.Log would get; the view reads it while Execute writes.
type logBuf struct {
	mu  sync.Mutex
	buf strings.Builder
	p   *tea.Program
}

func (l *logBuf) Write(b []byte) (int, error) {
	l.mu.Lock()
	l.buf.Write(b)
	l.mu.Unlock()
	if l.p != nil {
		l.p.Send(logMsg{})
	}
	return len(b), nil
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

type progressModel struct {
	rows     []row
	spin     spinner.Model
	log      *logBuf
	showLog  bool
	started  chan struct{}
	finished bool
	canceled bool
	asking   bool // the cancel prompt is up
	fromHome bool
	backHome bool
	resumed  int // suspended steps that are over
	cancel   context.CancelFunc
	runCtx   context.Context
	rep      steps.Report
	err      error
	start    time.Time
	stop     time.Time     // when the run ended
	shown    time.Duration // a fixed elapsed time, for tests
	size
}

func (m *progressModel) Init() tea.Cmd {
	m.start = time.Now()
	return tea.Batch(m.spin.Tick, func() tea.Msg {
		close(m.started)
		return nil
	})
}

func (m *progressModel) setFromHome(v bool)         { m.fromHome = v }
func (m *progressModel) setElapsed(d time.Duration) { m.shown = d }

// exitCode is the exit status the run ended with: 130 cancelled, 1 failed.
func (m *progressModel) exitCode() int {
	switch {
	case m.canceled:
		return exitCancelled
	case m.finished && m.err != nil && !errors.Is(m.err, steps.ErrUpdateCancelled):
		return 1
	}
	return 0
}

const exitCancelled = 130

func (m *progressModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.resized(msg) {
		return m, nil
	}
	switch msg := msg.(type) {
	case eventMsg:
		for i := range m.rows {
			if m.rows[i].name == msg.Name {
				m.rows[i].state, m.rows[i].err = msg.State, msg.Err
			}
		}
	case doneMsg:
		m.finished, m.rep, m.err, m.asking, m.stop = true, msg.rep, msg.err, false, time.Now()
		if msg.err != nil && (errors.Is(msg.err, context.Canceled) || (m.runCtx != nil && m.runCtx.Err() != nil)) {
			m.canceled = true // Ctrl-C while the terminal was released: a cancel, not a failure to acknowledge
		}
		if m.canceled || errors.Is(msg.err, steps.ErrUpdateCancelled) { // nothing to read: a cancelled or declined run leaves at once
			return m, tea.Quit
		}
	case resumedMsg:
		m.resumed++
	case goHomeMsg:
		m.backHome = true
		return m, tea.Quit
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *progressModel) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case m.asking:
		if matches(msg, keyYes) {
			return m.cancelRun()
		}
		m.asking = false
	case isCtrlC(msg) && !m.finished:
		return m.cancelRun()
	case isCtrlC(msg):
		return m, tea.Quit
	case matches(msg, keyLog):
		m.showLog = !m.showLog
	case !m.finished && matches(msg, keyEsc):
		m.asking = true
	case m.finished && matches(msg, keyEsc):
		if msg.Type == tea.KeyEsc && m.fromHome {
			return m, func() tea.Msg { return goHomeMsg{} }
		}
		return m, tea.Quit
	}
	return m, nil
}

func (m *progressModel) cancelRun() (tea.Model, tea.Cmd) {
	m.canceled = true
	m.cancel()
	return m, tea.Quit
}

func (m *progressModel) elapsed() time.Duration {
	if m.shown > 0 {
		return m.shown
	}
	end := m.stop
	if end.IsZero() {
		end = time.Now()
	}
	return end.Sub(m.start)
}

// count is the n of n/N: the steps that are over plus the one running.
func (m *progressModel) count() int {
	n := 0
	for _, r := range m.rows {
		if r.state != "" {
			n++
		}
	}
	return n
}

// stepLines renders one line per step: the glyph, the name and, once it is
// over, the word for how it ended.
func (m *progressModel) stepLines() []string {
	st := newStyles()
	lines := make([]string, 0, len(m.rows))
	for _, r := range m.rows {
		switch r.state {
		case "check", "apply":
			lines = append(lines, fmt.Sprintf("%s %s", m.spin.View(), r.name))
		case "done":
			lines = append(lines, st.ok.Render("✓")+" "+r.name+"  "+st.dim.Render("done"))
		case "skip":
			lines = append(lines, st.dim.Render("-")+" "+r.name+"  "+st.dim.Render("skipped"))
		case "fail":
			lines = append(lines, st.bad.Render("✗")+" "+r.name+"  "+st.bad.Render(fmt.Sprintf("failed: %v", r.err)))
		default:
			lines = append(lines, "  "+r.name)
		}
	}
	return lines
}

// focusRow is the row a window of steps is centred on: the running step, else
// the failed one, else the last step that has finished.
func (m *progressModel) focusRow() int {
	last := 0
	for i, r := range m.rows {
		switch r.state {
		case "check", "apply", "fail":
			return i
		case "done", "skip":
			last = i
		}
	}
	return last
}

// foot lists the keys that work now: the prompt's, a running run's or a finished one's.
func (m *progressModel) foot() []string {
	switch {
	case m.asking:
		return footer(m.w, withHelp(keyYes, "y", "cancel"), withHelp(keyEsc, "n/esc/q", "resume"), keyCtrlC)
	case !m.finished:
		return footer(m.w, keyLog, withHelp(keyEsc, "esc/q", "cancel"), keyCtrlC)
	case m.fromHome:
		return footer(m.w, keyLog, withHelp(keyQOnly, "q", "exit"), withHelp(keyEscOnly, "esc", "home"), keyCtrlC)
	}
	return footer(m.w, keyLog, withHelp(keyEsc, "q/esc", "exit"), keyCtrlC)
}

// View fits the terminal height once it is known: bubbletea drops the top lines
// of a taller view, which would hide the steps. The steps show a window around
// the running one, and the log gets the lines that are left, at least a third of
// the screen when the steps alone would fill it.
func (m *progressModel) View() string {
	st := newStyles()
	header := []string{st.title.Render("athome") + st.dim.Render(fmt.Sprintf("  %d/%d · %s", m.count(), len(m.rows), clock(m.elapsed())))}
	foot := m.foot()
	lines := m.stepLines()
	var log []string
	if m.showLog {
		if text := strings.TrimRight(m.log.String(), "\n"); text != "" {
			log = strings.Split(text, "\n")
		}
	}
	prompt := 0
	if m.asking {
		prompt = 2
	}
	room := m.room(len(header) + len(foot) + prompt)
	if m.showLog {
		content := min(len(log), max(1, room/3-2))
		if free := room - 2 - len(lines); free > content {
			content = min(len(log), free)
		}
		log = log[len(log)-content:]
		lines = window(lines, m.focusRow(), max(1, room-2-content))
		lines = append(append(lines, "", "--- run log ---"), log...)
	} else {
		lines = window(lines, m.focusRow(), room)
	}
	if m.asking {
		lines = append(lines, "", "cancel the run? [y/N]")
	}
	return frame(m.h, header, lines, foot)
}

// clock is mm:ss.
func clock(d time.Duration) string {
	s := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

// progressRun ties a progressModel to steps.Execute: it runs the steps in a
// goroutine, feeds their events to the program and restores env afterwards.
type progressRun struct {
	m        *progressModel
	ctx      context.Context
	cancel   context.CancelFunc
	env      *steps.Env
	list     []steps.Step
	origLog  io.Writer
	origEv   func(steps.Event)
	running  atomic.Bool // the program is alive: only then may the terminal be handed over
	finished chan struct{}
	rep      steps.Report // Execute's own result, set before finished closes
	err      error
}

func newProgressRun(ctx context.Context, env *steps.Env, list []steps.Step) *progressRun {
	ctx, cancel := context.WithCancel(ctx)
	r := &progressRun{
		ctx: ctx, cancel: cancel, env: env, list: list,
		origLog: env.Log, origEv: env.Events,
		finished: make(chan struct{}),
		m: &progressModel{
			spin:    spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(lipgloss.NewStyle())),
			log:     &logBuf{},
			started: make(chan struct{}),
			cancel:  cancel,
			runCtx:  ctx,
		},
	}
	for _, s := range list {
		r.m.rows = append(r.m.rows, row{name: s.Name})
	}
	return r
}

// start hooks env to p and runs the steps once the program has started.
func (r *progressRun) start(p *tea.Program, wire func(around func(func()))) {
	r.m.log.p = p
	r.running.Store(true)
	env := r.env
	env.Log = r.m.log // the real stdout would garble the view; the view shows this log
	env.Events = func(e steps.Event) {
		if r.origEv != nil {
			r.origEv(e)
		}
		p.Send(eventMsg(e))
	}
	if wire != nil {
		wire(func(fn func()) { r.suspend(p, fn) })
	}
	go func() {
		defer close(r.finished)
		select {
		case <-r.m.started:
		case <-r.ctx.Done():
		}
		rep, err := steps.Execute(r.ctx, env, r.list)
		r.rep, r.err = rep, err
		p.Send(doneMsg{rep, err})
	}()
}

// funcExec runs a function as tea's exec command, which hands the terminal over
// for the duration: bubbletea leaves the alt screen first and restores it after.
type funcExec struct{ fn func() }

func (f funcExec) Run() error        { f.fn(); return nil }
func (funcExec) SetStdin(io.Reader)  {}
func (funcExec) SetStdout(io.Writer) {}
func (funcExec) SetStderr(io.Writer) {}

// suspend runs fn with the terminal handed over (sudo, interactive commands,
// prompts), through the program's own exec, and returns when it is done. A
// program that has quit has no screen to hand over: fn just runs.
func (r *progressRun) suspend(p *tea.Program, fn func()) {
	if !r.running.Load() {
		fn()
		return
	}
	done := make(chan struct{})
	p.Send(tea.Exec(funcExec{fn}, func(error) tea.Msg {
		close(done)
		return resumedMsg{}
	})())
	select {
	case <-done:
	case <-r.ctx.Done(): // the run was cancelled or the program quit before it ran fn
	}
}

// result waits for the steps to stop, restores env and maps the end of the
// program to Execute's report and error. A program that quit before the done
// message (SIGTERM becomes a quit message) still returns Execute's own result.
func (r *progressRun) result(runErr error) (steps.Report, error) {
	r.running.Store(false)
	r.cancel()
	<-r.finished
	r.env.Log, r.env.Events = r.origLog, r.origEv
	if r.origLog != nil { // the view is gone and the terminal is back: the run log goes where a plain run prints it
		io.WriteString(r.origLog, r.m.log.String())
	}
	switch {
	case r.m.backHome:
		return r.m.rep, ErrBackHome
	case errors.Is(runErr, tea.ErrInterrupted): // an external SIGINT, like Ctrl-C in the view
		return r.m.rep, fmt.Errorf("run canceled: %w", context.Canceled)
	case runErr != nil:
		return r.m.rep, runErr
	case r.m.canceled:
		return r.m.rep, fmt.Errorf("run canceled: %w", context.Canceled)
	case !r.m.finished:
		return r.rep, r.err
	}
	return r.m.rep, r.m.err
}

// RunProgress runs list through steps.Execute in a goroutine while showing one
// line per step. wire, if set, is called once with an around func that suspends
// the screen for fn (sudo, interactive commands, prompts). The view stays after
// the run until q or esc, then the Execute error is returned (nil after a
// success); esc goes back home when the run was started there (ErrBackHome), and
// Ctrl-C or a confirmed cancel stops the run and returns an error wrapping
// context.Canceled.
func RunProgress(ctx context.Context, in io.Reader, out io.Writer, env *steps.Env, list []steps.Step, wire func(around func(func()))) (steps.Report, error) {
	r := newProgressRun(ctx, env, list)
	defer r.cancel()
	r.m.fromHome = ctx.Value(fromHomeKey{}) != nil
	p := tea.NewProgram(r.m, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen())
	r.start(p, wire)
	_, runErr := p.Run()
	r.running.Store(false)
	rep, err := r.result(runErr) // prints the run log: the screen is already gone
	leaveAltScreen(out)
	return rep, err
}
