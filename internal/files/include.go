package files

import (
	"regexp"
	"strings"
)

type kind int

const (
	kindPlain kind = iota
	kindZsh
	kindSSH
)

// includeSpec is one user file that gets a single marked include.
type includeSpec struct {
	rel      string
	lines    []string // the include line(s) under the marker
	kind     kind
	hook     string // zsh: the fragment the include sources
	legacyIn string // directory of old bodies under ~/.config/athome/files/legacy
}

var includeSpecs = []includeSpec{
	{rel: ".zshrc", kind: kindZsh, hook: "athome.zsh", legacyIn: "zshrc"},
	{rel: ".zshenv", kind: kindZsh, hook: "athome-env.zsh"},
	{rel: ".ssh/config", kind: kindSSH, lines: []string{"Include athome/*.conf"}, legacyIn: "ssh"},
	{rel: ".config/git/config", lines: []string{"[include]", "\tpath = athome.gitconfig"}},
	{rel: ".config/tmux/tmux.conf", lines: []string{"source-file -q ~/.config/tmux/athome.conf"}},
	{rel: ".config/ghostty/config", lines: []string{"config-file = ?athome"}},
	{rel: ".config/canopy/user.conf", lines: []string{"source-file -q ~/.config/canopy/athome.conf"}},
}

// includeLines are the include line(s) themselves.
func (sp includeSpec) includeLines() []string {
	if sp.kind == kindZsh {
		return []string{`[[ -f "$HOME/.zsh/` + sp.hook + `" ]] && source "$HOME/.zsh/` + sp.hook + `"`}
	}
	return sp.lines
}

// pair is the marker line plus the include line(s), with the file's line ending.
func (sp includeSpec) pair(cr string) []string {
	return withCR(cr, append([]string{marker}, sp.includeLines()...)...)
}

var (
	hostLine  = regexp.MustCompile(`(?i)^[ \t]*(host|match)([ \t]|=)`)
	indented  = regexp.MustCompile(`^[ \t]+[^ \t]`)
	spaceEq   = strings.NewReplacer("=", " = ")
	sshHookRE = regexp.MustCompile(`(?i)^[ \t]*include[ \t]+athome/\*\.conf\s*$`)
)

func isBlock(l string) bool { return hostLine.MatchString(l) }

// matcher returns how many lines the include occupies at lines[i], 0 for none.
// Only a line that sources the fragment counts for zsh, not one that names it.
func (sp includeSpec) matcher(home string) func(lines []string, i int) int {
	one := func(re *regexp.Regexp) func([]string, int) int {
		return func(lines []string, i int) int {
			if re.MatchString(lines[i]) {
				return 1
			}
			return 0
		}
	}
	switch sp.kind {
	case kindZsh:
		abs := regexp.QuoteMeta(home)
		return one(regexp.MustCompile(`^[ \t]*(\[\[ -[fr] [^\]]*\]\] && )?(source|\.)[ \t]+(?:(?:~|\$HOME|` + abs + `)|"(?:\$HOME|` + abs + `))/\.zsh/` +
			regexp.QuoteMeta(sp.hook) + `"?\s*(#.*)?$`))
	case kindSSH:
		return one(sshHookRE)
	}
	return func(lines []string, i int) int {
		for k, want := range sp.lines {
			if i+k >= len(lines) || squash(lines[i+k]) != squash(want) {
				return 0
			}
		}
		return len(sp.lines)
	}
}

func squash(l string) string { return strings.Join(strings.Fields(spaceEq.Replace(l)), " ") }

// decideFn answers whether a missing include is added, and the state after.
type decideFn func(state string) (add bool, next, report string)

