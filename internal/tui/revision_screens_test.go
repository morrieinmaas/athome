package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/morrieinmaas/athome/internal/steps"
)

func sampleState() *formState {
	return newFormState(Seed{Values: map[string]string{
		"machineType": "personal", "hostname": "box1", "githubHandle": "octocat",
		"personalName": "Octo Cat", "meshProvider": "none", "useBitwarden": "false",
	}})
}

func machinesInfo() MachinesInfo {
	return MachinesInfo{Rows: []MachineRow{{"box1", "host1", "work/x"}, {"box2", "host2", "work/y"}}}
}

// progressWith builds a progress model with one row per state ("" is pending).
func progressWith(t *testing.T, states ...string) *progressModel {
	t.Helper()
	list := make([]steps.Step, len(states))
	for i := range list {
		list[i].Name = fmt.Sprintf("step%d", i+1)
	}
	r := newProgressRun(context.Background(), &steps.Env{}, list)
	t.Cleanup(r.cancel)
	for i, s := range states {
		r.m.rows[i].state = s
		if s == "fail" {
			r.m.rows[i].err = fmt.Errorf("boom")
		}
	}
	return r.m
}

// screens are the six custom screens at 80x24 plus the add form.
func screens(t *testing.T) map[string]tea.Model {
	t.Helper()
	app := newApp(appConfig{Home: freshInfo, Machines: MachinesInfo{}})
	add := press(resize(app, 100, 24), "j", "enter", "enter")
	return map[string]tea.Model{
		"home":     resize(newHome(setUpInfo), 80, 24),
		"machines": resize(newMachines(machinesInfo()), 80, 24),
		"pick":     press(resize(newMachines(machinesInfo()), 80, 24), "j", "enter"),
		"confirm":  press(resize(newMachines(machinesInfo()), 80, 24), "j", "j", "enter", "enter"),
		"review":   resize(newReview(sampleState()), 80, 24),
		"progress": resize(progressWith(t, "done", "apply", ""), 80, 24),
		"add":      add,
	}
}

// AC3: the footer is exactly the keys the screen handles, ctrl-c quit always among them.
func TestFooterKeys(t *testing.T) {
	scr := screens(t)
	for _, name := range []string{"home", "machines", "pick", "confirm", "review", "progress"} {
		t.Run(name, func(t *testing.T) {
			lines := strings.Split(plain(scr[name].View()), "\n")
			footer := lines[len(lines)-1]
			if !strings.Contains(footer, "ctrl-c") {
				t.Errorf("footer %q lacks ctrl-c", footer)
			}
			golden(t, "footer_"+name, footer)
		})
	}
}

// E1: at 50 columns the footer wraps onto two lines and keeps every key.
func TestFooterNarrow(t *testing.T) {
	wide := strings.Split(plain(resize(newHome(setUpInfo), 80, 24).View()), "\n")
	narrow := strings.Split(plain(resize(newHome(setUpInfo), 50, 24).View()), "\n")
	foot := narrow[len(narrow)-2:]
	for _, l := range foot {
		if w := lipgloss.Width(l); w > 50 || strings.TrimSpace(l) == "" {
			t.Errorf("footer line %q is %d cells wide", l, w)
		}
	}
	if len(narrow) > 24 {
		t.Errorf("view is %d lines", len(narrow))
	}
	joined := strings.Join(foot, " ")
	for _, key := range []string{"j/k", "enter", "q/esc", "ctrl-c"} {
		if !strings.Contains(wide[len(wide)-1], key) || !strings.Contains(joined, key) {
			t.Errorf("key %q missing from the wrapped footer %q", key, joined)
		}
	}
}

func lineAfterSGR(s string) bool {
	for _, p := range sgrParams(s) {
		if isColourParam(p) {
			return true
		}
	}
	return false
}

// AC4: with NO_COLOR=1 no screen emits a colour parameter; without it, colour is on.
func TestNoColor(t *testing.T) {
	forceColor(t)
	t.Run("control: colour is on without NO_COLOR", func(t *testing.T) {
		t.Setenv("NO_COLOR", "")
		if !lineAfterSGR(resize(newHome(setUpInfo), 80, 24).View()) {
			t.Error("home emits no colour even when NO_COLOR is unset")
		}
	})
	t.Setenv("NO_COLOR", "1")
	for name, m := range screens(t) {
		t.Run(name, func(t *testing.T) {
			for _, p := range sgrParams(m.View()) {
				if isColourParam(p) {
					t.Fatalf("SGR parameter %d with NO_COLOR=1", p)
				}
			}
		})
	}
}

