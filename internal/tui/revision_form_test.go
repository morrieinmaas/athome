package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
)

var stepRe = regexp.MustCompile(`Step (\d)/5 · ([^\n]+?)\s*(\n|$)`)

// AC9: every visible group of the init form shows its step header.
func TestStepHeaders(t *testing.T) {
	f := formOf(newFormState(Seed{}).plan(context.Background()))
	f.Update(tea.WindowSizeMsg{Width: 100, Height: 60})
	f.Init()
	names := []string{"Machine", "Identity", "Keys and secrets", "Network", "Extras"}
	var seen []int
	for i := 0; i < 20; i++ {
		v := plain(f.View())
		m := stepRe.FindStringSubmatch(v)
		if m == nil {
			t.Fatalf("group %d has no step header:\n%s", i, v)
		}
		n := int(m[1][0] - '0')
		if names[n-1] != strings.TrimSpace(m[2]) {
			t.Errorf("header %q does not match step %d (%s)", m[0], n, names[n-1])
		}
		seen = append(seen, n)
		f.NextGroup()
		if f.State != 0 { // completed
			break
		}
	}
	for i := 1; i < len(seen); i++ {
		if seen[i] < seen[i-1] {
			t.Errorf("steps out of order: %v", seen)
		}
	}
	if len(seen) == 0 || seen[0] != 1 || seen[len(seen)-1] != 5 {
		t.Errorf("steps seen %v, want 1 through 5", seen)
	}
}

func startInit(t *testing.T, s *formState, step int) (*teatest.TestModel, *collector) {
	t.Helper()
	tm := teatest.NewTestModel(t, newInitModel(context.Background(), s, step), teatest.WithInitialTermSize(100, 40))
	t.Cleanup(func() { tm.Quit() })
	return tm, collect(t, tm)
}

func finalInit(t *testing.T, tm *teatest.TestModel) *initModel {
	t.Helper()
	tm.Quit()
	return tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second)).(*initModel)
}

func send(tm *teatest.TestModel, keys ...string) {
	for _, k := range keys {
		tm.Send(keyOf(k))
		time.Sleep(30 * time.Millisecond)
	}
}

func focused(m *initModel) (key string, value any) {
	f := m.host.form.GetFocusedField()
	return f.GetKey(), f.GetValue()
}

// AC8: shift+tab from the first field of Identity lands on Hostname, answer kept.
func TestShiftTab(t *testing.T) {
	tm, _ := startInit(t, newFormState(Seed{}), 0)
	time.Sleep(100 * time.Millisecond)
	send(tm, "enter") // Machine type
	tm.Type("box1")
	send(tm, "enter") // Hostname -> Identity
	send(tm, "shift+tab")
	k, v := focused(finalInit(t, tm))
	if k != "hostname" || v != "box1" {
		t.Errorf("focus %q holding %v, want hostname holding box1", k, v)
	}
}

// E10: shift+tab skips the hidden Bitwarden groups; Network keeps Step 4/5.
func TestShiftTabHidden(t *testing.T) {
	s := newFormState(Seed{Values: map[string]string{"useBitwarden": "false"}})
	tm, c := startInit(t, s, 3)
	time.Sleep(150 * time.Millisecond)
	if !strings.Contains(plain(string(c.since(0))), "Step 4/5 · Network") {
		t.Errorf("Network does not show Step 4/5:\n%s", plain(c.since(0)))
	}
	send(tm, "shift+tab")
	if k, _ := focused(finalInit(t, tm)); k != "uploadSshKeys" {
		t.Errorf("focus %q, want uploadSshKeys (Upload keys to GitHub?)", k)
	}
}

// stubCheck returns after d with err, counting its calls.
func stubCheck(d time.Duration, err error, calls *atomic.Int32) func(context.Context, string) error {
	return func(ctx context.Context, _ string) error {
		calls.Add(1)
		select {
		case <-time.After(d):
		case <-ctx.Done():
		}
		return err
	}
}

var spinnerRunes = "⣾⣽⣻⢿⡿⣟⣯⣷"