// applyInclude returns the lines with exactly one include of sp, the include
// state, a report, and whether it dropped old athome lines (a backup is due).
func applyInclude(sp includeSpec, home string, lines []string, cr, state string, old [][]string, decide decideFn) (out []string, next, report string, dropped bool) {
	drop := make([]bool, len(lines))
	anchor, dropped := dropLegacy(sp, lines, old, drop)
	firstBlock := firstBlockLine(sp, lines, drop)
	keep := dedupe(sp, sp.matcher(home), lines, drop, firstBlock)
	next, insertAt, fix := state, -1, map[int]string{}
	if keep >= 0 {
		next = recognised(lines, keep)
		if sp.kind == kindZsh && next == "legacy" && !strings.Contains(lines[keep], "[[") {
			fix[keep] = sp.includeLines()[0] + cr // a guard, so teardown can take the fragment away safely
		}
	} else {
		var add bool
		if add, next, report = decide(state); add {
			insertAt = insertPosition(sp, anchor, firstBlock, len(lines))
		}
	}
	return build(lines, drop, fix, insertAt, sp.pair(cr)), next, report, dropped
}

// recognised is the include state of an include found at keep: marked is athome's.
func recognised(lines []string, keep int) string {
	if keep > 0 && isMarker(lines[keep-1]) {
		return "added"
	}
	return "legacy"
}

// dropLegacy marks what older versions wrote into the file; anchor is where the
// old body started, -1 for none.
func dropLegacy(sp includeSpec, lines []string, old [][]string, drop []bool) (anchor int, dropped bool) {
	switch sp.kind {
	case kindZsh:
		return legacyZsh(lines, old, drop)
	case kindSSH:
		return legacySSH(lines, old, drop)
	}
	return -1, false
}

// firstBlockLine is the first Host/Match line that stays (ssh only), else len(lines).
func firstBlockLine(sp includeSpec, lines []string, drop []bool) int {
	if sp.kind == kindSSH {
		for i, l := range lines {
			if !drop[i] && isBlock(l) {
				return i
			}
		}
	}
	return len(lines)
}

// dedupe keeps the first include (above every Host/Match line for ssh), marks
// the others for dropping, and returns the kept one, -1 for none.
func dedupe(sp includeSpec, match func([]string, int) int, lines []string, drop []bool, firstBlock int) int {
	keep := -1
	for i := 0; i < len(lines); i++ {
		w := 0
		if !drop[i] {
			w = match(lines, i)
		}
		if w == 0 {
			continue
		}
		if keep < 0 && i < firstBlock {
			keep = i
		} else {
			dropDuplicate(lines, drop, i, w)
		}
		i += w - 1
	}
	return keep
}

// dropDuplicate marks the include at i (width w) and its marker. A section
// header stays when other keys follow its path line, so they are not orphaned.
func dropDuplicate(lines []string, drop []bool, i, w int) {
	from := i
	if w > 1 && sectionHasKeys(lines, i+w) {
		from = i + 1
	}
	for j := from; j < i+w; j++ {
		drop[j] = true
	}
	if i > 0 && isMarker(lines[i-1]) && !drop[i-1] {
		drop[i-1] = true
	}
}

// sectionHasKeys: a key line follows from, before the next section header.
func sectionHasKeys(lines []string, from int) bool {
	for j := from; j < len(lines) && !isHeader(lines[j]); j++ {
		if t := strings.TrimSpace(lines[j]); t != "" && !strings.HasPrefix(t, "#") {
			return true
		}
	}
	return false
}

// insertPosition is where a missing pair goes: where the old body began, or the
// top, and for ssh above the first Host/Match line.
func insertPosition(sp includeSpec, anchor, firstBlock, n int) int {
	at := 0
	if anchor >= 0 {
		at = anchor
	}
	if sp.kind == kindSSH && firstBlock < n && (anchor < 0 || firstBlock < anchor) {
		at = firstBlock
	}
	return at
}

// build is lines without the dropped ones, with fix replacing lines and pair
// inserted before line insertAt (-1 for none).
func build(lines []string, drop []bool, fix map[int]string, insertAt int, pair []string) []string {
	var out []string
	for i := 0; i <= len(lines); i++ {
		if i == insertAt {
			out = append(out, pair...)
		}
		switch {
		case i == len(lines) || drop[i]:
		case fix[i] != "":
			out = append(out, fix[i])
		default:
			out = append(out, lines[i])
		}
	}
	return out
}
