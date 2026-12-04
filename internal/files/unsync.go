package files

import (
	"bytes"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// Unsync removes what Sync added: every marked include and block, the zsh hook
// lines recorded as legacy, the [user] athome added while it is still empty, and
// the aws keys still at athome's value. A file athome created and that is then
// empty moves to backup. A user file athome only added to ends up as it was before.
func Unsync(home string, backup func(path string) (string, error)) error {
	return withState(home, time.Now, 0, sourceSync, backup, func(s *session) error {
		for _, sp := range includeSpecs {
			strip := func(l []string, t Target) []string {
				match := sp.matcher(home)
				out := stripMarked(l, match)
				if sp.kind == kindZsh && t.Include == "legacy" {
					out = slices.DeleteFunc(out, func(line string) bool { return match([]string{line}, 0) > 0 })
				}
				return out
			}
			if err := s.unsyncFile(sp.rel, backup, strip); err != nil {
				return err
			}
			if err := s.done(sp.rel); err != nil {
				return err
			}
		}
		if err := s.unsyncFile(".gitconfig", backup, func(l []string, _ Target) []string { return stripGit(l) }); err != nil {
			return err
		}
		if err := s.done(".gitconfig"); err != nil {
			return err
		}
		kept, failures := map[string]Target{}, []string(nil)
		for _, sp := range mergeSpecs {
			failure, err := s.unsyncMerge(sp, backup)
			if err != nil {
				return err
			}
			if failure != "" { // not undone: the file keeps its record
				kept[sp.rel], failures = s.st.Targets[sp.rel], append(failures, failure)
			} else if err := s.done(sp.rel); err != nil {
				return err
			}
		}
		frag, _ := os.ReadFile(s.abs(".config/athome/files/aws/config"))
		err := s.unsyncFile(".aws/config", backup, func(l []string, t Target) []string { return stripAWS(l, parse(frag).lines, t.Added, t.Sections) })
		seeded, migrated := s.st.Seeded, s.st.Migrated
		s.st, s.reports = emptyState(), failures
		s.st.Seeded, s.st.Migrated = seeded, migrated
		maps.Copy(s.st.Targets, kept)
		return err
	})
}

// done saves the state without a target whose file is undone, so a later
// failure of the run leaves the others as they are.
func (s *session) done(rel string) error {
	delete(s.st.Targets, rel)
	return saveState(s.home, s.st)
}

// existing reads a user file to undo; ok is false when there is none.
func (s *session) existing(rel string) (uf userFile, ok bool, err error) {
	uf, err = readUser(s.home, rel)
	if err == errDangling {
		return uf, false, nil
	}
	return uf, err == nil && uf.existed, err
}

// unsyncMerge removes the keys athome wrote that still hold its value. A file
// athome created, and a whole-file target, goes to backup once nothing is left.
// A file that cannot be read or edited is left as it is, and the failure is returned.
func (s *session) unsyncMerge(sp mergeSpec, backup func(string) (string, error)) (failure string, err error) {
	uf, ok, err := s.existing(sp.rel)
	if !ok || err != nil {
		return "", err
	}
	t, known := s.st.Targets[sp.rel]
	if !known || len(t.Keys) == 0 && len(t.Lines) == 0 && !t.Created {
		return "", nil
	}
	m, err := mergeKeys(sp.c, uf.data, nil, record{keys: t.Keys, lines: t.Lines})
	switch {
	case err != nil:
		return mergeFailure(sp.rel, err), nil
	case (t.Created || sp.c == wholeCodec) && m.onlyAthomes():
		_, err = backup(s.abs(sp.rel))
		return "", err
	case bytes.Equal(m.data, uf.data):
		return "", nil
	}
	return "", uf.write(string(m.data))
}

func (s *session) unsyncFile(rel string, backup func(string) (string, error), strip func([]string, Target) []string) error {
	uf, ok, err := s.existing(rel)
	if !ok || err != nil {
		return err
	}
	t := s.st.Targets[rel]
	lines := parse(uf.data).lines
	out := strip(lines, t)
	if t.UserAdded {
		out = dropEmptySection(out, userSection(out), isHeader)
	}
	switch {
	case t.Created && strings.TrimSpace(strings.Join(out, "")) == "":
		_, err = backup(s.abs(rel))
		return err
	case slices.Equal(out, lines):
		return nil
	}
	return uf.write(render(out))
}

// stripMarked removes each "# athome" line that sits right above an include.
func stripMarked(lines []string, match func([]string, int) int) []string {
	var out []string
	for i := 0; i < len(lines); i++ {
		if isMarker(lines[i]) && i+1 < len(lines) {
			if w := match(lines, i+1); w > 0 {
				i += w
				continue
			}
		}
		out = append(out, lines[i])
	}
	return out
}

// stripGit removes the marked includeIf blocks, each with the blank line before
// it. Only a block that is exactly athome's (the header, then its path line, and
// nothing else in the section) goes whole; otherwise the marker and the path
// line go wherever they are and the header and the user's keys stay.
func stripGit(lines []string) []string {
	drop := make([]bool, len(lines))
	for i := 0; i+1 < len(lines); i++ {
		scope, ok := athomeScope(lines[i+1])
		if !isMarker(lines[i]) || !ok {
			continue
		}
		drop[i] = true
		end := i + 2
		for end < len(lines) && !isHeader(lines[end]) {
			end++
		}
		path := slices.IndexFunc(lines[i+2:end], func(l string) bool { return squash(l) == squash("path = ~/.gitconfig-"+scope) })
		if path >= 0 {
			drop[i+2+path] = true
		}
		if path == 0 && !sectionHasKeys(lines, i+3) {
			drop[i+1] = true
			if i > 0 && blank(lines[i-1]) {
				drop[i-1] = true
			}
		}
	}
	var out []string
	for i, l := range lines {
		if !drop[i] {
			out = append(out, l)
		}
	}
	return out
}

// athomeScope is the scope of an athome includeIf header line.
func athomeScope(l string) (string, bool) {
	for _, scope := range gitScopes {
		if strings.HasPrefix(strings.TrimSpace(l), includeIfHeader(scope)) {
			return scope, true
		}
	}
	return "", false
}

// dropEmptySection drops the section whose header is at line at, with the blank
// line before it, when nothing but blank lines follow before the next header
// (isHdr). at < 0 means no such section.
func dropEmptySection(lines []string, at int, isHdr func(string) bool) []string {
	if at < 0 {
		return lines
	}
	end := at + 1
	for end < len(lines) && !isHdr(lines[end]) {
		if !blank(lines[end]) {
			return lines
		}
		end++
	}
	start := at
	if start > 0 && blank(lines[start-1]) {
		start--
	}
	return slices.Concat(lines[:start], lines[end:])
}

// stripAWS removes the added keys that still hold athome's value, and a section
// athome added whole that they leave empty, with the blank line before it.
func stripAWS(lines, wanted, added, sections []string) []string {
	want := map[string]string{}
	for _, sec := range parseAWS(wanted) {
		for _, kv := range sec.keys {
			want[strings.ToLower(sec.name+"/"+kv[0])] = kv[1]
		}
	}
	isAdded := map[string]bool{}
	for _, a := range added {
		isAdded[strings.ToLower(a)] = true
	}
	var out []string
	sec := ""
	touched := map[string]bool{}
	for _, l := range lines {
		if m := awsHeader.FindStringSubmatch(l); m != nil {
			sec = strings.TrimSpace(m[1])
		} else if k, v, ok := awsKey(l); ok {
			id := strings.ToLower(sec + "/" + k)
			if isAdded[id] && want[id] == v {
				touched[sec] = true
				continue
			}
		}
		out = append(out, l)
	}
	for name := range touched {
		if !slices.Contains(sections, name) {
			continue // the user's own section header stays
		}
		out = dropEmptySection(out, awsSectionAt(out, name), awsHeader.MatchString)
	}
	return out
}

func awsSectionAt(lines []string, name string) int {
	return slices.IndexFunc(lines, func(l string) bool {
		m := awsHeader.FindStringSubmatch(l)
		return m != nil && strings.TrimSpace(m[1]) == name
	})
}
