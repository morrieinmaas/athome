package files

import (
	"crypto/sha256"
	"fmt"
	"github.com/morrieinmaas/athome/internal/atomicfile"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// StatusLine is one line of `chezmoi status`: two difference columns and a path
// relative to $HOME.
type StatusLine struct{ XY, Path string }

// MigrateInput is what the step reads from chezmoi before apply.
type MigrateInput struct {
	LastRender map[string]string // path relative to $HOME -> sha256 of what chezmoi last wrote
	Status     []StatusLine
	CreateOnce map[string]bool // targets of create_ source files
}

// Include targets that older versions wrote whole, and the drop-in tools whose
// old athome-written file gives way to a conf.d drop-in.
var (
	stubTargets = []string{".zshenv", ".config/git/config", ".config/tmux/tmux.conf", ".config/ghostty/config", ".config/canopy/user.conf"}
	dropInFiles = []string{
		".config/mise/config.toml", ".config/jj/config.toml", ".config/direnv/direnvrc",
		".config/containers/containers.conf", ".config/grofe/config.toml", ".config/grofe/user.toml",
	}
)

const (
	nvimDir    = ".config/nvim"
	nvimMarker = ".config/nvim/.athome"
	reportNvim = "nvim: your own config, athome's not installed"
)

func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// Migrate does the pre-apply step: whole-file bodies that athome wrote and the
// user never touched make way for the new layout, and a user edit to an athome
// file is moved to backup before apply could overwrite it.
func Migrate(env Env, in MigrateInput) error {
	return withState(env.Home, env.now(), env.LockWait, sourceMigrate, nil, func(s *session) error {
		s.st.Migrated = true
		return (&migrator{session: s, in: in}).run()
	})
}

// MigrateSeed is the seeding part of Migrate alone, for `athome files sync` on an
// install that has not migrated. The rest of Migrate (the stubs, the drop-ins,
// the safety net) belongs just before a chezmoi apply, and no apply follows a
// manual sync, so it is left for the update's own files-migrate step.
func MigrateSeed(env Env, in MigrateInput) error {
	return withState(env.Home, env.now(), env.LockWait, sourceMigrate, nil, func(s *session) error {
		s.st.Migrated = true
		return (&migrator{session: s, in: in}).seedMerge()
	})
}

// MigratePending reports whether Migrate would move or write anything, or
// report something new. Nothing is written.
func MigratePending(env Env, in MigrateInput) (bool, error) {
	st, corrupt, err := readState(env.Home)
	if err != nil || corrupt {
		return corrupt, err
	}
	s := &session{home: env.Home, st: st.clone()}
	m := &migrator{session: s, in: in, dry: true}
	if err := m.run(); err != nil {
		return false, err
	}
	return !st.Migrated || m.did || !slices.Equal(s.reports, st.Sources[sourceMigrate]), nil
}

type migrator struct {
	*session
	in  MigrateInput
	dry bool
	did bool
}

func (m *migrator) run() error {
	steps := []func() error{m.stubs, m.dropIns, m.nvim, m.seedMerge, m.safetyNet}
	for _, f := range steps {
		if err := f(); err != nil {
			return err
		}
	}
	return nil
}

// untouched: path is a regular file that still holds what chezmoi last wrote.
func (m *migrator) untouched(rel string) (bool, error) {
	p := m.abs(rel)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false, err
	}
	want, ok := m.in.LastRender[rel]
	return ok && sum(b) == want, nil
}

func (m *migrator) move(rel string) error {
	m.did = true
	if m.dry {
		return nil
	}
	return m.moveAway(m.abs(rel))
}

func (m *migrator) stubs() error {
	for _, sp := range includeSpecs {
		if !slices.Contains(stubTargets, sp.rel) {
			continue
		}
		ok, err := m.untouched(sp.rel)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := m.move(sp.rel); err != nil {
			return err
		}
		if !m.dry {
			if err := atomicfile.Write(m.abs(sp.rel), []byte(render(sp.pair(""))), 0o644, 0o755); err != nil {
				return err
			}
		}
		m.st.Targets[sp.rel] = Target{Include: "added", Created: true}
	}
	return nil
}

