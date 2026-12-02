package cli

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/morrieinmaas/athome/internal/machines"
	"github.com/morrieinmaas/athome/internal/run"
	"github.com/morrieinmaas/athome/internal/run/runtest"
	"github.com/morrieinmaas/athome/internal/steps"
)

// leftAltScreen checks that the last entry into the alt screen is followed by an exit.
func leftAltScreen(t *testing.T, out string) {
	t.Helper()
	if in, left := strings.LastIndex(out, "\x1b[?1049h"), strings.LastIndex(out, "\x1b[?1049l"); in < 0 || left < in {
		t.Errorf("the alt screen was not left: %q", out)
	}
}

var revAnsi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// rev is a sandbox for Main with a terminal: a temp HOME and repo, TTY seams
// true, a fake runner, a one-step init list, and os.Stdin / os.Stdout swapped
// for a pipe and a file while Main runs. Nothing touches the real home.
type rev struct {
	t      *testing.T
	home   string
	repo   string
	fake   *runtest.Fake
	runner run.Runner
}

func revSandbox(t *testing.T) *rev {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("PATH", os.Getenv("PATH"))
	t.Setenv("HOSTNAME", "testbox")
	t.Setenv("NO_COLOR", "")
	for _, k := range []string{"GITHUB_TOKEN", "ATHOME_CI", "ATHOME_REPO", "ATHOME_PLAIN", "ATHOME_ACCESSIBLE", "ATHOME_FROM_HOME", "ATHOME_GITHUB_HANDLE", "ATHOME_WORK_EMAIL", "ATHOME_RELEASE_BASE"} {
		t.Setenv(k, "")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, ".chezmoiroot"), []byte("home\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	r := &rev{t: t, home: home, repo: repo, fake: runtest.NewFake()}
	r.runner = r.fake

	oldIn, oldOut, oldRunner, oldList, oldGet, oldVer, oldExec := stdinIsTTY, stdoutIsTTY, newRunner, stepList, httpGet, Version, updateExec
	t.Cleanup(func() {
		stdinIsTTY, stdoutIsTTY, newRunner, stepList, httpGet, Version, updateExec = oldIn, oldOut, oldRunner, oldList, oldGet, oldVer, oldExec
	})
	stdinIsTTY, stdoutIsTTY = func() bool { return true }, func() bool { return true }
	newRunner = func() run.Runner { return r.runner }
	stepList = func() []steps.Step {
		return []steps.Step{{Name: "noop", Check: func(context.Context, *steps.Env) (bool, error) { return false, nil }, Apply: func(context.Context, *steps.Env) error { return nil }}}
	}
	httpGet = func(context.Context, string) (int, error) { return http.StatusOK, nil }
	return r
}

// setUp writes a chezmoi.toml that makes the machine "set up".
func (r *rev) setUp(handle string) {
	r.t.Helper()
	dir := filepath.Join(r.home, ".config", "chezmoi")
	os.MkdirAll(dir, 0o755)
	body := fmt.Sprintf("[data]\n  machineType = \"personal\"\n  hostname = \"hb\"\n  githubHandle = %q\n", handle)
	if err := os.WriteFile(filepath.Join(dir, "chezmoi.toml"), []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// updateRules lets the update steps run against the fake: one release tag, nothing missing.
func (r *rev) updateRules() {
	r.fake.On("git", "-C", r.repo, "tag", "--list").Return(run.Result{Stdout: "v1.1.0\n"})
	r.fake.On("mise", "ls", "--missing", "--json").Return(run.Result{Stdout: "{}"})
}

// session is one running Main: keys go in through a pipe, output is read from a file.
type session struct {
	t        *testing.T
	pw       *os.File
	out      *os.File
	finished atomic.Bool
	code     chan int
	stderr   *strings.Builder
}

func (r *rev) start(args ...string) *session {
	r.t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		r.t.Fatal(err)
	}
	out, err := os.CreateTemp(r.t.TempDir(), "out")
	if err != nil {
		r.t.Fatal(err)
	}
	s := &session{t: r.t, pw: pw, out: out, code: make(chan int, 1), stderr: &strings.Builder{}}
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = pr, out
	r.t.Cleanup(func() { os.Stdin, os.Stdout = oldIn, oldOut; pr.Close(); pw.Close(); out.Close() })
	go func() {
		c := Main(args, out, s.stderr)
		s.finished.Store(true)
		s.code <- c
	}()
	return s
}

// keys writes each key with a pause, so the program reads them one at a time.
func (s *session) keys(ks ...string) {
	for _, k := range ks {
		b := map[string]string{"enter": "\r", "esc": "\x1b", "ctrl+c": "\x03", "tab": "\t", "shift+tab": "\x1b[Z"}[k]
		if b == "" {
			b = k
		}
		s.pw.WriteString(b)
		time.Sleep(120 * time.Millisecond)
	}
}

func (s *session) text() string {
	b, _ := os.ReadFile(s.out.Name())
	return string(b)
}

func (s *session) plain() string { return revAnsi.ReplaceAllString(s.text(), "") }

// waitText polls until the plain output contains want; it gives up quietly after d.
func (s *session) waitText(want string, d time.Duration) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if strings.Contains(s.plain(), want) {
			return true
		}
		time.Sleep(30 * time.Millisecond)
	}
	return false
}

