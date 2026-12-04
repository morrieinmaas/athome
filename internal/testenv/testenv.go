// Package testenv keeps the user's own git configuration out of tests that
// run a real git, so a laptop run behaves like CI.
package testenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// IsolateGit gives the test an empty temp HOME and no system config, and drops
// every config git would take from the environment (GIT_CONFIG_COUNT and its
// KEY/VALUE pairs, GIT_CONFIG_PARAMETERS), so global hooks, signing and
// identity of the user never reach a fixture repo. HOME/.gitconfig stays
// readable for tests that write their own. It returns the temp HOME.
func IsolateGit(t testing.TB) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	unset(t, "GIT_CONFIG_GLOBAL", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT")
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "GIT_CONFIG_KEY_") || strings.HasPrefix(k, "GIT_CONFIG_VALUE_") {
			unset(t, k)
		}
	}
	return home
}

// unset removes names for the rest of the test; t.Setenv restores them after.
func unset(t testing.TB, names ...string) {
	for _, n := range names {
		t.Setenv(n, "")
		os.Unsetenv(n)
	}
}
