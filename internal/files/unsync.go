package files

import (
	"os"
	"strings"
	"time"
)

// Unsync removes what Sync added: every marked include and block, the [user]
// athome added while it is still empty, and the aws keys still at athome's
// value. A file athome created and that is then empty moves to backup. A user
// file athome only added to ends up as it was before.
func Unsync(home string, backup func(path string) (string, error)) error {
	return withState(home, time.Now, 0, sourceSync, func(s *session) error {
		for _, sp := range includeSpecs {
			if err := s.unsyncFile(sp.rel, backup, func(l []string, _ Target) []string { return stripMarked(l, sp.matcher(home)) }); err != nil {
				return err
			}
		}
		err := s.unsyncFile(".gitconfig", backup, stripGit)
		if err != nil {
			return err
		}
		frag, _ := os.ReadFile(s.abs(".config/athome/files/aws/config"))
		err = s.unsyncFile(".aws/config", backup, func(l []string, t Target) []string { return stripAWS(l, parse(frag).lines, t.Added) })
		s.st = emptyState()
		s.reports = nil
		return err
	})
}

func (s *session) unsyncFile(rel string, backup func(string) (string, error), strip func([]string, Target) []string) error {
	uf, err := readUser(s.home, rel)
	if err != nil || !uf.existed {
		return err
	}
	t := s.st.Targets[rel]
	d := parse(uf.data)
	out := strip(d.lines, t)
	if t.UserAdded {
		out = stripEmptyUser(out)
	}
	switch {
	case t.Created && strings.TrimSpace(strings.Join(out, "")) == "":
		_, err = backup(s.abs(rel))
		return err
	case equalLines(out, d.lines):
		return nil
	}
	return uf.write(render(out, d.eol))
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

// stripGit removes the marked includeIf blocks, each with the blank line before it.
func stripGit(lines []string, _ Target) []string {
	var out []string
	for i := 0; i < len(lines); i++ {
		if isMarker(lines[i]) && i+2 < len(lines) && isAthomeBlock(lines[i+1]) {
			if n := len(out); n > 0 && out[n-1] == "" {
				out = out[:n-1]
			}
			i += 2
			continue
		}
		out = append(out, lines[i])
	}
	return out
}

func isAthomeBlock(l string) bool {
	for _, scope := range gitScopes {
		if strings.HasPrefix(strings.TrimSpace(l), includeIfHeader(scope)) {
			return true
		}
	}
	return false
}

// stripEmptyUser drops a [user] section that holds nothing, with the blank line before it.
func stripEmptyUser(lines []string) []string {
	u := userSection(lines)
	if u < 0 {
		return lines
	}
	end := u + 1
	for end < len(lines) && !isHeader(lines[end]) {
		if strings.TrimSpace(lines[end]) != "" {
			return lines
		}
		end++
	}
	start := u
	if start > 0 && lines[start-1] == "" {
		start--
	}
	return append(append([]string{}, lines[:start]...), lines[end:]...)
}

// stripAWS removes the added keys that still hold athome's value, and a section
// they leave empty, with the blank line before it.
func stripAWS(lines, wanted, added []string) []string {
	want := map[string]string{}
	for _, sec := range parseAWS(wanted) {
		for _, kv := range sec.keys {
			want[sec.name+"/"+kv[0]] = kv[1]
		}
	}
	isAdded := map[string]bool{}
	for _, a := range added {
		isAdded[a] = true
	}
	var out []string
	sec := ""
	touched := map[string]bool{}
	for _, l := range lines {
		if m := awsHeader.FindStringSubmatch(l); m != nil {
			sec = strings.TrimSpace(m[1])
		} else if k, v, ok := awsKey(l); ok && isAdded[sec+"/"+k] && want[sec+"/"+k] == v {
			touched[sec] = true
			continue
		}
		out = append(out, l)
	}
	for name := range touched {
		out = dropIfEmpty(out, name)
	}
	return out
}

func dropIfEmpty(lines []string, name string) []string {
	for i, l := range lines {
		m := awsHeader.FindStringSubmatch(l)
		if m == nil || strings.TrimSpace(m[1]) != name {
			continue
		}
		end := i + 1
		for end < len(lines) && !awsHeader.MatchString(lines[end]) {
			if strings.TrimSpace(lines[end]) != "" {
				return lines
			}
			end++
		}
		start := i
		if start > 0 && lines[start-1] == "" {
			start--
		}
		return append(append([]string{}, lines[:start]...), lines[end:]...)
	}
	return lines
}