// wait returns Main's exit code, or fails the test when it does not return.
func (s *session) wait() int {
	s.t.Helper()
	select {
	case c := <-s.code:
		return c
	case <-time.After(8 * time.Second):
		s.t.Fatalf("Main did not return; output so far:\n%q", s.plain())
		return -1
	}
}

// toReview walks the init form with enter until the review screen shows.
func (s *session) toReview() {
	typed := false
	for i := 0; i < 60 && !strings.Contains(s.plain(), "Review"); i++ {
		if !typed && strings.Contains(s.plain(), "GitHub username") {
			s.keys("o", "c", "t", "o")
			typed = true
		}
		s.keys("enter")
	}
}

func TestHomeQuitExit(t *testing.T) {
	for _, key := range []string{"q", "esc"} {
		t.Run(key, func(t *testing.T) {
			s := revSandbox(t).start()
			s.keys(key)
			if code := s.wait(); code != 0 {
				t.Errorf("exit %d, want 0", code)
			}
			leftAltScreen(t, s.text())
		})
	}
}

func blockingSteps() []steps.Step {
	return []steps.Step{{Name: "block",
		Check: func(context.Context, *steps.Env) (bool, error) { return false, nil },
		Apply: func(ctx context.Context, _ *steps.Env) error { <-ctx.Done(); return ctx.Err() }}}
}

func TestCtrlCExit(t *testing.T) {
	cases := map[string]func(r *rev, s *session){
		"home":     func(r *rev, s *session) {},
		"machines": func(r *rev, s *session) { s.keys("j", "enter") },
		"init form": func(r *rev, s *session) {
			s.keys("enter", "enter") // init, then Machine type: the Hostname input is focused
		},
		"review": func(r *rev, s *session) { s.keys("enter"); s.toReview() },
		"finished run": func(r *rev, s *session) {
			s.keys("enter")
			s.toReview()
			s.keys("enter")
			s.waitText("q/esc exit", 3*time.Second)
		},
		"progress": func(r *rev, s *session) {
			stepList = blockingSteps
			s.keys("enter")
			s.toReview()
			s.keys("enter")
			s.waitText("block", 3*time.Second)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := revSandbox(t)
			s := r.start()
			setup(r, s)
			s.keys("ctrl+c")
			if code := s.wait(); code != 130 {
				t.Errorf("exit %d, want 130", code)
			}
			leftAltScreen(t, s.text())
		})
	}
}

func TestSigtermExit(t *testing.T) {
	for _, c := range []struct {
		sig  syscall.Signal
		want int
	}{{syscall.SIGTERM, 143}, {syscall.SIGINT, 130}} {
		t.Run(c.sig.String(), func(t *testing.T) {
			guard := make(chan os.Signal, 4) // the test process must survive a signal sent before Main listens
			signal.Notify(guard, c.sig)
			t.Cleanup(func() { signal.Stop(guard) })
			s := revSandbox(t).start()
			s.waitText("athome", 2*time.Second)
			time.Sleep(200 * time.Millisecond)
			syscall.Kill(os.Getpid(), c.sig)
			if code := s.wait(); code != c.want {
				t.Errorf("exit %d, want %d", code, c.want)
			}
			leftAltScreen(t, s.text())
		})
	}
}