// AC10: the spinner advances and only esc and ctrl-c respond during a check.
func TestCheckSpinner(t *testing.T) {
	var calls atomic.Int32
	s := newFormState(Seed{CheckHandle: stubCheck(300*time.Millisecond, nil, &calls)})
	tm, c := startInit(t, s, 1)
	time.Sleep(100 * time.Millisecond)
	tm.Type("octo")
	mark := c.len()
	send(tm, "enter")
	time.Sleep(10 * time.Millisecond)
	tm.Type("j")
	send(tm, "enter")
	time.Sleep(200 * time.Millisecond)
	frames := map[rune]bool{}
	for _, r := range c.since(mark) {
		if strings.ContainsRune(spinnerRunes, r) {
			frames[r] = true
		}
	}
	if len(frames) < 2 {
		t.Errorf("the spinner showed %d distinct frames, want at least 2", len(frames))
	}
	time.Sleep(400 * time.Millisecond)
	finalInit(t, tm)
	if got := *s.v["githubHandle"]; got != "octo" {
		t.Errorf("handle = %q: keys during a check must be ignored", got)
	}
	if calls.Load() != 1 {
		t.Errorf("check ran %d times, want 1", calls.Load())
	}
}

// AC10, E6: esc cancels the check, focus stays on the field, the late result is ignored.
func TestCheckCancel(t *testing.T) {
	var calls atomic.Int32
	late := fmt.Errorf("%w github.com: late", ErrCheckUnavailable)
	s := newFormState(Seed{CheckHandle: stubCheck(400*time.Millisecond, late, &calls)})
	tm, _ := startInit(t, s, 1)
	time.Sleep(100 * time.Millisecond)
	tm.Type("octo")
	send(tm, "enter")
	time.Sleep(50 * time.Millisecond)
	send(tm, "esc")
	time.Sleep(700 * time.Millisecond)
	m := finalInit(t, tm)
	if k, _ := focused(m); k != "githubHandle" {
		t.Errorf("focus %q, want githubHandle", k)
	}
	if v := plain(m.View()); strings.Contains(v, "could not reach") {
		t.Errorf("a cancelled check's late result shows:\n%s", v)
	}
}

// E7: a second enter while a check runs is ignored; one check, its result shows.
func TestCheckLatest(t *testing.T) {
	var calls atomic.Int32
	err := fmt.Errorf("%w github.com: offline", ErrCheckUnavailable)
	s := newFormState(Seed{CheckHandle: stubCheck(200*time.Millisecond, err, &calls)})
	tm, _ := startInit(t, s, 1)
	time.Sleep(100 * time.Millisecond)
	tm.Type("octo")
	send(tm, "enter")
	time.Sleep(10 * time.Millisecond)
	send(tm, "enter")
	time.Sleep(500 * time.Millisecond)
	m := finalInit(t, tm)
	if calls.Load() != 1 {
		t.Errorf("check ran %d times, want 1", calls.Load())
	}
	if v := plain(m.View()); !strings.Contains(v, "could not reach github.com") {
		t.Errorf("the check's result does not show:\n%s", v)
	}
}

// AC11: an unavailable check shows the override message; a second enter accepts.
func TestCheckUnavailable(t *testing.T) {
	var calls atomic.Int32
	err := fmt.Errorf("%w octo: offline", ErrCheckUnavailable)
	s := newFormState(Seed{CheckHandle: stubCheck(50*time.Millisecond, err, &calls)})
	tm, c := startInit(t, s, 1)
	time.Sleep(100 * time.Millisecond)
	tm.Type("octo")
	send(tm, "enter")
	if !c.waitFor(t, 0, "could not reach github.com: enter uses it anyway, esc edits", 2*time.Second) {
		t.Fatalf("message missing:\n%s", plain(c.since(0)))
	}
	send(tm, "enter")
	time.Sleep(100 * time.Millisecond)
	m := finalInit(t, tm)
	if k, _ := focused(m); k == "githubHandle" {
		t.Error("the second enter did not accept the value")
	}
	if *s.v["githubHandle"] != "octo" {
		t.Errorf("handle = %q", *s.v["githubHandle"])
	}
}

