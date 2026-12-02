package status

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/morrieinmaas/athome/internal/files"
)

var runFolder = regexp.MustCompile(`^(\d{8}T\d{6}Z)(?:-(\d+))?$`)

// FilesLines is what `athome status` prints about the files run: the reports of
// the last sync or migrate run, then `backed up your edit: <path>` for every
// file in the newest backup folder.
func FilesLines(home string) []string {
	st, _ := files.LoadState(home)
	lines := append([]string(nil), st.Reports...)
	base := filepath.Join(home, ".local", "state", "athome", "backup")
	newest := newestRun(base)
	if newest == "" {
		return lines
	}
	filepath.WalkDir(filepath.Join(base, newest), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(filepath.Join(base, newest), p)
			lines = append(lines, "backed up your edit: "+rel)
		}
		return nil
	})
	return lines
}

// newestRun is the latest run folder under base by timestamp, then by its
// numeric -N suffix; other names (a manual folder) never count.
func newestRun(base string) string {
	dirs, _ := filepath.Glob(filepath.Join(base, "*"))
	key := func(name string) (string, int) {
		m := runFolder.FindStringSubmatch(name)
		if m == nil {
			return "", -1
		}
		n, _ := strconv.Atoi(m[2])
		return m[1], n
	}
	newest, nTS, nSuffix := "", "", -1
	for _, d := range dirs {
		name := filepath.Base(d)
		ts, n := key(name)
		if n < 0 {
			continue
		}
		if ts > nTS || ts == nTS && n > nSuffix {
			newest, nTS, nSuffix = name, ts, n
		}
	}
	return newest
}