// AC5: ATHOME_ACCESSIBLE=1 gives huh's line prompts.
func TestAccessibleInit(t *testing.T) {
	r := revSandbox(t)
	t.Setenv("ATHOME_ACCESSIBLE", "1")
	s := r.start("init")
	s.keys("1\n")
	s.pw.Close()
	s.wait()
	out := s.text()
	if !regexp.MustCompile(`(?m)^Machine type`).MatchString(revAnsi.ReplaceAllString(out, "")) {
		t.Errorf("no line starts with 'Machine type':\n%q", out)
	}
	for _, bad := range []string{"\x1b[?25l", "\x1b[A"} {
		if strings.Contains(out, bad) {
			t.Errorf("output contains %q: not line prompts", bad)
		}
	}
}

// AC5: no terminal alone never means accessible mode.
func TestAccessibleNotFromNoTTY(t *testing.T) {
	r := revSandbox(t)
	stdinIsTTY, stdoutIsTTY = func() bool { return false }, func() bool { return false }
	s := r.start("init")
	s.pw.Close()
	s.wait()
	if regexp.MustCompile(`(?m)^Machine type`).MatchString(s.plain()) {
		t.Errorf("huh's accessible form ran without ATHOME_ACCESSIBLE:\n%s", s.plain())
	}
}

// E4: without a terminal there is no TUI.
func TestNoTTY(t *testing.T) {
	r := revSandbox(t)
	stdinIsTTY = func() bool { return false }
	s := r.start()
	s.pw.Close()
	if code := s.wait(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if !strings.Contains(s.text(), "Usage: athome") || strings.Contains(s.text(), "\x1b[?1049h") {
		t.Errorf("want usage and no alt screen: %q", s.text())
	}
}

// hookRunner runs the fake and calls on first, so a step can change the machine.
type hookRunner struct {
	run.Runner
	on func(run.Cmd)
}

func (h hookRunner) Run(ctx context.Context, c run.Cmd) (run.Result, error) {
	h.on(c)
	return h.Runner.Run(ctx, c)
}

// AC7: after update from home without a binary change, home shows the updated state.
func TestUpdateFromHomeReturns(t *testing.T) {
	r := revSandbox(t)
	r.setUp("oldhandle")
	r.updateRules()
	Version = "dev"
	r.runner = hookRunner{r.fake, func(c run.Cmd) {
		if c.Name == "chezmoi" && len(c.Args) > 0 && c.Args[0] == "apply" {
			r.setUp("newhandle")
		}
	}}
	s := r.start()
	s.waitText("@oldhandle", 2*time.Second)
	s.keys("enter") // update is the default of a set-up machine
	s.waitText("5/5", 3*time.Second)
	s.keys("esc")
	shown := s.waitText("@newhandle", 2*time.Second)
	s.keys("q")
	if code := s.wait(); code != 0 || !shown {
		t.Errorf("exit %d, home with @newhandle shown: %v\n%s", code, shown, s.plain())
	}
}

// AC7: a replaced binary is exec'd with update --to, --yes kept; the new binary returns to home.
func TestUpdateFromHomeReexec(t *testing.T) {
	asset := "athome_" + runtime.GOOS + "_" + runtime.GOARCH
	body := "new binary"
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/v0.7.0/" + asset:
			fmt.Fprint(w, body)
		case "/v0.7.0/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n", sum, asset)
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(srv.Close)
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"update"}, []string{"update", "--to", "v0.7.0"}},
		{[]string{"update", "--yes"}, []string{"update", "--to", "v0.7.0", "--yes"}},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			r := revSandbox(t)
			stdinIsTTY = func() bool { return false }
			r.fake.On("git", "-C", r.repo, "tag", "--list").Return(run.Result{Stdout: "v0.7.0\n"})
			t.Setenv("ATHOME_RELEASE_BASE", srv.URL)
			Version = "0.6.0"
			var path string
			var argv []string
			updateExec = func(p string, a []string) error { path, argv = p, a; return nil }
			r.runner = r.fake
			if code, _, stderr := run2(c.args...); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			if want := filepath.Join(r.home, ".local", "bin", "athome"); path != want || !reflect.DeepEqual(argv, append([]string{want}, c.want...)) {
				t.Errorf("exec %q %q, want %q %q", path, argv, want, c.want)
			}
		})
	}
	t.Run("the new binary returns to home", func(t *testing.T) {
		r := revSandbox(t)
		r.setUp("octo")
		r.updateRules()
		Version = "dev"
		t.Setenv("ATHOME_FROM_HOME", "1")
		s := r.start("update")
		s.waitText("5/5", 3*time.Second)
		s.keys("esc")
		shown := s.waitText("athome dev · personal · hb · @octo", 2*time.Second)
		s.keys("q")
		if code := s.wait(); code != 0 || !shown {
			t.Errorf("exit %d, home shown after the update: %v\n%s", code, shown, s.plain())
		}
	})
}

