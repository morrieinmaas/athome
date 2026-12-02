package tui

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/morrieinmaas/athome/internal/steps"
)

// AC14: n/N, elapsed mm:ss and the words beside the glyphs.
func TestProgressGolden(t *testing.T) {
	states := []string{"done", "skip", "fail"}
	for len(states) < 12 {
		states = append(states, "")
	}
	m := progressWith(t, states...)
	m.start, m.stop = time.Now(), time.Now().Add(7*time.Second)
	v := plain(resize(m, 80, 24).View())
	for _, want := range []string{"3/12", "00:07", "done", "failed", "skipped"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
	for i, word := range map[int]string{0: "done", 1: "skipped", 2: "failed"} {
		var line string
		name := regexp.MustCompile(`\bstep` + string(rune('1'+i)) + `\b`)
		for _, l := range strings.Split(v, "\n") {
			if name.MatchString(l) {
				line = l
			}
		}
		if !strings.Contains(line, word) {
			t.Errorf("step%d line %q lacks %q", i+1, line, word)
		}
	}
}

// AC16: while running, esc and q ask; only y cancels, with exit 130.
func TestProgressCancelPrompt(t *testing.T) {
	r := newProgressRun(context.Background(), &steps.Env{}, []steps.Step{{Name: "a"}, {Name: "b"}})
	defer r.cancel()
	m := resize(r.m, 80, 24)
	m, cmd := pressOne(m, "q")
	if quits(cmd) || !strings.Contains(plain(m.View()), "cancel the run? [y/N]") {
		t.Fatalf("q must ask first:\n%s", plain(m.View()))
	}
	m, cmd = pressOne(m, "n")
	if quits(cmd) || strings.Contains(plain(m.View()), "cancel the run?") || r.ctx.Err() != nil {
		t.Errorf("n must resume the run:\n%s", plain(m.View()))
	}
	m, _ = pressOne(m, "esc")
	if !strings.Contains(plain(m.View()), "cancel the run? [y/N]") {
		t.Fatalf("esc must ask first:\n%s", plain(m.View()))
	}
	m, cmd = pressOne(m, "y")
	if r.ctx.Err() == nil || !quits(cmd) || !m.(*progressModel).canceled {
		t.Errorf("y must cancel the run (cancelled=%v quit=%v)", r.ctx.Err() != nil, quits(cmd))
	}
}

// ctrl-c always cancels, at the prompt and after a finished run too.
func TestProgressCtrlCCancelsEverywhere(t *testing.T) {
	for name, setup := range map[string]func(m *progressModel) tea.Model{
		"at the prompt": func(m *progressModel) tea.Model { return press(m, "q") },
		"after a run":   func(m *progressModel) tea.Model { m.Update(doneMsg{}); return m },
	} {
		r := newProgressRun(context.Background(), &steps.Env{}, []steps.Step{{Name: "a"}})
		m := resize(setup(resize(r.m, 80, 24).(*progressModel)), 80, 24)
		_, cmd := pressOne(m, "ctrl+c")
		if !quits(cmd) || r.ctx.Err() == nil {
			t.Errorf("%s: ctrl-c must cancel and quit (quit=%v cancelled=%v)", name, quits(cmd), r.ctx.Err() != nil)
		}
		if !m.(*progressModel).canceled {
			t.Errorf("%s: the run must end as a cancel (exit 130)", name)
		}
		r.cancel()
	}
}

// AC14: a step that suspends the screen through tea's exec leaves the n/N
// counter intact afterwards. The counter is read from the model: bubbletea's
// renderer is not reliable for a few frames after an exec that returns at once.
func TestProgressSuspend(t *testing.T) {
	var ran atomic.Bool
	var around func(func())
	shown, afterRan := make(chan struct{}), make(chan struct{})
	list := []steps.Step{
		fake("interactive", false, func(context.Context, *steps.Env) error {
			<-shown // the first frame is out: a real step suspends well after the start
			around(func() { ran.Store(true) })
			return nil
		}),
		fake("after", false, func(context.Context, *steps.Env) error { close(afterRan); return nil }),
	}
	r := newProgressRun(context.Background(), &steps.Env{}, list)
	tm := teatest.NewTestModel(t, r.m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() { tm.Quit() })
	r.start(tm.GetProgram(), func(a func(func())) { around = a })
	c := collect(t, tm)
	if !c.waitFor(t, 0, "1/2", 5*time.Second) {
		t.Fatalf("n/N missing from the output:\n%s", plain(c.since(0)))
	}
	close(shown)
	select {
	case <-afterRan:
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not go on after the suspend")
	}
	time.Sleep(200 * time.Millisecond) // the done message
	tm.Type("q")
	final := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*progressModel)
	if !ran.Load() {
		t.Error("the suspended function did not run")
	}
	if final.resumed != 1 {
		t.Errorf("the suspend came back through tea's exec %d times, want 1", final.resumed)
	}
	if v := plain(final.View()); !strings.Contains(v, "2/2") {
		t.Errorf("the counter after the suspend:\n%s", v)
	}
}

// RunProgress leaves the alt screen it entered, with ctrl-c as with q.
func TestRunProgressLeavesAltScreen(t *testing.T) {
	out := &syncBuf{}
	list := []steps.Step{fake("a", false, func(context.Context, *steps.Env) error { return nil })}
	pr, pw := io.Pipe()
	go func() {
		for !strings.Contains(out.String(), "q/esc exit") {
			time.Sleep(10 * time.Millisecond)
		}
		pw.Write([]byte("\x03"))
	}()
	if _, err := RunProgress(context.Background(), pr, out, &steps.Env{}, list, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("ctrl-c after the run: err = %v, want a cancel", err)
	}
	leftAltScreen(t, out.String())
}
