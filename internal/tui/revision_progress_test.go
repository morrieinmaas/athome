package tui

import (
	"context"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
	m.setElapsed(7 * time.Second)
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
	if r.ctx.Err() == nil || !quits(cmd) || m.(*progressModel).exitCode() != 130 {
		t.Errorf("y must cancel with exit 130 (cancelled=%v quit=%v code=%d)", r.ctx.Err() != nil, quits(cmd), m.(*progressModel).exitCode())
	}
}

// AC14: a step that suspends the screen leaves the n/N counter intact afterwards.
func TestProgressSuspend(t *testing.T) {
	var ran atomic.Bool
	var around func(func())
	list := []steps.Step{
		fake("interactive", false, func(context.Context, *steps.Env) error {
			around(func() { ran.Store(true) })
			return nil
		}),
		fake("after", false, func(context.Context, *steps.Env) error { return nil }),
	}
	r := newProgressRun(context.Background(), &steps.Env{}, list)
	tm := teatest.NewTestModel(t, r.m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() { tm.Quit() })
	r.start(tm.GetProgram(), func(a func(func())) { around = a })
	c := collect(t, tm)
	if !c.waitFor(t, 0, "1/2", 5*time.Second) || !c.waitFor(t, 0, "2/2", 5*time.Second) {
		t.Fatalf("n/N missing from the output:\n%s", plain(c.since(0)))
	}
	if !ran.Load() {
		t.Error("the suspended function did not run")
	}
}