func (m *migrator) dropIns() error {
	for _, rel := range dropInFiles {
		if _, err := os.Lstat(m.abs(rel)); err != nil {
			continue
		}
		ok, err := m.untouched(rel)
		if err != nil {
			return err
		}
		if ok {
			err = m.move(rel)
		} else {
			m.report(rel + " overrides athome's drop-in")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// nvim marks the tree as athome's when every file in it that chezmoi wrote is as
// it wrote it (and there is at least one). Files chezmoi never wrote, such as a
// plugin lock update or .DS_Store, do not make the tree foreign. A tree that is
// a symlink or cannot be read is the user's own.
func (m *migrator) nvim() error {
	root := m.abs(nvimDir)
	fi, err := os.Lstat(root)
	if err != nil || m.marked() {
		return nil
	}
	if fi.IsDir() && m.treeIsAthomes(root) {
		m.did = true
		if m.dry {
			return nil
		}
		return atomicfile.Write(m.abs(nvimMarker), nil, 0o644, 0o755)
	}
	m.report(reportNvim)
	return nil
}

func (m *migrator) treeIsAthomes(root string) bool {
	recorded, mine := 0, true
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(m.home, p)
		want, ok := m.in.LastRender[rel]
		if !ok {
			return nil
		}
		b, err := os.ReadFile(p)
		recorded++
		mine = mine && err == nil && sum(b) == want
		return err
	})
	return err == nil && recorded > 0 && mine
}

// seedMerge hands each merge target to the key merge. A file that is still what
// chezmoi last wrote is all athome's, so every key in it is recorded; an edited
// one is adopted by the next sync, key by key. A target the state knows, or that was
// seeded once before (a teardown empties the state, not chezmoi's record), is done.
func (m *migrator) seedMerge() error {
	for _, sp := range mergeSpecs {
		first := m.st.markSeeded(sp.rel) // marked whatever happens below, so it is seeded only once (the step does not run for the mark alone: the sync marks it too)
		if _, known := m.st.Targets[sp.rel]; known || !first {
			continue
		}
		_, written := m.in.LastRender[sp.rel]
		if _, err := os.Lstat(m.abs(sp.rel)); !written || err != nil {
			continue
		}
		mine, err := m.untouched(sp.rel)
		if err != nil {
			return err
		}
		t := Target{Adopt: !mine}
		if mine {
			b, err := os.ReadFile(m.abs(sp.rel))
			if err != nil {
				return err
			}
			have, err := leavesOf(sp.c, b)
			if err != nil {
				continue // the sync reports a file that does not parse
			}
			rec := wholeRecord(b, have)
			t.Keys, t.Lines, t.Created, t.Replace = rec.keys, rec.lines, true, sum(b)
		}
		m.did = true
		m.st.Targets[sp.rel] = t
	}
	return nil
}

// safetyNet moves a user edit to an athome-owned file before apply overwrites
// it: edited since athome's last write (MM), or different and never written by
// chezmoi at all. A difference with a record is athome's own update.
func (m *migrator) safetyNet() error {
	handled := append(append([]string{}, stubTargets...), dropInFiles...)
	for _, l := range m.in.Status {
		_, written := m.in.LastRender[l.Path]
		edited := l.XY == "MM" || l.XY == " M" && !written
		if !edited || m.in.CreateOnce[l.Path] || slices.Contains(handled, l.Path) || strings.HasPrefix(l.Path, nvimDir+"/") && !m.marked() {
			continue
		}
		if fi, err := os.Lstat(m.abs(l.Path)); err != nil || fi.IsDir() {
			continue
		}
		if err := m.move(l.Path); err != nil {
			return err
		}
	}
	return nil
}

func (m *migrator) marked() bool {
	_, err := os.Lstat(m.abs(nvimMarker))
	return err == nil
}

// otherLines is the lines of a file that no value sits on (comments, headers,
// parent lines): with a file athome wrote whole, they are athome's too.
func otherLines(file []byte, valueLines map[string][]string) []string {
	left := splitLines(file)
	for _, ls := range valueLines {
		for _, l := range ls {
			if i := slices.Index(left, l); i >= 0 {
				left = slices.Delete(left, i, i+1)
			}
		}
	}
	return slices.DeleteFunc(left, blankLine)
}