// toVaultURL opens the form at the Keys step and moves to the vault URL field.
func toVaultURL(t *testing.T, s *formState) (*teatest.TestModel, *collector) {
	tm, c := startInit(t, s, 2)
	time.Sleep(150 * time.Millisecond)
	send(tm, "enter", "enter", "enter") // use Bitwarden, ssh key, upload keys
	return tm, c
}

func TestCheckUnavailableBitwarden(t *testing.T) {
	var calls atomic.Int32
	err := fmt.Errorf("%w https://vault.example.org: offline", ErrCheckUnavailable)
	s := newFormState(Seed{CheckURL: stubCheck(50*time.Millisecond, err, &calls)})
	tm, c := toVaultURL(t, s)
	tm.Type("https://vault.example.org")
	send(tm, "enter")
	if !c.waitFor(t, 0, "could not reach vault.example.org: enter uses it anyway, esc edits", 2*time.Second) {
		t.Fatalf("message missing:\n%s", plain(c.since(0)))
	}
}

// AC11: any other error stays and cannot be accepted.
func TestCheckHardError(t *testing.T) {
	var calls atomic.Int32
	hard := errors.New("the URL must start with https://")
	s := newFormState(Seed{CheckURL: stubCheck(50*time.Millisecond, hard, &calls)})
	tm, c := toVaultURL(t, s)
	tm.Type("https://bad.example")
	send(tm, "enter")
	if !c.waitFor(t, 0, hard.Error(), 2*time.Second) {
		t.Fatalf("message missing:\n%s", plain(c.since(0)))
	}
	send(tm, "enter")
	time.Sleep(300 * time.Millisecond)
	m := finalInit(t, tm)
	if k, _ := focused(m); k != "bitwardenUrl" {
		t.Errorf("focus %q: the form advanced past a hard error", k)
	}
	if !strings.Contains(plain(m.View()), hard.Error()) {
		t.Errorf("the error disappeared:\n%s", plain(m.View()))
	}
}

// AC5: accessible mode skips hidden groups and runs the check synchronously.
func TestAccessibleHidden(t *testing.T) {
	t.Setenv("ATHOME_ACCESSIBLE", "1")
	var out bytes.Buffer
	var calls atomic.Int32
	var seenAtCall string
	seed := Seed{
		Values: map[string]string{"useBitwarden": "false"},
		CheckHandle: func(_ context.Context, _ string) error {
			calls.Add(1)
			seenAtCall = out.String()
			return nil
		},
	}
	in := strings.NewReader("1\nbox1\noctocat\n" + strings.Repeat("\n", 40))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	RunForm(ctx, in, &out, seed)
	if strings.Contains(out.String(), "\x1b[?25l") {
		t.Error("accessible mode must not start a full-screen program")
	}
	if strings.Contains(out.String(), "Bitwarden server URL") {
		t.Error("a hidden group's field was prompted")
	}
	if calls.Load() != 1 {
		t.Fatalf("check ran %d times, want 1", calls.Load())
	}
	if strings.Contains(seenAtCall, "Personal git name") {
		t.Error("the check ran after the next prompt was printed")
	}
}

// reviewItem is the cursor line of a review view.
func cursorLine(v string) string {
	for _, l := range strings.Split(plain(v), "\n") {
		if strings.HasPrefix(l, "> ") {
			return l
		}
	}
	return ""
}

