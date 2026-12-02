package tui

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/muesli/termenv"
)

var (
	sgrRe  = regexp.MustCompile(`\x1b\[([0-9;]*)m`)
	ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
)

var (
	freshInfo = HomeInfo{Version: "0.7.0"}
	setUpInfo = HomeInfo{Version: "0.7.0", MachineType: "personal", Hostname: "LE2318", Handle: "someone", SetUp: true}
)

// forceColor makes lipgloss emit colour even though the test has no terminal.
func forceColor(t *testing.T) {
	t.Helper()
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
}

// plain strips escape codes, right-trims every line and drops trailing blank lines.
func plain(s string) string {
	ls := strings.Split(ansiRe.ReplaceAllString(s, ""), "\n")
	for i := range ls {
		ls[i] = strings.TrimRight(ls[i], " ")
	}
	return strings.TrimRight(strings.Join(ls, "\n"), "\n")
}

func viewLines(view string) []string {
	return strings.Split(strings.TrimSuffix(view, "\n"), "\n")
}

func keyOf(s string) tea.KeyMsg {
	switch s {
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// press sends keys one by one and drops the commands.
func press(m tea.Model, keys ...string) tea.Model {
	for _, k := range keys {
		m, _ = m.Update(keyOf(k))
	}
	return m
}

func pressOne(m tea.Model, k string) (tea.Model, tea.Cmd) { return m.Update(keyOf(k)) }

func resize(m tea.Model, w, h int) tea.Model {
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

// msgOf runs a command and returns its message; a command that blocks for
// more than a second (a tick, a check) gives nil.
func msgOf(c tea.Cmd) tea.Msg {
	if c == nil {
		return nil
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- c() }()
	select {
	case m := <-ch:
		return m
	case <-time.After(time.Second):
		return nil
	}
}

// quits reports whether c is, or batches, tea.Quit.
func quits(c tea.Cmd) bool {
	switch m := msgOf(c).(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		for _, sub := range m {
			if quits(sub) {
				return true
			}
		}
	}
	return false
}

// emits reports whether c, or a command it batches, yields a message of type T.
func emits[T any](c tea.Cmd) (T, bool) {
	var zero T
	switch m := msgOf(c).(type) {
	case T:
		return m, true
	case tea.BatchMsg:
		for _, sub := range m {
			if v, ok := emits[T](sub); ok {
				return v, true
			}
		}
	}
	return zero, false
}

// golden compares the plain view with testdata/<name>.golden, which is the
// expected content written by hand from the spec.
func golden(t *testing.T, name, got string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".golden"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimRight(string(b), "\n")
	if g := plain(got); g != want {
		t.Errorf("%s differs\n--- got\n%s\n--- want\n%s", name, g, want)
	}
}

// sgrParams returns every SGR parameter in s.
func sgrParams(s string) []int {
	var out []int
	for _, m := range sgrRe.FindAllStringSubmatch(s, -1) {
		for _, p := range strings.Split(m[1], ";") {
			if n, err := strconv.Atoi(p); err == nil {
				out = append(out, n)
			}
		}
	}
	return out
}

func isColourParam(n int) bool { return (n >= 30 && n <= 49) || (n >= 90 && n <= 107) }

// collector gathers a teatest program's output as it arrives.
type collector struct {
	mu sync.Mutex
	b  []byte
}

func collect(t *testing.T, tm *teatest.TestModel) *collector {
	c := &collector{}
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				b, _ := io.ReadAll(tm.Output())
				c.mu.Lock()
				c.b = append(c.b, b...)
				c.mu.Unlock()
			}
		}
	}()
	return c
}

func (c *collector) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.b)
}

func (c *collector) since(mark int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.b[mark:])
}

// waitFor polls until the output since mark contains want.
func (c *collector) waitFor(t *testing.T, mark int, want string, d time.Duration) bool {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if strings.Contains(ansiRe.ReplaceAllString(c.since(mark), ""), want) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}
