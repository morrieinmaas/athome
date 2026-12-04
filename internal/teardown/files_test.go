package teardown_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/morrieinmaas/athome/internal/files"
	"github.com/morrieinmaas/athome/internal/run"
)

const (
	hook       = `[[ -f "$HOME/.zsh/athome.zsh" ]] && source "$HOME/.zsh/athome.zsh"`
	zshPair    = "# athome\n" + hook + "\n"
	credential = "[credential \"https://github.com\"]\n\thelper = !gh auth git-credential\n"
)

// isolate points HOME, XDG_* and the backup env at the rig's temp home.
func (r *rig) isolate(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", r.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(r.home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(r.home, ".local", "state"))
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(files.BackupDirEnv, "")
}

func (r *rig) put(t *testing.T, rel, content string) {
	t.Helper()
	p := filepath.Join(r.home, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) get(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.home, rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

func (r *rig) sync(t *testing.T) {
	t.Helper()
	ts := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	env := files.Env{Home: r.home, Now: func() time.Time { return ts }, Stdout: &r.out}
	if err := files.Sync(context.Background(), env); err != nil {
		t.Fatalf("Sync: %v", err)
	}
}

func (r *rig) teardown(t *testing.T) {
	t.Helper()
	r.fake.Have("chezmoi")
	if code := r.run("linux", "", "--dotfiles", "--execute", "--yes"); code != 0 {
		t.Fatalf("teardown exit %d\n%s%s", code, r.out.String(), r.err.String())
	}
}

// backedUp finds rel in any backup folder of the run.
func (r *rig) backedUp(t *testing.T, rel string) (string, bool) {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(r.home, ".local", "state", "athome", "backup", "*", rel))
	if len(m) == 0 {
		return "", false
	}
	b, err := os.ReadFile(m[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(b), true
}

func TestTeardownMarkedOnly(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	r.put(t, ".zshrc", "x\n")
	r.sync(t)
	r.teardown(t)
	if got := r.get(t, ".zshrc"); got != "x\n" {
		t.Errorf(".zshrc = %q, want %q", got, "x\n")
	}
}

func TestTeardownCreatedStub(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	r.sync(t)
	if got := r.get(t, ".zshrc"); got != zshPair {
		t.Fatalf("sync left %q in .zshrc", got)
	}
	r.teardown(t)
	if exists(filepath.Join(r.home, ".zshrc")) {
		t.Error(".zshrc, a created stub, is still there")
	}
	if got, ok := r.backedUp(t, ".zshrc"); !ok || got != zshPair {
		t.Errorf("backup of .zshrc = %q (found %v), want the stub", got, ok)
	}
}

func TestTeardownGitconfig(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	r.put(t, ".gitconfig", credential)
	r.sync(t)
	r.teardown(t)
	if got := r.get(t, ".gitconfig"); got != credential {
		t.Errorf(".gitconfig = %q, want the input back", got)
	}

	u := newRig(t)
	u.isolate(t)
	u.put(t, ".gitconfig", credential)
	u.sync(t)
	edited := strings.Replace(u.get(t, ".gitconfig"), "[user]\n", "[user]\n\temail = a@b\n", 1)
	u.put(t, ".gitconfig", edited)
	u.teardown(t)
	if got, want := u.get(t, ".gitconfig"), credential+"\n[user]\n\temail = a@b\n"; got != want {
		t.Errorf(".gitconfig = %q, want %q", got, want)
	}
}

func TestTeardownAWS(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	const wanted = "[default]\nregion = eu-west-1\noutput = json\n\n[profile work]\nregion = eu-west-1\noutput = json\n\n" +
		"[profile personal]\nregion = eu-west-1\noutput = json\n\n[profile sidebiz]\nregion = eu-west-1\noutput = json\n"
	r.put(t, ".config/athome/files/aws/config", wanted)
	const in = "[default]\nregion = eu-west-1\noutput = json\n"
	r.put(t, ".aws/config", in)
	r.sync(t)
	if r.get(t, ".aws/config") == in {
		t.Fatal("sync added nothing to the aws config, so teardown has nothing to undo")
	}
	r.teardown(t)
	if got := r.get(t, ".aws/config"); got != in {
		t.Errorf(".aws/config = %q, want %q", got, in)
	}
}

func TestTeardownOwned(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	owned := r.touch(t, ".zsh/athome.zsh")
	r.fake.On("chezmoi", "managed", "--path-style=absolute", "--include=files").Return(run.Result{Stdout: owned + "\n"})
	r.teardown(t)
	if exists(owned) {
		t.Error("~/.zsh/athome.zsh was not moved away")
	}
	if got, ok := r.backedUp(t, ".zsh/athome.zsh"); !ok || got != "x" {
		t.Errorf("backup of .zsh/athome.zsh = %q (found %v)", got, ok)
	}
}

// Every config path that is gone after the teardown sits under a backup folder.
func TestNoPlainDeleteOfConfig(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	managed := []string{".zsh/athome.zsh", ".config/starship.toml", ".config/tmux/athome.conf",
		".config/git/hooks/pre-commit", ".gitconfig-work", ".ssh/athome/base.conf", ".config/mise/conf.d/athome.toml"}
	var abs []string
	for _, rel := range managed {
		abs = append(abs, r.touch(t, rel))
	}
	r.put(t, ".zshrc", "x\n")
	r.sync(t)
	r.fake.On("chezmoi", "managed", "--path-style=absolute", "--include=files").Return(run.Result{Stdout: strings.Join(abs, "\n") + "\n"})

	before := snapshot(t, r.home)
	r.teardown(t)
	after := snapshot(t, r.home)
	for rel := range before {
		if _, ok := after[rel]; ok || exempt(rel) {
			continue
		}
		if _, ok := r.backedUp(t, rel); !ok {
			t.Errorf("%s was deleted, not moved to backup", rel)
		}
	}
	if len(before) == 0 {
		t.Fatal("empty snapshot")
	}
}

// exempt: athome's own state and the generated chezmoi config may be deleted plainly.
func exempt(rel string) bool {
	for _, p := range []string{".config/chezmoi/", ".cache/chezmoi/", ".local/state/athome/"} {
		if strings.HasPrefix(rel, p) {
			return true
		}
	}
	return false
}

func snapshot(t *testing.T, home string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	err := filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(home, p)
		out[rel] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTeardownLegacyHook(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	r.put(t, ".zshrc", "source ~/.zsh/athome.zsh\nx=1\n")
	r.sync(t)
	if got := r.get(t, ".zshrc"); got != hook+"\nx=1\n" {
		t.Fatalf("sync left %q, want the hook guarded", got)
	}
	r.teardown(t)
	if got := r.get(t, ".zshrc"); got != "x=1\n" {
		t.Errorf(".zshrc = %q, want the legacy hook line gone", got)
	}
}

func TestTeardownKeepsGitHeaderWithOtherKeys(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	r.put(t, ".gitconfig", "[user]\n\tname = a\n\n# athome\n[includeIf \"gitdir:~/work/\"]\n\tpath = ~/.gitconfig-work\n\tmine = 1\n")
	r.teardown(t)
	want := "[user]\n\tname = a\n\n[includeIf \"gitdir:~/work/\"]\n\tmine = 1\n"
	if got := r.get(t, ".gitconfig"); got != want {
		t.Errorf(".gitconfig = %q, want %q", got, want)
	}
}

func TestTeardownGitBlockNotExactlyAthomes(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	r.put(t, ".gitconfig", "# athome\n[includeIf \"gitdir:~/work/\"]\n\tmine = 1\n\tpath = ~/.gitconfig-work\n")
	r.teardown(t)
	if got, want := r.get(t, ".gitconfig"), "[includeIf \"gitdir:~/work/\"]\n\tmine = 1\n"; got != want {
		t.Errorf(".gitconfig = %q, want %q", got, want)
	}
}

func TestTeardownAWSKeepsAUserSectionHeader(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	const wanted = "[default]\nregion = eu-west-1\noutput = json\n\n[profile work]\nregion = eu-west-1\noutput = json\n"
	r.put(t, ".config/athome/files/aws/config", wanted)
	const in = "[default]\nregion = eu-west-1\noutput = json\n\n[profile work]\n"
	r.put(t, ".aws/config", in)
	r.sync(t)
	if r.get(t, ".aws/config") == in {
		t.Fatal("sync filled nothing")
	}
	r.teardown(t)
	if got := r.get(t, ".aws/config"); got != in {
		t.Errorf(".aws/config = %q, want %q", got, in)
	}
}

// AC9: the state reset, the created stub and the managed files share one folder.
func TestTeardownUsesOneBackupFolder(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	r.sync(t) // creates stubs
	r.put(t, ".local/state/athome/files/state.json", "{")
	owned := r.touch(t, ".zsh/athome.zsh")
	r.fake.On("chezmoi", "managed", "--path-style=absolute", "--include=files").Return(run.Result{Stdout: owned + "\n"})
	r.teardown(t)
	dirs, _ := filepath.Glob(filepath.Join(r.home, ".local", "state", "athome", "backup", "*"))
	if len(dirs) != 1 {
		t.Fatalf("backup folders = %v, want one", dirs)
	}
	for _, rel := range []string{".local/state/athome/files/state.json", ".zsh/athome.zsh"} {
		if !exists(filepath.Join(dirs[0], rel)) {
			t.Errorf("%s is not in %s", rel, dirs[0])
		}
	}
}

func TestTeardownMerge(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	r.put(t, ".config/athome/files/starship/starship.toml", "add_newline = false\n")
	r.put(t, ".config/starship.toml", "theme = \"x\"\n")
	r.sync(t)
	if got := r.get(t, ".config/starship.toml"); !strings.Contains(got, "add_newline = false") {
		t.Fatalf("sync added nothing: %q", got)
	}
	r.teardown(t)
	if got := r.get(t, ".config/starship.toml"); got != "theme = \"x\"\n" {
		t.Errorf("starship.toml = %q, want the input back", got)
	}
}

// A file the sync made is moved to the run's backup folder by the real teardown.
func TestTeardownMergeCreatedFile(t *testing.T) {
	r := newRig(t)
	r.isolate(t)
	r.put(t, ".config/athome/files/starship/starship.toml", "add_newline = false\n")
	r.sync(t)
	if got := r.get(t, ".config/starship.toml"); got != "add_newline = false\n" {
		t.Fatalf("sync wrote %q", got)
	}
	r.teardown(t)
	if exists(filepath.Join(r.home, ".config/starship.toml")) {
		t.Error("starship.toml, which the sync made, is still there")
	}
	if got, ok := r.backedUp(t, ".config/starship.toml"); !ok || got != "add_newline = false\n" {
		t.Errorf("backup of starship.toml = %q (found %v)", got, ok)
	}
}