// AC12: labels, not config keys, grouped under the five step names.
func TestReviewLabels(t *testing.T) {
	s := sampleState()
	v := plain(resize(newReview(s), 80, 40).View())
	for _, key := range append(append([]string{}, formKeys...), "sshKeyAction", "generateSshKey") {
		if strings.Contains(v, key) {
			t.Errorf("config key %q shows on review", key)
		}
	}
	idx := func(prefixTrimmed string) int {
		for i, l := range strings.Split(v, "\n") {
			if strings.TrimSpace(l) == prefixTrimmed {
				return i
			}
		}
		return -1
	}
	prev := -1
	for _, step := range []string{"Machine", "Identity", "Keys and secrets", "Network", "Extras"} {
		i := idx(step)
		if i <= prev {
			t.Fatalf("step header %q at line %d, previous at %d:\n%s", step, i, prev, v)
		}
		prev = i
	}
	ls := strings.Split(v, "\n")
	mt := -1
	for i, l := range ls {
		if strings.Contains(l, "Machine type") {
			mt = i
		}
	}
	if mt <= idx("Machine") || mt >= idx("Identity") {
		t.Errorf("Machine type (line %d) is not under Machine:\n%s", mt, v)
	}
	golden(t, "footer_review", ls[len(ls)-1])
}

// AC13: e opens the form at the cursor line's step, answers kept.
func TestReviewEdit(t *testing.T) {
	s := newFormState(Seed{Values: map[string]string{
		"machineType": "personal", "hostname": "box1", "githubHandle": "octocat", "useBitwarden": "false",
	}})
	r := resize(newReview(s), 80, 40)
	if !strings.Contains(cursorLine(r.View()), "Machine type") {
		t.Fatalf("the cursor starts on %q, want Machine type", cursorLine(r.View()))
	}
	_, cmd := pressOne(r, "e")
	e, ok := emits[editMsg](cmd)
	if !ok || e.step != 0 {
		t.Fatalf("e on Machine type gave %+v ok=%v, want step 0", e, ok)
	}
	for i := 0; i < 40 && !strings.Contains(cursorLine(r.View()), "Mesh VPN"); i++ {
		r = press(r, "j")
	}
	if !strings.Contains(cursorLine(r.View()), "Mesh VPN") {
		t.Fatalf("j never reaches the Network line:\n%s", plain(r.View()))
	}
	_, cmd = pressOne(r, "e")
	e, ok = emits[editMsg](cmd)
	if !ok || e.step != 3 {
		t.Fatalf("e on a Network line gave %+v ok=%v, want step 3", e, ok)
	}
	tm, c := startInit(t, s, e.step)
	time.Sleep(150 * time.Millisecond)
	m := finalInit(t, tm)
	if k, _ := focused(m); k != "meshProvider" {
		t.Errorf("the form opened at %q, want meshProvider (Network)", k)
	}
	if !strings.Contains(plain(c.since(0)), "Step 4/5 · Network") {
		t.Error("the form did not open on the Network group")
	}
	if *s.v["hostname"] != "box1" || *s.v["githubHandle"] != "octocat" {
		t.Error("answers were not kept")
	}
}

// AC13: q and esc ask before discarding.
func TestReviewDiscard(t *testing.T) {
	r := resize(newReview(sampleState()), 80, 40)
	m, cmd := pressOne(r, "q")
	if quits(cmd) || !strings.Contains(plain(m.View()), "discard answers? [y/N]") {
		t.Fatalf("q must ask first:\n%s", plain(m.View()))
	}
	m, cmd = pressOne(m, "n")
	if quits(cmd) || strings.Contains(plain(m.View()), "discard answers?") || !strings.Contains(plain(m.View()), "Machine type") {
		t.Errorf("n must stay on review:\n%s", plain(m.View()))
	}
	m, _ = pressOne(m, "esc")
	if !strings.Contains(plain(m.View()), "discard answers? [y/N]") {
		t.Fatalf("esc must ask first:\n%s", plain(m.View()))
	}
	m, cmd = pressOne(m, "y")
	if !quits(cmd) || m.(*reviewModel).choice != "quit" {
		t.Errorf("y must quit with exit 0 (quit=%v)", quits(cmd))
	}
}

// AC13: b is gone.
func TestReviewNoB(t *testing.T) {
	r := resize(newReview(sampleState()), 80, 40)
	before := r.View()
	m, cmd := pressOne(r, "b")
	if cmd != nil || m.View() != before {
		t.Error("b must change nothing")
	}
}
