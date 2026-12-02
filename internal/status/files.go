package status

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/morrieinmaas/athome/internal/files"
)

// FilesLines is what `athome status` prints about the files run: the reports of
// the last sync or migrate run, then `backed up your edit: <path>` for every
// file in the newest backup folder.
func FilesLines(home string) []string {
	st, _ := files.LoadState(home)
	lines := append([]string(nil), st.Reports...)
	base := filepath.Join(home, ".local", "state", "athome", "backup")
	dirs, _ := filepath.Glob(filepath.Join(base, "*"))
	if len(dirs) == 0 {
		return lines
	}
	sort.Strings(dirs)
	newest := dirs[len(dirs)-1]
	filepath.WalkDir(newest, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(newest, p)
			lines = append(lines, "backed up your edit: "+rel)
		}
		return nil
	})
	return lines
}
