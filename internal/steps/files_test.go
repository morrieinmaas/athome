package steps_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
	"github.com/morrieinmaas/athome/internal/run"
	"github.com/morrieinmaas/athome/internal/steps"
)

const zshenvPair = "# athome\n[[ -f \"$HOME/.zsh/athome-env.zsh\" ]] && source \"$HOME/.zsh/athome-env.zsh\"\n"

func stepNamed(t *testing.T, list []steps.Step, name string) steps.Step {
	t.Helper()
	for _, s := range list {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no step %q in %v", name, names(list))
	return steps.Step{}
}

// filesFx is a fixture with a private backup folder (the one Setup would export).
func filesFx(t *testing.T) (*fixture, string) {
	t.Helper()
	fx := newFixture(t)
	bk := filepath.Join(t.TempDir(), "backup")
	t.Setenv(files.BackupDirEnv, bk)
	return fx, bk
}

// lastRender stubs `chezmoi state dump` with the given files as what chezmoi last wrote.
func (fx *fixture) lastRender(rel map[string]string) {
	fx.T.Helper()
	entries := map[string]any{}
	for r, content := range rel {
		entries[fx.Path(r)] = map[string]any{"type": "file", "mode": 420, "contentsSHA256": fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}
	}
	js, err := json.Marshal(map[string]any{"entryState": entries})
	if err != nil {
		fx.T.Fatal(err)
	}
	fx.Fake.On("chezmoi", "state", "dump", "--format=json", "--source="+filepath.Join(fx.Repo, "home")).Return(run.Result{Stdout: string(js)})
}

func (fx *fixture) chezmoiStatus(out string) {
	fx.Fake.On("chezmoi", "status", "--exclude=scripts", "--source="+filepath.Join(fx.Repo, "home")).Return(run.Result{Stdout: out})
}

func (fx *fixture) put(rel, content string) { writeFile(fx.T, fx.Path(rel), content, 0o644) }

func (fx *fixture) apply(name string) {
	fx.T.Helper()
	s := stepNamed(fx.T, steps.All(), name)
	if err := s.Apply(context.Background(), fx.Env); err != nil {
		fx.T.Fatalf("%s: %v", name, err)
	}
}

func (fx *fixture) mustHave(rel, want string) {
	fx.T.Helper()
	if got := readFile(fx.T, fx.Path(rel)); got != want {
		fx.T.Errorf("%s = %q, want %q", rel, got, want)
	}
}

func (fx *fixture) mustBeGone(rel string) {
	fx.T.Helper()
	if _, err := os.Lstat(fx.Path(rel)); err == nil {
		fx.T.Errorf("%s is still there", rel)
	}
}

func (fx *fixture) reports() []string {
	fx.T.Helper()
	st, err := files.LoadState(fx.Home)
	if err != nil {
		fx.T.Fatal(err)
	}
	return st.Reports
}

func TestMigrateIncludeStub(t *testing.T) {
	fx, bk := filesFx(t)
	old := "export OLD=1\n"
	fx.put(".zshenv", old)
	fx.lastRender(map[string]string{".zshenv": old})
	fx.chezmoiStatus("")
	if done, _ := stepNamed(t, steps.All(), "files-migrate").Check(context.Background(), fx.Env); done {
		t.Fatal("files-migrate reports done with an old body waiting")
	}
	fx.apply("files-migrate")
	fx.mustHave(".zshenv", zshenvPair)
	if got := readFile(t, filepath.Join(bk, ".zshenv")); got != old {
		t.Errorf("backup of .zshenv = %q, want the old body", got)
	}
}

func TestMigrateIncludeEdited(t *testing.T) {
	fx, _ := filesFx(t)
	fx.put(".zshenv", "export MINE=1\n")
	fx.lastRender(map[string]string{".zshenv": "export OLD=1\n"})
	fx.chezmoiStatus("")
	fx.apply("files-migrate")
	fx.mustHave(".zshenv", "export MINE=1\n")
	fx.apply("files-sync")
	fx.mustHave(".zshenv", zshenvPair+"export MINE=1\n")
}

func TestMigrateDropIn(t *testing.T) {
	fx, bk := filesFx(t)
	old := "[tools]\nnode = \"latest\"\n"
	fx.put(".config/mise/config.toml", old)
	fx.lastRender(map[string]string{".config/mise/config.toml": old})
	fx.chezmoiStatus("")
	fx.apply("files-migrate")
	fx.mustBeGone(".config/mise/config.toml")
	if got := readFile(t, filepath.Join(bk, ".config", "mise", "config.toml")); got != old {
		t.Errorf("backup of mise config.toml = %q", got)
	}
}

func TestMigrateDropInEdited(t *testing.T) {
	fx, _ := filesFx(t)
	fx.put(".config/mise/config.toml", "[tools]\nmine = \"1\"\n")
	fx.lastRender(map[string]string{".config/mise/config.toml": "[tools]\nnode = \"latest\"\n"})
	fx.chezmoiStatus("")
	fx.apply("files-migrate")
	fx.mustHave(".config/mise/config.toml", "[tools]\nmine = \"1\"\n")
	want := ".config/mise/config.toml overrides athome's drop-in"
	for _, r := range fx.reports() {
		if r == want {
			return
		}
	}
	t.Errorf("reports = %q, want %q", fx.reports(), want)
}

func TestMigrateNvimMarker(t *testing.T) {
	tree := map[string]string{".config/nvim/init.lua": "-- init\n", ".config/nvim/lua/a.lua": "return 1\n"}

	fx, _ := filesFx(t)
	for rel, c := range tree {
		fx.put(rel, c)
	}
	fx.lastRender(tree)
	fx.chezmoiStatus("")
	fx.apply("files-migrate")
	if _, err := os.Stat(fx.Path(".config/nvim/.athome")); err != nil {
		t.Errorf("no .athome marker on an untouched tree: %v", err)
	}

	ed, _ := filesFx(t)
	for rel, c := range tree {
		ed.put(rel, c)
	}
	ed.put(".config/nvim/lua/a.lua", "return 2 -- mine\n")
	ed.lastRender(tree)
	ed.chezmoiStatus("")
	ed.apply("files-migrate")
	ed.mustBeGone(".config/nvim/.athome")
}

func snap(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, d := range dirs {
		filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				b, _ := os.ReadFile(p)
				out[p] = string(b)
			}
			return nil
		})
	}
	return out
}