// AC22: init from home exits the TUI and prints the finish summary after it.
func TestInitFromHomeExits(t *testing.T) {
	r := revSandbox(t)
	s := r.start()
	s.keys("enter") // init is the default of a machine that is not set up
	s.toReview()
	s.keys("enter")
	s.waitText("1/1", 3*time.Second)
	s.keys("q")
	if code := s.wait(); code != 0 {
		t.Errorf("exit %d, want 0\n%s", code, s.plain())
	}
	out := s.plain()
	summary := strings.LastIndex(out, "athome: applied")
	if summary < 0 {
		t.Fatalf("no finish summary:\n%s", out)
	}
	if strings.Contains(out[summary:], "not set up") {
		t.Error("home was shown after the summary")
	}
	end := strings.LastIndex(s.text(), "\x1b[?1049l")
	if end < 0 || !strings.Contains(s.text()[end:], "athome: applied") {
		t.Error("the summary does not come after the alt-screen exit")
	}
}

// AC15: after a failed step the summary and the error stay until q or esc.
func TestProgressFailure(t *testing.T) {
	failing := func(r *rev) {
		r.updateRules()
		r.fake.On("mise", "ls", "--missing", "--json").Return(run.Result{Code: 1, Stderr: "boom"})
		Version = "dev"
	}
	t.Run("q exits 1", func(t *testing.T) {
		r := revSandbox(t)
		r.setUp("octo")
		failing(r)
		s := r.start("update")
		s.waitText("boom", 3*time.Second)
		s.keys("j", "enter")
		time.Sleep(300 * time.Millisecond)
		if s.finished.Load() {
			t.Fatal("the screen closed on j or enter")
		}
		if !strings.Contains(s.plain(), "boom") {
			t.Error("the error is gone")
		}
		s.keys("q")
		if code := s.wait(); code != 1 {
			t.Errorf("exit %d, want 1", code)
		}
	})
	t.Run("esc from home shows home", func(t *testing.T) {
		r := revSandbox(t)
		r.setUp("octo")
		failing(r)
		s := r.start()
		s.waitText("@octo", 2*time.Second)
		s.keys("enter")
		s.waitText("boom", 3*time.Second)
		s.keys("j", "enter")
		time.Sleep(300 * time.Millisecond)
		if s.finished.Load() {
			t.Fatal("the screen closed on j or enter")
		}
		boom := strings.LastIndex(s.plain(), "boom")
		s.keys("esc")
		time.Sleep(300 * time.Millisecond)
		if h := strings.LastIndex(s.plain(), "athome dev · personal · hb · @octo"); h < boom {
			t.Errorf("home is not shown after esc:\n%s", s.plain())
		}
		s.keys("q")
		s.wait()
	})
}

// A second update from home must not see the re-exec markers of the first.
func TestUpdateClearsReexecMarkers(t *testing.T) {
	revSandbox(t)
	t.Setenv("ATHOME_FROM_HOME", "1")
	t.Setenv("ATHOME_UPDATE_REEXEC", "1")
	stdinIsTTY = func() bool { return false }
	Main([]string{"update", "--yes"}, io.Discard, io.Discard)
	for _, k := range []string{"ATHOME_FROM_HOME", "ATHOME_UPDATE_REEXEC"} {
		if v := os.Getenv(k); v != "" {
			t.Errorf("%s = %q after the update", k, v)
		}
	}
}

// An inventory that cannot be read reaches the machines screen as an error.
func TestMachinesInfoShowsAnUnreadableInventory(t *testing.T) {
	r := revSandbox(t)
	os.MkdirAll(filepath.Dir(machines.Path(r.home)), 0o755)
	os.WriteFile(machines.Path(r.home), []byte("[[[ not toml"), 0o644)
	if info := machinesInfo(r.home); info.Err == "" || len(info.Rows) != 0 {
		t.Errorf("info = %+v, want an Err", info)
	}
}
