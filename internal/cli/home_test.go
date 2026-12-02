package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/run"
	"github.com/morrieinmaas/athome/internal/run/runtest"
	"github.com/morrieinmaas/athome/internal/tui"
)

// homeStub makes runHome pick choice and records what it was shown.
func homeStub(choice string, info *tui.HomeInfo) {
	runHome = func(_ context.Context, _ io.Reader, _ io.Writer, i tui.HomeInfo, _ tui.MachinesInfo) (tui.HomeResult, error) {
		if info != nil {
			*info = i
		}
		return tui.HomeResult{Choice: choice}, nil
	}
}

func TestHomeRouting(t *testing.T) {
	for _, c := range []struct {
		choice   string
		wantCode int
		wantForm bool
	}{{"quit", 0, false}, {"init", 130, true}} {
		t.Run(c.choice, func(t *testing.T) {
			home, shown := tuiSandbox(t)
			chez := filepath.Join(home, ".config", "chezmoi")
			os.MkdirAll(chez, 0o755)
			os.WriteFile(filepath.Join(chez, "chezmoi.toml"), []byte("[data]\n  machineType = \"work\"\n  hostname = \"hb\"\n  githubHandle = \"octo\"\n"), 0o644)
			var info tui.HomeInfo
			homeStub(c.choice, &info)
			code, out, _ := run2()
			if code != c.wantCode || (len(*shown) > 0) != c.wantForm {
				t.Errorf("exit %d screens %v", code, *shown)
			}
			if out != "" && strings.Contains(out, "Usage") {
				t.Error("a terminal must get the home screen, not usage")
			}
			if !info.SetUp || info.MachineType != "work" || info.Hostname != "hb" || info.Handle != "octo" || info.Version != "dev" {
				t.Errorf("info = %+v", info)
			}
		})
	}
}

func TestNoArgsWithoutTerminalPrintsUsage(t *testing.T) {
	_, _ = tuiSandbox(t)
	stdoutIsTTY = func() bool { return false }
	runHome = func(context.Context, io.Reader, io.Writer, tui.HomeInfo, tui.MachinesInfo) (tui.HomeResult, error) {
		t.Error("home screen must not run without a terminal")
		return tui.HomeResult{Choice: "quit"}, nil
	}
	if code, out, _ := run2(); code != 0 || !strings.Contains(out, "Usage: athome") {
		t.Errorf("exit %d out %q", code, out)
	}
}

func TestHomeNotSetUp(t *testing.T) {
	_, _ = tuiSandbox(t)
	t.Chdir(t.TempDir())
	var info tui.HomeInfo
	homeStub("quit", &info)
	run2()
	if info.SetUp {
		t.Errorf("info = %+v, want not set up", info)
	}
}

func TestHomeUpdateRunsAthomeUpdate(t *testing.T) {
	home, shown := tuiSandbox(t)
	repo, err := findRepoRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	f := runtest.NewFake()
	newRunner = func() run.Runner { return f }
	homeStub("update", nil)
	code, _, stderr := run2()
	if len(*shown) > 0 {
		t.Errorf("update must not open the init form or progress: %v", *shown)
	}
	if code != 1 || !strings.Contains(stderr, "athome update: no release tag (vX.Y.Z) found in the repo") {
		t.Errorf("exit %d stderr %q, want the no-release-tag error of the update path", code, stderr)
	}
	if !hasCall(f, "git", "-C", repo, "fetch", "--quiet", "--tags", "--force", "origin") {
		t.Errorf("update did not fetch tags: %v", f.Calls())
	}
}