// E5: NO_COLOR="" counts as unset.
func TestNoColorEmpty(t *testing.T) {
	forceColor(t)
	t.Setenv("NO_COLOR", "")
	if !lineAfterSGR(resize(newHome(setUpInfo), 80, 24).View()) {
		t.Error("home emits no SGR colour parameter with NO_COLOR empty")
	}
}

// AC17: header, default and visible items follow the set-up state.
func TestHomeNotSetUp(t *testing.T) {
	out := plain(resize(newHome(freshInfo), 80, 24).View())
	ls := strings.Split(out, "\n")
	if ls[0] != "athome 0.7.0 · not set up" {
		t.Errorf("header %q", ls[0])
	}
	if !strings.Contains(out, "> init") || strings.Contains(out, "update") {
		t.Errorf("want init as the default and no update:\n%s", out)
	}
}

func TestHomeSetUpState(t *testing.T) {
	out := plain(resize(newHome(setUpInfo), 80, 24).View())
	if ls := strings.Split(out, "\n"); ls[0] != "athome 0.7.0 · personal · LE2318 · @someone" {
		t.Errorf("header %q", ls[0])
	}
	if !strings.Contains(out, "> update") {
		t.Errorf("want update as the default:\n%s", out)
	}
	golden(t, "home_set_up", out)
}

func TestHomeKeysReminder(t *testing.T) {
	info := setUpInfo
	info.KeysReminder = "ssh keys are due for rotation"
	ls := strings.Split(plain(resize(newHome(info), 80, 24).View()), "\n")
	if ls[1] != "ssh keys are due for rotation" {
		t.Errorf("line 2 = %q, want the reminder", ls[1])
	}
	plainLs := strings.Split(plain(resize(newHome(setUpInfo), 80, 24).View()), "\n")
	if !strings.HasPrefix(strings.TrimSpace(plainLs[1]), "init") {
		t.Errorf("without a reminder line 2 = %q, want the menu", plainLs[1])
	}
}

// AC18: an empty inventory says so once and offers only add.
func TestMachinesEmpty(t *testing.T) {
	out := plain(resize(newMachines(MachinesInfo{}), 80, 24).View())
	out = out[:strings.LastIndex(out, "\n")] // the footer lists keys, not menu items
	if n := strings.Count(out, "no machines yet"); n != 1 {
		t.Errorf("'no machines yet' appears %d times:\n%s", n, out)
	}
	for _, gone := range []string{"sync", "remove", "back"} {
		if strings.Contains(out, gone) {
			t.Errorf("%q must not be offered:\n%s", gone, out)
		}
	}
	if !strings.Contains(out, "> add") {
		t.Errorf("add is not offered:\n%s", out)
	}
}

// AC19: the User default stays with the caller; the screen adds no fallback.
func TestAddUserDefault(t *testing.T) {
	t.Setenv("USER", "alice")
	if v := newAddValues(MachinesInfo{User: ""}); v.user != "" {
		t.Errorf("user = %q, want empty", v.user)
	}
}

// AC1: esc and q go back one level on machines, pick and confirm.
func TestBackOneLevel(t *testing.T) {
	machinesApp := func() *appModel {
		return press(resize(newApp(appConfig{Home: setUpInfo, Machines: machinesInfo()}), 80, 24), "j", "enter").(*appModel)
	}
	for _, k := range []string{"esc", "q"} {
		t.Run("machines/"+k, func(t *testing.T) {
			a := machinesApp()
			if _, ok := a.screen.(*machinesModel); !ok {
				t.Fatalf("screen is %T, want machines", a.screen)
			}
			press(a, k)
			if _, ok := a.screen.(*homeModel); !ok {
				t.Errorf("screen is %T, want home", a.screen)
			}
		})
		t.Run("pick/"+k, func(t *testing.T) {
			a := machinesApp()
			press(a, "j", "enter")
			m, ok := a.screen.(*machinesModel)
			if !ok || m.stage != "pick" {
				t.Fatalf("screen %T, want the pick stage", a.screen)
			}
			press(a, k)
			if m, ok := a.screen.(*machinesModel); !ok || m.stage != "" {
				t.Errorf("screen %T, want the machines list", a.screen)
			}
		})
		t.Run("confirm/"+k, func(t *testing.T) {
			a := machinesApp()
			press(a, "j", "j", "enter", "enter")
			m, ok := a.screen.(*machinesModel)
			if !ok || m.stage != "confirm" {
				t.Fatalf("screen %T, want the confirm stage", a.screen)
			}
			press(a, k)
			if m, ok := a.screen.(*machinesModel); !ok || m.stage != "pick" {
				t.Errorf("screen %T, want the pick stage", a.screen)
			}
		})
		t.Run("home/"+k, func(t *testing.T) {
			_, cmd := pressOne(newHome(setUpInfo), k)
			if !quits(cmd) {
				t.Error("home must quit")
			}
		})
	}
}