func TestMigrateTwice(t *testing.T) {
	fx, bk := filesFx(t)
	old := "export OLD=1\n"
	fx.put(".zshenv", old)
	fx.put(".config/mise/config.toml", "[tools]\n")
	fx.lastRender(map[string]string{".zshenv": old, ".config/mise/config.toml": "[tools]\n"})
	fx.chezmoiStatus("")
	fx.apply("files-migrate")
	first := snap(t, fx.Home, bk)
	if len(first) == 0 {
		t.Fatal("nothing on disk")
	}
	fx.apply("files-migrate")
	if second := snap(t, fx.Home, bk); !reflect.DeepEqual(first, second) {
		t.Errorf("a second migrate changed the disk:\n%v\n%v", first, second)
	}
}

func TestSafetyNetEdited(t *testing.T) {
	fx, bk := filesFx(t)
	fx.put(".config/starship.toml", "# mine\n")
	fx.lastRender(map[string]string{".config/starship.toml": "# athome\n"})
	fx.chezmoiStatus("MM .config/starship.toml\n")
	fx.apply("files-migrate")
	fx.mustBeGone(".config/starship.toml")
	if got := readFile(t, filepath.Join(bk, ".config", "starship.toml")); got != "# mine\n" {
		t.Errorf("backup = %q", got)
	}
}

