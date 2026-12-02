package tui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
)

// appConfig is what the root program hosts: home with machines and its add
// form, or the init form with its review. Start is "home" (the default) or "init".
type appConfig struct {
	Ctx      context.Context
	Start    string
	Home     HomeInfo
	Machines MachinesInfo
	Seed     Seed
}

// appModel is the one root program; screen is the screen sub-model on show. Key
// and navigation handling that every screen shares lives here: ctrl-c quits the
// whole app from anywhere (in the add form it cancels the form), and a screen
// that is done leaves its answer in its own state for the app to move on from.
type appModel struct {
	cfg    appConfig
	state  *formState
	screen tea.Model
	size
	end endState
}

// endState is how the program ended, read by RunHome and RunForm.
type endState struct {
	choice   string // home: init, update, machines or quit; form: apply, discard; "interrupted" for ctrl-c
	machines MachinesResult
	answers  map[string]string // the form's, on "apply"
}

func newApp(cfg appConfig) *appModel {
	if cfg.Ctx == nil {
		cfg.Ctx = context.Background()
	}
	a := &appModel{cfg: cfg, state: newFormState(cfg.Seed)}
	if cfg.Start == "init" {
		a.screen = newInitModel(cfg.Ctx, a.state, 0)
	} else {
		a.screen = newHome(cfg.Home)
	}
	return a
}

func (a *appModel) Init() tea.Cmd { return a.screen.Init() }

// open shows screen, sized to the terminal, and returns its start command.
func (a *appModel) open(screen tea.Model) tea.Cmd {
	a.screen = screen
	if a.w > 0 {
		a.screen.Update(tea.WindowSizeMsg{Width: a.w, Height: a.h})
	}
	return a.screen.Init()
}

func (a *appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	a.resized(msg)
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if isCtrlC(msg) {
			return a.interrupt()
		}
	case editMsg:
		return a, a.open(newInitModel(a.cfg.Ctx, a.state, msg.step))
	case initDoneMsg:
		return a, a.open(newReview(a.state))
	case addDoneMsg:
		a.end = endState{choice: "machines", machines: MachinesResult{Action: "add", Machine: a.screen.(*addModel).vals.machine()}}
		return a, tea.Quit
	}
	var cmd tea.Cmd
	a.screen, cmd = a.screen.Update(msg)
	return a, tea.Batch(cmd, a.advance())
}

func (a *appModel) interrupt() (tea.Model, tea.Cmd) {
	if _, ok := a.screen.(*addModel); ok {
		return a, a.open(newMachines(a.cfg.Machines))
	}
	a.end.choice = "interrupted"
	return a, tea.Quit
}

// advance moves on from a screen that is done: home to machines, machines back
// to home or to its add form, and the end of the program for the rest.
func (a *appModel) advance() tea.Cmd {
	switch s := a.screen.(type) {
	case *homeModel:
		if s.choice == "machines" {
			return a.open(newMachines(a.cfg.Machines))
		}
		a.end.choice = s.choice
	case *machinesModel:
		switch r := s.result; r.Action {
		case "":
		case "back":
			return a.open(newHome(a.cfg.Home))
		case "add":
			return a.open(newAddModel(a.cfg.Machines))
		default:
			a.end = endState{choice: "machines", machines: r}
			return tea.Quit
		}
	case *reviewModel:
		a.end.choice = map[string]string{"apply": "apply", "quit": "discard"}[s.choice]
		if s.choice == "apply" {
			a.end.answers = a.state.answers()
		}
	}
	return nil
}

func (a *appModel) View() string { return a.screen.View() }

// runProgram runs m until it quits; a cancelled ctx quits it too. It never
// uses tea.WithContext or tea.Interrupt: both take bubbletea's kill path, which
// closes the input reader without waiting for the read loop still using it (a
// data race, and the loop may outlive Run and touch the caller's reader). It
// leaves signals to the caller, whose ctx a signal cancels.
var runProgram = func(ctx context.Context, m tea.Model, opts ...tea.ProgramOption) (tea.Model, error) {
	p := tea.NewProgram(m, append(opts, tea.WithoutSignalHandler())...)
	defer context.AfterFunc(ctx, p.Quit)()
	return p.Run()
}

