package status_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/morrieinmaas/athome/internal/status"
)

func TestStatusFiles(t *testing.T) {
	home := t.TempDir()
	put := func(rel, content string) {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reports := []string{
		"include removed: .zshrc",
		".config/mise/config.toml overrides athome's drop-in",
		"nvim: your own config, athome's not installed",
		"ghostty: font-size in config is overridden by athome; move it to ~/.config/ghostty/local",
		"files state was unreadable and was reset",
	}
	js := `{"version": 1, "targets": {}, "reports": [`
	for i, r := range reports {
		if i > 0 {
			js += ", "
		}
		js += `"` + r + `"`
	}
	put(".local/state/athome/files/state.json", js+"]}")
	put(".local/state/athome/backup/20261201T000000Z/.config/older.toml", "old")
	put(".local/state/athome/backup/20261202T120000Z/.config/starship.toml", "mine")

	want := append(append([]string{}, reports...), "backed up your edit: .config/starship.toml")
	if got := status.FilesLines(home); !reflect.DeepEqual(got, want) {
		t.Errorf("FilesLines =\n%q\nwant\n%q", got, want)
	}
}