// AC1: after a successful update from home, esc returns home and q exits 0.
func TestBackOneLevelProgress(t *testing.T) {
	done := func() *progressModel {
		m := progressWith(t, "done", "done")
		m.fromHome = true
		m2, cmd := m.Update(doneMsg{})
		if cmd != nil {
			t.Fatal("a finished run must stay on screen until a key")
		}
		return m2.(*progressModel)
	}
	_, cmd := pressOne(done(), "esc")
	if _, ok := emits[goHomeMsg](cmd); !ok {
		t.Error("esc after a successful update from home must go home")
	}
	m := done()
	_, cmd = pressOne(m, "q")
	if !quits(cmd) || m.canceled || m.backHome {
		t.Errorf("q must leave with the run's own result (quit=%v)", quits(cmd))
	}
}

// AC2: ctrl-c in the add form goes back to machines and does not exit.
func TestAddFormCtrlC(t *testing.T) {
	a := newApp(appConfig{Home: freshInfo, Machines: MachinesInfo{}})
	resize(a, 100, 24)
	press(a, "j", "enter", "enter") // machines, then add
	if _, ok := a.screen.(*machinesModel); ok || a.screen == nil {
		t.Fatalf("screen is %T, want the add form", a.screen)
	}
	_, cmd := pressOne(a, "ctrl+c")
	if quits(cmd) {
		t.Error("ctrl-c in the add form must not quit")
	}
	if _, ok := a.screen.(*machinesModel); !ok {
		t.Errorf("screen is %T, want machines", a.screen)
	}
}

// AC19: the add form fits 100x24 with its title and the ctrl-c cancel help.
func TestAddFormFits(t *testing.T) {
	v := screens(t)["add"].View()
	if n := len(viewLines(v)); n > 24 {
		t.Errorf("add form is %d lines high", n)
	}
	p := plain(v)
	for _, want := range []string{"Add a machine", "ctrl-c cancel"} {
		if !strings.Contains(p, want) {
			t.Errorf("view lacks %q:\n%s", want, p)
		}
	}
}

// AC6: back from machines leaves only the home frame.
func TestOneFrame(t *testing.T) {
	a := resize(newApp(appConfig{Home: setUpInfo, Machines: machinesInfo()}), 80, 24)
	press(a, "j", "enter")
	if !strings.Contains(plain(a.View()), "machines") {
		t.Fatal("machines did not open")
	}
	press(a, "esc")
	golden(t, "home_set_up", a.View())
}

// E2: a resize reflows; nothing of the 50 column layout is left.
func TestResize(t *testing.T) {
	m := resize(resize(newHome(setUpInfo), 50, 10), 120, 40)
	v := m.View()
	for _, l := range strings.Split(plain(v), "\n") {
		if lipgloss.Width(l) > 120 {
			t.Errorf("line %q is wider than 120", l)
		}
	}
	if got, want := plain(v), plain(resize(newHome(setUpInfo), 120, 40).View()); got != want {
		t.Errorf("a resized view differs from a fresh one\n--- got\n%s\n--- want\n%s", got, want)
	}
	if !strings.Contains(plain(v), "j/k move · enter select · q/esc quit · ctrl-c quit") {
		t.Error("the footer must be one line at 120 columns")
	}
}

