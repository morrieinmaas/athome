package files

import (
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
	return withState(home, time.Now, 0, sourceSync, func(s *session) error {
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
		}
		if err := s.unsyncFile(".gitconfig", backup, func(l []string, _ Target) []string { return stripGit(l) }); err != nil {
			return err
		}
		frag, _ := os.ReadFile(s.abs(".config/athome/files/aws/config"))
		err := s.unsyncFile(".aws/config", backup, func(l []string, t Target) []string { return stripAWS(l, parse(frag).lines, t.Added) })
		s.st = emptyState()
		s.reports = nil
		return err
	})
}

func (s *session) unsyncFile(rel string, backup func(string) (string, error), strip func([]string, Target) []string) error {
	uf, err := readUser(s.home, rel)
	if err == errDangling || err == nil && !uf.existed {
		return nil
	}
	if err != nil {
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
// it. When other keys follow the path line in its section, only the marker and
// the path line go and the header stays.
func stripGit(lines []string) []string {
	var out []string
	for i := 0; i < len(lines); i++ {
		if !isMarker(lines[i]) || i+2 >= len(lines) || !isAthomeBlock(lines[i+1]) {
			out = append(out, lines[i])
			continue
		}
		if sectionHasKeys(lines, i+3) {
			out = append(out, lines[i+1])
		} else if n := len(out); n > 0 && blank(out[n-1]) {
			out = out[:n-1]
		}
		i += 2
	}
	return out
}

func isAthomeBlock(l string) bool {
	return slices.ContainsFunc(gitScopes, func(scope string) bool {
		return strings.HasPrefix(strings.TrimSpace(l), includeIfHeader(scope))
	})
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
// they leave empty, with the blank line before it.
func stripAWS(lines, wanted, added []string) []string {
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
