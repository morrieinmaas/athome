package files_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/morrieinmaas/athome/internal/files"
)

// The include line of each target (spec, "Include lines").
var includeLine = map[string]string{
	".zshrc":                   `[[ -f "$HOME/.zsh/athome.zsh" ]] && source "$HOME/.zsh/athome.zsh"`,
	".zshenv":                  `[[ -f "$HOME/.zsh/athome-env.zsh" ]] && source "$HOME/.zsh/athome-env.zsh"`,
	".ssh/config":              "Include athome/*.conf",
	".config/git/config":       "[include]\n\tpath = athome.gitconfig",
	".config/tmux/tmux.conf":   "source-file -q ~/.config/tmux/athome.conf",
	".config/ghostty/config":   "config-file = ?athome",
	".config/canopy/user.conf": "source-file -q ~/.config/canopy/athome.conf",
}

// pair is the marker line plus the target's include line.
func pair(target string) string { return "# athome\n" + includeLine[target] + "\n" }

const clock = "2026-12-02T12:00:00Z"

type fx struct {
	t    *testing.T
	home string
}

// newFx is an isolated home: HOME, XDG_* and TMPDIR all point into temp dirs.
func newFx(t *testing.T) *fx {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(files.BackupDirEnv, "")
	return &fx{t: t, home: home}
}

func (f *fx) path(rel string) string { return filepath.Join(f.home, rel) }

func (f *fx) write(rel, content string) { f.writeMode(rel, content, 0o644) }

func (f *fx) writeMode(rel, content string, mode os.FileMode) {
	f.t.Helper()
	p := f.path(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fx) read(rel string) string {
	f.t.Helper()
	b, err := os.ReadFile(f.path(rel))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func (f *fx) exists(rel string) bool { _, err := os.Lstat(f.path(rel)); return err == nil }

func (f *fx) mode(rel string) os.FileMode {
	f.t.Helper()
	fi, err := os.Stat(f.path(rel))
	if err != nil {
		f.t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func (f *fx) setState(js string) { f.write(".local/state/athome/files/state.json", js) }

func (f *fx) state() files.State {
	f.t.Helper()
	st, err := files.LoadState(f.home)
	if err != nil {
		f.t.Fatalf("LoadState: %v", err)
	}
	return st
}

func fixedClock() func() time.Time {
	ts, err := time.Parse(time.RFC3339, clock)
	if err != nil {
		panic(err)
	}
	return func() time.Time { return ts }
}

func (f *fx) env(opts ...func(*files.Env)) files.Env {
	e := files.Env{Home: f.home, Now: fixedClock(), Stdout: &bytes.Buffer{}}
	for _, o := range opts {
		o(&e)
	}
	return e
}

// sync runs one non-interactive sync and fails the test on error.
func (f *fx) sync(opts ...func(*files.Env)) {
	f.t.Helper()
	if err := files.Sync(context.Background(), f.env(opts...)); err != nil {
		f.t.Fatalf("Sync: %v", err)
	}
}

// answers makes the run interactive with the given stdin; the prompts land in out.
func answers(in string, out *bytes.Buffer) func(*files.Env) {
	return func(e *files.Env) {
		e.Interactive = true
		e.Stdin = strings.NewReader(in)
		e.Stdout = out
	}
}

func (f *fx) assertFile(rel, want string) {
	f.t.Helper()
	if got := f.read(rel); got != want {
		f.t.Errorf("%s =\n%q\nwant\n%q", rel, got, want)
	}
}

func hasReport(st files.State, want string) bool {
	for _, r := range st.Reports {
		if r == want {
			return true
		}
	}
	return false
}

// ---- repo and legacy bodies ------------------------------------------------

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".chezmoiroot")); err == nil {
			return dir
		}
		if parent := filepath.Dir(dir); parent != dir {
			dir = parent
			continue
		}
		t.Fatal("no .chezmoiroot above the test directory")
	}
}

// need returns the path of a tool, or skips; with CI set a missing tool fails.
func need(t *testing.T, tool string) string {
	t.Helper()
	p, err := exec.LookPath(tool)
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("%s is required in CI", tool)
		}
		t.Skipf("%s not installed", tool)
	}
	return p
}

var machineData = map[string]string{
	"personal": "[data]\n  machineType = \"personal\"\n",
	"work":     "[data]\n  machineType = \"work\"\n",
	"remote":   "[data]\n  machineType = \"remote\"\n  machineName = \"box\"\n  scope = \"work/x\"\n",
}

// render runs a chezmoi template for a machine type, in an isolated HOME.
func render(t *testing.T, machine, tmplPath string) string {
	t.Helper()
	chezmoi := need(t, "chezmoi")
	root := repoRoot(t)
	cfg := filepath.Join(t.TempDir(), "chezmoi.toml")
	if err := os.WriteFile(cfg, []byte(machineData[machine]), 0o644); err != nil {
		t.Fatal(err)
	}
	in, err := os.ReadFile(tmplPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(chezmoi, "--source", filepath.Join(root, "home"), "--config", cfg, "execute-template")
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	cmd.Stdin = bytes.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("chezmoi execute-template %s: %v", tmplPath, err)
	}
	return string(out)
}

func legacyDir(t *testing.T, kind string) string {
	return filepath.Join(repoRoot(t), "home", ".chezmoitemplates", "legacy", kind)
}

func versions(t *testing.T, kind string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(legacyDir(t, kind), "v*"))
	if err != nil || len(m) == 0 {
		t.Fatalf("no legacy %s versions: %v", kind, err)
	}
	return m
}

// installLegacy puts every old body where chezmoi renders them for the sync:
// ~/.config/athome/files/legacy/{zshrc,ssh}/v<N>.
func (f *fx) installLegacy(machine string) {
	f.t.Helper()
	for _, v := range versions(f.t, "zshrc") {
		b, err := os.ReadFile(v)
		if err != nil {
			f.t.Fatal(err)
		}
		f.write(".config/athome/files/legacy/zshrc/"+filepath.Base(v), string(b))
	}
	for _, v := range versions(f.t, "ssh-config") {
		f.write(".config/athome/files/legacy/ssh/"+filepath.Base(v), render(f.t, machine, v))
	}
}

func oldZsh(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(legacyDir(t, "zshrc"), "v6"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func oldSSH(t *testing.T, machine string) string {
	t.Helper()
	return render(t, machine, filepath.Join(legacyDir(t, "ssh-config"), "v6"))
}

// awsWanted is the fragment athome ships at ~/.config/athome/files/aws/config.
const awsWanted = `[default]
region = eu-west-1
output = json

[profile work]
region = eu-west-1
output = json

[profile personal]
region = eu-west-1
output = json

[profile sidebiz]
region = eu-west-1
output = json
`

const awsFragment = ".config/athome/files/aws/config"

func awsSection(name string) string {
	return "\n[" + name + "]\nregion = eu-west-1\noutput = json\n"
}
