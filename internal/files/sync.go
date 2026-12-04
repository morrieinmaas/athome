package files

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
)

// edit is one user file to write, and the state it has once written.
type edit struct {
	rel    string
	file   userFile
	data   string
	backup bool // old athome lines were dropped: keep the old file
	remove bool // a whole-file target athome no longer wants: it moves to backup
	target Target
}

// Sync brings every user file in line with the spec and records the result in
// the state file; its reports replace the previous sync run's.
func Sync(ctx context.Context, env Env) error {
	unmigrated, err := env.migrateFirst(ctx)
	if err != nil {
		return err
	}
	return withState(env.Home, env.now(), env.LockWait, sourceSync, nil, func(s *session) error {
		p := newPlanner(s, env, false)
		p.unmigrated = unmigrated
		edits, err := p.plan()
		if err != nil {
			return err
		}
		for _, e := range edits {
			if err := s.apply(e); err != nil {
				return err
			}
			// Saved per file, so a failure further down keeps what was done.
			s.st.Targets[e.rel] = e.target
			if err := saveState(s.home, s.st); err != nil {
				return err
			}
		}
		return nil
	})
}

// apply writes one edit: a removed file moves to backup, any other is written
// after its original is saved when old athome lines are dropped from it.
func (s *session) apply(e edit) error {
	if e.remove {
		return s.moveAway(s.abs(e.rel))
	}
	if e.backup {
		if _, err := s.save(s.abs(e.rel), e.file.data); err != nil {
			return err
		}
	}
	return e.file.write(e.data)
}

// chezmoiEnv is set by chezmoi while it runs a script. chezmoi holds its state
// lock then, so a script must not call chezmoi.
const chezmoiEnv = "CHEZMOI"

// waitLines says why the merge targets wait (the error that kept the migration
// from running, if any) and what waits.
func (p *planner) waitLines() []string {
	if p.unmigrated != nil {
		return []string{"could not migrate: " + firstLine(p.unmigrated.Error()), mergeWaitLine()}
	}
	return []string{mergeWaitLine()}
}

// mergeWaitLine tells what waits, in plain words, listing a few tools.
func mergeWaitLine() string {
	var tools []string
	for _, sp := range mergeSpecs {
		if tool := path.Base(path.Dir(sp.frag)); !slices.Contains(tools, tool) {
			tools = append(tools, tool)
		}
	}
	return fmt.Sprintf("tool configs (%s, and %d more) wait: run `athome files sync`", strings.Join(tools[:3], ", "), len(tools)-3)
}

// mergeWaits is true inside a chezmoi script on an install that has not
// migrated: the migration needs chezmoi, which cannot be asked from there, so no
// merge target is planned, seeded or marked. The next run outside chezmoi is.
func (p *planner) mergeWaits() bool {
	return p.unmigrated != nil || !p.st.Migrated && os.Getenv(chezmoiEnv) == "1"
}

// migrateFirst seeds the merge targets when this install has not migrated:
// whichever of the step list or the after-apply script runs first, seeding comes
// before sync. It never runs inside a chezmoi script (see mergeWaits). When
// MigrateInput fails, that error is returned as unmigrated, not as err: the merge
// targets wait (they fail closed) and the other targets still sync.
func (e Env) migrateFirst(ctx context.Context) (unmigrated, err error) {
	st, err := LoadState(e.Home)
	if err != nil || st.Migrated || e.MigrateInput == nil || os.Getenv(chezmoiEnv) == "1" {
		return nil, err
	}
	in, err := e.MigrateInput(ctx)
	if err != nil {
		return err, nil
	}
	return nil, MigrateSeed(e, in)
}

// Pending reports whether Sync would change a file or the state. Nothing is
// written; a prompt Sync would ask counts as a change.
func Pending(env Env) (bool, error) {
	st, corrupt, err := readState(env.Home)
	if err != nil || corrupt {
		return corrupt, err
	}
	s := &session{home: env.Home, st: st.clone()}
	edits, err := newPlanner(s, env, true).plan()
	return len(edits) > 0 || !reflect.DeepEqual(st.Targets, s.st.Targets) || !slices.Equal(s.reports, st.Sources[sourceSync]), err
}

type planner struct {
	*session
	env        Env
	dry        bool
	unmigrated error // why files-migrate could not run: the merge targets wait
	answer     *bufio.Reader
}

