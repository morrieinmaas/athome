package files

import (
	"regexp"
	"slices"
	"strings"
)

type awsSection struct {
	name string
	keys [][2]string // key, value
}

var iniHeader = regexp.MustCompile(`^\s*\[([^\]]+)\]\s*(?:[#;].*)?$`)

func iniKey(l string) (key, val string, ok bool) {
	at := strings.IndexAny(l, "=:")
	k, v, found := l, "", at >= 0
	if found {
		k, v = l[:at], l[at+1:]
	}
	k = strings.TrimSpace(k)
	if !found || k == "" || strings.HasPrefix(k, "#") || strings.HasPrefix(k, ";") || strings.HasPrefix(k, "[") {
		return "", "", false
	}
	return k, strings.TrimSpace(v), true
}

// parseAWS reads the sections and their key lines of an aws config.
func parseAWS(lines []string) []awsSection {
	var out []awsSection
	for _, l := range lines {
		if m := iniHeader.FindStringSubmatch(l); m != nil {
			out = append(out, awsSection{name: strings.TrimSpace(m[1])})
		} else if k, v, ok := iniKey(l); ok && len(out) > 0 {
			s := &out[len(out)-1]
			s.keys = append(s.keys, [2]string{k, v})
		}
	}
	return out
}

func findSection(secs []awsSection, name string) *awsSection {
	for i := range secs {
		if secs[i].name == name {
			return &secs[i]
		}
	}
	return nil
}

func (s *awsSection) has(key string) bool {
	return slices.ContainsFunc(s.keys, func(kv [2]string) bool { return strings.EqualFold(kv[0], key) })
}

// applyAWS adds what the wanted fragment has and the file lacks: a missing
// section at the end, a missing key after the last key line of its section.
// An existing value is never touched. added lists the section/key lines added,
// sections the sections added whole.
func applyAWS(lines, wanted []string, cr string) (out, added, sections []string) {
	have := parseAWS(lines)
	out = append([]string(nil), lines...)
	for _, w := range parseAWS(wanted) {
		sec := findSection(have, w.name)
		if sec == nil {
			chunk := []string{"[" + w.name + "]"}
			for _, kv := range w.keys {
				chunk = append(chunk, kv[0]+" = "+kv[1])
				added = append(added, w.name+"/"+kv[0])
			}
			out = appendChunk(out, cr, chunk...)
			sections = append(sections, w.name)
			continue
		}
		for _, kv := range w.keys {
			if sec.has(kv[0]) {
				continue
			}
			out = insertKey(out, w.name, kv[0]+" = "+kv[1]+cr)
			added = append(added, w.name+"/"+kv[0])
		}
	}
	return out, added, sections
}

// insertKey puts line after the last key line of section name, or after its header.
func insertKey(lines []string, name, line string) []string {
	at, in := -1, false
	for i, l := range lines {
		if m := iniHeader.FindStringSubmatch(l); m != nil {
			if in {
				break
			}
			in = strings.TrimSpace(m[1]) == name
			if in {
				at = i
			}
		} else if _, _, ok := iniKey(l); ok && in {
			at = i
		}
	}
	out := append([]string(nil), lines[:at+1]...)
	out = append(out, line)
	return append(out, lines[at+1:]...)
}
