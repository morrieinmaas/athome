package atomicfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/morrieinmaas/athome/internal/atomicfile"
)

func TestWriteModesAndNoLeftovers(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d", "f")
	if err := atomicfile.Write(p, []byte("x"), 0o640, 0o700); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	di, _ := os.Stat(filepath.Dir(p))
	if fi.Mode().Perm() != 0o640 || di.Mode().Perm() != 0o700 {
		t.Errorf("modes %v %v", fi.Mode().Perm(), di.Mode().Perm())
	}
	if m, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".tmp-*")); len(m) != 0 {
		t.Errorf("temp files left: %v", m)
	}
}