// E3: at height 10 the list scrolls; header first, footer last, exactly 10 lines.
func TestHeight10(t *testing.T) {
	var rows []MachineRow
	for i := 0; i < 20; i++ {
		rows = append(rows, MachineRow{fmt.Sprintf("box%02d", i), fmt.Sprintf("host%d", i), "work/x"})
	}
	v := resize(newMachines(MachinesInfo{Rows: rows}), 80, 10).View()
	ls := viewLines(v)
	if len(ls) != 10 {
		t.Fatalf("view is %d lines, want 10:\n%s", len(ls), v)
	}
	if !strings.Contains(ls[0], "machines") || !strings.Contains(ls[9], "ctrl-c quit") {
		t.Errorf("header %q footer %q", ls[0], ls[9])
	}
}

// E9: 200 machines, 150 j: the cursor line is visible and the view fits.
func TestLongList(t *testing.T) {
	var rows []MachineRow
	for i := 0; i < 200; i++ {
		rows = append(rows, MachineRow{Name: fmt.Sprintf("m%03d", i)})
	}
	m := press(resize(newMachines(MachinesInfo{Rows: rows}), 80, 24), "j", "enter") // sync: the pick list
	for i := 0; i < 150; i++ {
		m = press(m, "j")
	}
	v := m.View()
	if n := len(viewLines(v)); n > 24 {
		t.Errorf("view is %d lines, want at most 24", n)
	}
	if !strings.Contains(plain(v), "> m150") {
		t.Errorf("the cursor line > m150 is not visible:\n%s", plain(v))
	}
}

// AC20: a key written before the program starts is not dropped.
func TestStartupKey(t *testing.T) {
	pr, pw := io.Pipe()
	go pw.Write([]byte("j"))
	a := newApp(appConfig{Home: freshInfo})
	var out strings.Builder
	p := tea.NewProgram(a, tea.WithInput(pr), tea.WithOutput(&out), tea.WithoutSignals())
	go func() {
		time.Sleep(500 * time.Millisecond)
		p.Quit()
	}()
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	if v := plain(a.View()); !strings.Contains(v, "> machines") {
		t.Errorf("the first key was dropped, home is:\n%s", v)
	}
}

// E8: names with wide or accented characters keep the columns aligned.
func TestUnicodeAlign(t *testing.T) {
	info := MachinesInfo{Rows: []MachineRow{{"büro-π", "host1", "work/x"}, {"box1", "host2", "work/y"}, {"山田", "host3", "work/z"}}}
	var offsets []int
	for _, l := range strings.Split(plain(resize(newMachines(info), 80, 24).View()), "\n") {
		if i := strings.Index(l, "host"); i >= 0 {
			offsets = append(offsets, lipgloss.Width(l[:i]))
		}
	}
	if len(offsets) != 3 || offsets[0] != offsets[1] || offsets[1] != offsets[2] {
		t.Errorf("the host column starts at cell offsets %v, want one offset", offsets)
	}
}

// An unreadable inventory is an error on the screen, not an empty inventory.
func TestMachinesShowsInventoryError(t *testing.T) {
	out := plain(resize(newMachines(MachinesInfo{Err: "machines: bad toml"}), 80, 24).View())
	if !strings.Contains(out, "machines: bad toml") || strings.Contains(out, "no machines yet") {
		t.Errorf("want the error and not 'no machines yet':\n%s", out)
	}
}

// At 50 columns the footer takes two lines and the body still fits.
func TestMachinesNarrow(t *testing.T) {
	var rows []MachineRow
	for i := 0; i < 20; i++ {
		rows = append(rows, MachineRow{Name: fmt.Sprintf("box%02d", i)})
	}
	ls := viewLines(resize(newMachines(MachinesInfo{Rows: rows}), 50, 12).View())
	if len(ls) != 12 || !strings.Contains(strings.Join(ls[10:], " "), "ctrl-c quit") || !strings.Contains(plain(strings.Join(ls, "\n")), "> add") {
		t.Errorf("%d lines, want 12 with the menu and a two line footer:\n%s", len(ls), strings.Join(ls, "\n"))
	}
}

// Accessible mode: an aborted run is a quit, an input that ends is not an error.
func TestAccessibleEndsCleanly(t *testing.T) {
	t.Setenv("ATHOME_ACCESSIBLE", "1")
	if _, err := RunForm(context.Background(), strings.NewReader(""), io.Discard, Seed{}); errors.Is(err, ErrQuit) || err != nil {
		t.Errorf("EOF: err = %v, want answers and no error", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunForm(ctx, strings.NewReader("1\n"), io.Discard, Seed{}); !errors.Is(err, ErrQuit) {
		t.Errorf("cancelled: err = %v, want ErrQuit", err)
	}
}