// runApp runs the root program in the alt screen. An interrupted program, by
// ctrl-c or by ctx, ends as "interrupted".
func runApp(ctx context.Context, in io.Reader, out io.Writer, cfg appConfig) (endState, error) {
	cfg.Ctx = ctx
	a := newApp(cfg)
	_, err := runProgram(ctx, a, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen())
	switch {
	case errors.Is(err, tea.ErrInterrupted) || ctx.Err() != nil:
		return endState{choice: "interrupted"}, nil
	case err != nil:
		return endState{}, err
	}
	return a.end, nil
}

// HomeResult is how the home program ended. Choice is "init", "update", "quit"
// or "interrupted" (ctrl-c or a signal), or "machines" with the chosen action in Machines.
type HomeResult struct {
	Choice   string
	Machines MachinesResult
}

// RunHome shows the home screen, and machines with its add form behind it, in
// one program.
func RunHome(ctx context.Context, in io.Reader, out io.Writer, info HomeInfo, machines MachinesInfo) (HomeResult, error) {
	end, err := runApp(ctx, in, out, appConfig{Home: info, Machines: machines})
	if err != nil {
		return HomeResult{}, err
	}
	if end.choice == "" {
		end.choice = "quit"
	}
	return HomeResult{Choice: end.choice, Machines: end.machines}, nil
}

// Accessible reports whether the user asked for line prompts (ATHOME_ACCESSIBLE=1):
// no full-screen view anywhere a run could use one.
func Accessible() bool { return os.Getenv("ATHOME_ACCESSIBLE") == "1" }

// RunForm shows the init form and its review, and returns the answers keyed as
// chezmoi's [data]. Ctrl-c or a signal gives ErrQuit; discarding on review gives
// ErrDiscarded. With ATHOME_ACCESSIBLE=1 it asks line by line instead.
func RunForm(ctx context.Context, in io.Reader, out io.Writer, seed Seed) (map[string]string, error) {
	if Accessible() {
		return runAccessible(ctx, in, out, seed)
	}
	end, err := runApp(ctx, in, out, appConfig{Start: "init", Seed: seed})
	if err != nil {
		return nil, err
	}
	switch end.choice {
	case "apply":
		return end.answers, nil
	case "discard":
		return nil, ErrDiscarded
	}
	return nil, ErrQuit
}

// runAccessible asks every question of the visible groups as a line prompt.
// The groups are asked one by one, each hidden group skipped by its own hide
// func, and the network checks run synchronously in the validators.
func runAccessible(ctx context.Context, in io.Reader, out io.Writer, seed Seed) (map[string]string, error) {
	s := newFormState(seed)
	s.lineChecks = true
	in = &lineReader{r: bufio.NewReader(in)}
	for _, g := range s.plan(ctx) {
		if g.hidden() {
			continue
		}
		f := huh.NewForm(g.huhGroup()).WithAccessible(true).WithInput(in).WithOutput(out).WithTheme(huhTheme())
		switch err := f.RunWithContext(ctx); {
		case errors.Is(err, huh.ErrUserAborted) || ctx.Err() != nil:
			return nil, ErrQuit
		case err != nil:
			return nil, fmt.Errorf("line prompts: %w", err)
		}
	}
	return s.answers(), nil
}

// lineReader hands out one line per Read, as a terminal does. huh's line
// prompts each wrap their reader in a scanner with its own buffer, and from a
// pipe the first scanner would read every later answer away.
type lineReader struct {
	r       *bufio.Reader
	pending []byte
}

func (l *lineReader) Read(p []byte) (int, error) {
	if len(l.pending) == 0 {
		line, err := l.r.ReadBytes('\n')
		if len(line) == 0 {
			return 0, err
		}
		l.pending = line
	}
	n := copy(p, l.pending)
	l.pending = l.pending[n:]
	return n, nil
}