func TestSafetyNetNeverWritten(t *testing.T) {
	never, bk := filesFx(t)
	never.put(".config/tmux/battery.sh", "# mine\n")
	never.lastRender(map[string]string{})
	never.chezmoiStatus(" M .config/tmux/battery.sh\n")
	never.apply("files-migrate")
	never.mustBeGone(".config/tmux/battery.sh")
	if got := readFile(t, filepath.Join(bk, ".config", "tmux", "battery.sh")); got != "# mine\n" {
		t.Errorf("backup = %q", got)
	}

	known, _ := filesFx(t)
	known.put(".config/tmux/battery.sh", "# athome v2\n")
	known.lastRender(map[string]string{".config/tmux/battery.sh": "# athome v1\n"})
	known.chezmoiStatus(" M .config/tmux/battery.sh\n")
	known.apply("files-migrate")
	known.mustHave(".config/tmux/battery.sh", "# athome v2\n")
}

func TestSafetyNetCreateOnce(t *testing.T) {
	fx, _ := filesFx(t)
	writeFile(t, filepath.Join(fx.Repo, "home", "dot_config", "slk", "create_config.toml.tmpl"), "theme = \"x\"\n", 0o644)
	fx.put(".config/slk/config.toml", "theme = \"mine\"\n")
	fx.lastRender(map[string]string{".config/slk/config.toml": "theme = \"x\"\n"})
	fx.chezmoiStatus("MM .config/slk/config.toml\n")
	fx.apply("files-migrate")
	fx.mustHave(".config/slk/config.toml", "theme = \"mine\"\n")
}

func around(t *testing.T, list []steps.Step, mid, before, after string) {
	t.Helper()
	got := names(list)
	for i, n := range got {
		if n != mid {
			continue
		}
		if i == 0 || i+1 >= len(got) || got[i-1] != before || got[i+1] != after {
			t.Errorf("around %s: %v, want %s before and %s after", mid, got, before, after)
		}
		return
	}
	t.Errorf("no step %q in %v", mid, got)
}

func TestMigrateBeforeApply(t *testing.T) {
	around(t, steps.All(), "chezmoi-apply", "files-migrate", "files-sync")
	around(t, steps.Update(), "apply", "files-migrate", "files-sync")
}

func TestApplyIsFilesDriven(t *testing.T) {
	apply := func(list []steps.Step, name string, fx *fixture) {
		t.Helper()
		if err := stepNamed(t, list, name).Apply(context.Background(), fx.Env); err != nil {
			t.Fatal(err)
		}
		for _, c := range fx.Fake.Calls() {
			if c.Name == "chezmoi" && len(c.Args) > 0 && (c.Args[0] == "apply" || c.Args[0] == "init") {
				for _, e := range c.Env {
					if e == "ATHOME_FILES_DRIVEN=1" {
						return
					}
				}
				t.Errorf("%s ran chezmoi %v without ATHOME_FILES_DRIVEN=1 (env %v)", name, c.Args, c.Env)
				return
			}
		}
		t.Errorf("%s ran no chezmoi apply", name)
	}
	apply(steps.All(), "chezmoi-apply", newFixture(t))
	apply(steps.Update(), "apply", newFixture(t))
}

func TestSetupExportsBackupDir(t *testing.T) {
	fx := newFixture(t)
	t.Setenv(files.BackupDirEnv, "")
	if err := steps.Setup(context.Background(), fx.Env); err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv(files.BackupDirEnv)
	if dir == "" || !strings.HasPrefix(dir, fx.Path(".local", "state", "athome", "backup")+string(filepath.Separator)) {
		t.Fatalf("%s = %q, want a folder under ~/.local/state/athome/backup", files.BackupDirEnv, dir)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Errorf("backup folder %q was made before anything moved", dir)
	}
}

// Criterion 23: with nothing to change both steps are skipped.
func TestFilesStepsSkip(t *testing.T) {
	fx, _ := filesFx(t)
	fx.lastRender(map[string]string{})
	fx.chezmoiStatus("")
	fx.apply("files-sync") // converge: every include is in place
	list := []steps.Step{stepNamed(t, steps.All(), "files-migrate"), stepNamed(t, steps.All(), "files-sync")}
	rep, err := steps.Execute(context.Background(), fx.Env, list)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Applied) != 0 || !reflect.DeepEqual(rep.Skipped, []string{"files-migrate", "files-sync"}) {
		t.Errorf("report = %+v, want both skipped", rep)
	}
}