func newPlanner(s *session, env Env, dry bool) *planner {
	p := &planner{session: s, env: env, dry: dry}
	if env.Stdin != nil {
		p.answer = bufio.NewReader(env.Stdin)
	}
	return p
}

func (p *planner) plan() ([]edit, error) {
	var edits []edit
	for _, sp := range includeSpecs {
		e, err := p.planInclude(sp)
		if err != nil {
			return nil, err
		}
		edits = append(edits, e...)
	}
	if p.mergeWaits() {
		for _, line := range p.waitLines() {
			p.report(line)
			if !p.dry && p.env.Stdout != nil {
				fmt.Fprintln(p.env.Stdout, line) // visible in the output of chezmoi apply
			}
		}
	} else {
		for _, sp := range mergeSpecs {
			e, err := p.planMerge(sp)
			if err != nil {
				return nil, err
			}
			edits = append(edits, e...)
		}
	}
	for _, f := range []func() ([]edit, error){p.planGit, p.planAWS} {
		e, err := f()
		if err != nil {
			return nil, err
		}
		edits = append(edits, e...)
	}
	return edits, nil
}

// planFile computes one file's new lines with fn, and the edit when they
// differ. A symlink to nothing is skipped with a report.
func (p *planner) planFile(rel string, fn func(lines []string, cr string, t Target) ([]string, Target, bool)) ([]edit, []string, error) {
	uf, err := readUser(p.home, rel)
	if errors.Is(err, errDangling) {
		p.report(rel + ": symlink target missing")
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	d := parse(uf.data)
	out, t, backup := fn(d.lines, d.cr, p.st.Targets[rel])
	if !uf.existed && len(out) > 0 {
		t.Created = true
	}
	if slices.Equal(out, d.lines) {
		p.st.Targets[rel] = t
		return nil, out, nil
	}
	return []edit{{rel: rel, file: uf, data: render(out), backup: backup && uf.existed, target: t}}, out, nil
}

func (p *planner) planInclude(sp includeSpec) ([]edit, error) {
	old := loadLegacy(p.home, sp.legacyIn)
	edits, final, err := p.planFile(sp.rel, func(lines []string, cr string, t Target) ([]string, Target, bool) {
		out, next, rep, dropped := applyInclude(sp, p.home, lines, cr, t.Include, old, p.decide(sp.rel))
		if rep != "" {
			p.report(rep)
		}
		t.Include = next
		return out, t, dropped
	})
	if err != nil || sp.rel != ".config/ghostty/config" {
		return edits, err
	}
	athome, _ := os.ReadFile(p.abs(".config/ghostty/athome"))
	for _, r := range ghosttyOverrides(final, parse(athome).lines) {
		p.report(r)
	}
	return edits, nil
}

func (p *planner) planGit() ([]edit, error) {
	edits, _, err := p.planFile(".gitconfig", func(lines []string, cr string, t Target) ([]string, Target, bool) {
		out, t := applyGit(lines, cr, t)
		return out, t, false
	})
	return edits, err
}

func (p *planner) planAWS() ([]edit, error) {
	frag, err := os.ReadFile(p.abs(".config/athome/files/aws/config"))
	if err != nil {
		return nil, nil // no fragment, nothing to add
	}
	edits, _, err := p.planFile(".aws/config", func(lines []string, cr string, t Target) ([]string, Target, bool) {
		out, added, sections := applyAWS(lines, parse(frag).lines, cr)
		t.Added, t.Sections = union(t.Added, added), union(t.Sections, sections)
		return out, t, false
	})
	return edits, err
}

// planMerge keeps athome's keys in one tool's config (the key merge). A file
// or fragment that does not parse is left as it is and reported.
func (p *planner) planMerge(sp mergeSpec) ([]edit, error) {
	frag, err := os.ReadFile(p.abs(sp.frag))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // no fragment, nothing to keep
	}
	if err != nil {
		return nil, err
	}
	uf, err := readUser(p.home, sp.rel)
	if errors.Is(err, errDangling) {
		p.report(sp.rel + ": symlink target missing")
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	want, err := fragmentLeaves(sp.c, frag)
	if err != nil {
		p.report(mergeFailure(sp.frag, err))
		return nil, nil
	}
	p.st.markSeeded(sp.rel)
	t := p.st.Targets[sp.rel]
	if !uf.existed { // a deleted file is a fresh start: its kept and removed-by-you notes go
		t = Target{}
	}
	m, err := p.mergeTarget(sp, frag, want, uf, &t)
	if err != nil {
		p.report(mergeFailure(sp.rel, err))
		return nil, nil
	}
	for _, n := range m.notes {
		p.report(n + " (" + sp.rel + ")")
	}
	return p.mergeEdit(sp, uf, m, t), nil
}

// mergeTarget is the merge of one target, and updates its state t. A file athome
// wrote whole is replaced by the fragment while it is still as it was seeded;
// one edited since is merged with the seeded record, which hands every line the
// user edited to the user.
func (p *planner) mergeTarget(sp mergeSpec, frag []byte, want []leaf, uf userFile, t *Target) (merged, error) {
	replace := t.Replace != "" && sum(uf.data) == t.Replace
	t.Replace = ""
	var m merged
	var adopted []string
	if replace {
		m, t.Created = merged{data: frag, record: wholeRecord(frag, want)}, true
	} else {
		var err error
		if m, adopted, err = p.mergeFile(sp, want, uf.data, *t); err != nil {
			return merged{}, err
		}
	}
	t.Kept = keptNotes(&m, union(t.Kept, adopted), want)
	t.Keys, t.Lines, t.Adopt = m.keys, m.lines, false
	return m, nil
}

// mergeEdit is the edit the merge asks for, carrying the target's new state: the
// state of a file changes only once it is written. No edit when the file is as
// it should be.
func (p *planner) mergeEdit(sp mergeSpec, uf userFile, m merged, t Target) []edit {
	if bytes.Equal(m.data, uf.data) {
		p.st.Targets[sp.rel] = t
		return nil
	}
	remove := len(m.data) == 0 && uf.existed && sp.c == wholeCodec
	t.Created = t.Created || !uf.existed
	backup := uf.existed && !t.Backed
	t.Backed = t.Backed || backup
	if remove { // gone for good: nothing is left to remember
		t = Target{}
	}
	return []edit{{rel: sp.rel, file: uf, data: string(m.data), backup: backup, remove: remove, target: t}}
}

// keptNotes reports the keys adoption left the user's on every sync, and
// returns those that still are: the fragment still wants them, and athome has not
// taken them over (the user deleted the key and the merge wrote it).
func keptNotes(m *merged, kept []string, want []leaf) []string {
	kept = slices.DeleteFunc(kept, func(ptr string) bool {
		_, taken := m.keys[ptr]
		return taken || !slices.ContainsFunc(want, func(w leaf) bool { return w.ptr == ptr })
	})
	for _, ptr := range kept {
		if n := noteKept + ptr; !slices.Contains(m.notes, n) {
			m.notes = append(m.notes, n)
		}
	}
	return kept
}

// mergeFile is the key merge of one file against what the fragment wants; a
// file edited before athome gave up writing it is adopted first.
// It also returns the keys adoption left the user's.
func (p *planner) mergeFile(sp mergeSpec, want []leaf, data []byte, t Target) (merged, []string, error) {
	rec := record{keys: t.Keys, lines: t.Lines}
	var kept []string
	if t.Adopt {
		have, err := leavesOf(sp.c, data)
		if err != nil {
			return merged{}, nil, err
		}
		rec.keys, rec.lines, kept = adopt(have, want, lineKeyFor(sp.c))
	}
	m, err := mergeKeys(sp.c, data, want, rec)
	return m, kept, err
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	for _, x := range a {
		seen[x] = true
	}
	for _, x := range b {
		if !seen[x] {
			a = append(a, x)
		}
	}
	return a
}

// decide is the re-add rule for a missing include, by its recorded state.
func (p *planner) decide(rel string) decideFn {
	return func(state string) (bool, string, string) {
		switch {
		case p.env.ReaddIncludes:
			return true, "added", ""
		case state == "declined":
			return false, state, ""
		case state == "" || state == "never":
			return true, "added", ""
		case p.env.Yes || p.dry && p.env.Interactive:
			return true, "added", ""
		case p.env.Interactive && p.answer != nil:
			if yes, asked := p.ask(rel); asked {
				if yes {
					return true, "added", ""
				}
				return false, "declined", ""
			}
		}
		return false, state, "include removed: " + rel
	}
}

// ask prompts for a removed include; asked is false when there was no answer.
func (p *planner) ask(rel string) (yes, asked bool) {
	fmt.Fprintf(p.env.Stdout, "%s: athome's include line is gone. Add it back? [Y/n] ", rel)
	line, err := p.answer.ReadString('\n')
	if err != nil && line == "" {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "n", "no":
		return false, true
	}
	return true, true
}
