package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
)

// homeKeys drives a home model with keys and returns the choice it ends with.
func homeKeys(info HomeInfo, keys ...string) string {
	m := newHome(info)
	for _, k := range keys {
		m.Update(keyOf(k))
	}
	return m.choice
}

func TestHomeChoices(t *testing.T) {
	for name, c := range map[string]struct {
		info HomeInfo
		keys []string
		want string
	}{
		"set up defaults to update": {setUpInfo, []string{"enter"}, "update"},
		"set up init":               {setUpInfo, []string{"k", "enter"}, "init"},
		"not set up defaults init":  {freshInfo, []string{"enter"}, "init"},
		"machines":                  {freshInfo, []string{"j", "enter"}, "machines"},
		"arrows move":               {freshInfo, []string{"down", "enter"}, "machines"},
		"tab does not move":         {freshInfo, []string{"tab", "enter"}, "init"},
		"q quits":                   {setUpInfo, []string{"q"}, "quit"},
		"esc quits":                 {setUpInfo, []string{"esc"}, "quit"},
	} {
		if got := homeKeys(c.info, c.keys...); got != c.want {
			t.Errorf("%s: choice %q, want %q", name, got, c.want)
		}
	}
}

func TestHomeMenuHasNoQuitItem(t *testing.T) {
	if v := plain(resize(newHome(setUpInfo), 80, 24).View()); strings.Contains(v, "\n  quit") || strings.Contains(v, "> quit") {
		t.Errorf("quit is a key, not a menu item:\n%s", v)
	}
}

// RunHome itself: input in, choice out, in the alt screen.
func TestRunHomeReturnsTheChoice(t *testing.T) {
	var out bytes.Buffer
	got, err := RunHome(context.Background(), strings.NewReader("\r"), &out, HomeInfo{Version: "v1"}, MachinesInfo{})
	if err != nil || got.Choice != "init" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if !strings.HasSuffix(out.String(), "\x1b[?1049l") {
		t.Errorf("the output does not end with the alt-screen exit: %q", out.String())
	}
}

func TestRunHomeCtrlCIsInterrupted(t *testing.T) {
	got, err := RunHome(context.Background(), strings.NewReader("\x03"), &bytes.Buffer{}, HomeInfo{}, MachinesInfo{})
	if err != nil || got.Choice != "interrupted" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestRunHomeThroughMachinesAndAdd(t *testing.T) {
	// machines (j enter), add (enter), then ctrl-c cancels the form back to machines, q goes home, q quits.
	in := strings.NewReader("j\r\r\x03qq")
	got, err := RunHome(context.Background(), &slowReader{in}, &bytes.Buffer{}, HomeInfo{}, MachinesInfo{})
	if err != nil || got.Choice != "quit" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// slowReader hands out one byte at a time with a pause, so each key is its own message.
type slowReader struct{ r *strings.Reader }

func (s *slowReader) Read(p []byte) (int, error) {
	time.Sleep(60 * time.Millisecond)
	return s.r.Read(p[:min(1, len(p))])
}

func TestHomeShowsKeysReminderOnTeatest(t *testing.T) {
	info := HomeInfo{Version: "v1", SetUp: true, KeysReminder: "keys: last rotated 120 days ago; run athome keys rotate --laptop"}
	tm := teatest.NewTestModel(t, newHome(info), teatest.WithInitialTermSize(80, 24))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool {
		return strings.Contains(string(b), "last rotated 120 days ago")
	}, teatest.WithDuration(5*time.Second))
	tm.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second))
}
