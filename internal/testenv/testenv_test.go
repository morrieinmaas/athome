package testenv_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/testenv"
)

func gitConfig(t *testing.T, key string) string {
	t.Helper()
	c := exec.Command("git", "config", "--get", key)
	c.Dir = t.TempDir() // not inside this repo, whose own config would answer
	out, _ := c.Output()
	return strings.TrimSpace(string(out))
}

func TestIsolateGitDropsConfigFromTheEnvironment(t *testing.T) {
	gitDir := t.TempDir()
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.hooksPath")
	t.Setenv("GIT_CONFIG_VALUE_0", gitDir)
	t.Setenv("GIT_CONFIG_PARAMETERS", "'user.name=leak'")
	if got := gitConfig(t, "core.hooksPath"); got != gitDir {
		t.Fatalf("setup: env config not seen by git: %q", got)
	}

	testenv.IsolateGit(t)

	for _, k := range []string{"core.hooksPath", "user.name"} {
		if got := gitConfig(t, k); got != "" {
			t.Errorf("%s = %q after IsolateGit, want unset", k, got)
		}
	}
}

func TestIsolateGitUsesAnEmptyHomeThatStaysReadable(t *testing.T) {
	home := testenv.IsolateGit(t)
	if os.Getenv("HOME") != home {
		t.Fatalf("HOME = %q, want %q", os.Getenv("HOME"), home)
	}
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := gitConfig(t, "user.name"); got != "fixture" {
		t.Errorf("user.name = %q, want the fixture's own ~/.gitconfig", got)
	}
}