func TestMigrateFailsWhenChezmoiStatusFails(t *testing.T) {
	fx, _ := filesFx(t)
	fx.lastRender(map[string]string{})
	fx.Fake.On("chezmoi", "status", "--exclude=scripts", "--source="+filepath.Join(fx.Repo, "home")).Return(run.Result{Code: 1, Stderr: "boom"})
	s := stepNamed(t, steps.Update(), "files-migrate")
	if err := s.Apply(context.Background(), fx.Env); err == nil || !strings.Contains(err.Error(), "status") {
		t.Errorf("err = %v, want the failing chezmoi status", err)
	}
}

// In the init list the same failure is a baseline warning and a follow-up line.
func TestInitFilesStepFailureIsAWarning(t *testing.T) {
	fx, _ := filesFx(t)
	fx.lastRender(map[string]string{})
	fx.Fake.On("chezmoi", "status", "--exclude=scripts", "--source="+filepath.Join(fx.Repo, "home")).Return(run.Result{Code: 1, Stderr: "boom"})
	_, err := steps.Execute(context.Background(), fx.Env, []steps.Step{stepNamed(t, steps.All(), "files-migrate")})
	if err != nil || fx.Env.Warnings != 1 {
		t.Errorf("err %v warnings %d, want one warning and no error", err, fx.Env.Warnings)
	}
	var regenerated bool
	for _, a := range fx.calls("chezmoi") {
		regenerated = regenerated || a[0] == "init"
	}
	if !regenerated {
		t.Error("the config was not regenerated before the status was read")
	}
}

func TestMigrateNvimIgnoresFilesChezmoiNeverWrote(t *testing.T) {
	fx, _ := filesFx(t)
	fx.put(".config/nvim/init.lua", "-- init\n")
	fx.put(".config/nvim/.DS_Store", "junk")
	fx.put(".config/nvim/nvim-pack-lock.json", "{}")
	fx.lastRender(map[string]string{".config/nvim/init.lua": "-- init\n"})
	fx.chezmoiStatus("")
	fx.apply("files-migrate")
	if _, err := os.Stat(fx.Path(".config/nvim/.athome")); err != nil {
		t.Errorf("an extra file made the tree foreign: %v", err)
	}
}

// chezmoi having applied nothing means nothing to migrate, and `chezmoi status`
// is never asked for the seeding; an empty source-path, or a failing chezmoi, fails the call.
func TestFilesMigrateInputOfAFreshChezmoi(t *testing.T) {
	fx := newFixture(t)
	src := filepath.Join(fx.Home, "no-such-source")
	fx.Fake.On("chezmoi", "source-path").Return(run.Result{Stdout: src + "\n"})
	fx.Fake.On("chezmoi", "state", "dump", "--format=json", "--source="+src).Return(run.Result{Stdout: "{}"})
	in, err := steps.FilesMigrateInput(context.Background(), fx.Fake, fx.Home)
	if err != nil || len(in.LastRender) != 0 {
		t.Errorf("FilesMigrateInput = %v, %v; want an empty input", in, err)
	}
	if fx.called("chezmoi", "status") {
		t.Errorf("chezmoi status was asked; the seeding does not use it:\n%s", fx.dump())
	}
	for name, res := range map[string]run.Result{"empty": {Stdout: "\n"}, "failing": {Code: 1, Stderr: "boom"}} {
		bad := newFixture(t)
		bad.Fake.On("chezmoi", "source-path").Return(res)
		if _, err := steps.FilesMigrateInput(context.Background(), bad.Fake, bad.Home); err == nil {
			t.Errorf("a %s chezmoi source-path did not fail", name)
		}
	}
}
