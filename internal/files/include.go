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

func (sp includeSpec) pair() []string {
	if sp.kind == kindZsh {
		return []string{marker, `[[ -f "$HOME/.zsh/` + sp.hook + `" ]] && source "$HOME/.zsh/` + sp.hook + `"`}
	}
	return append([]string{marker}, sp.lines...)
}

var (
	hostLine  = regexp.MustCompile(`(?i)^[ \t]*(host|match)([ \t]|=)`)
	indented  = regexp.MustCompile(`^[ \t]+[^ \t]`)
	spaceEq   = strings.NewReplacer("=", " = ")
	sshHookRE = regexp.MustCompile(`(?i)^[ \t]*include[ \t]+athome/\*\.conf[ \t]*$`)
)

func isBlock(l string) bool { return hostLine.MatchString(l) }

// matcher returns how many lines the include occupies at lines[i], 0 for none.
// Only a line that sources the fragment counts for zsh, not one that names it.
func (sp includeSpec) matcher(home string) func(lines []string, i int) int {
	switch sp.kind {
	case kindZsh:
		abs := regexp.QuoteMeta(home)
		re := regexp.MustCompile(`^[ \t]*(\[\[ -[fr] [^\]]*\]\] && )?(source|\.)[ \t]+(?:(?:~|\$HOME|` + abs + `)|"(?:\$HOME|` + abs + `))/\.zsh/` +
			regexp.QuoteMeta(sp.hook) + `"?[ \t]*(#.*)?$`)
		return func(lines []string, i int) int {
			if re.MatchString(lines[i]) {
				return 1
			}
			return 0
		}
	case kindSSH:
		return func(lines []string, i int) int {
			if sshHookRE.MatchString(lines[i]) {
				return 1
			}
			return 0
		}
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
func applyInclude(sp includeSpec, home string, lines []string, state string, old [][]string, decide decideFn) (out []string, next, report string, dropped bool) {
	drop := make([]bool, len(lines))
	anchor := -1
	switch sp.kind {
	case kindZsh:
		anchor, dropped = legacyZsh(lines, old, drop)
	case kindSSH:
		anchor, dropped = legacySSH(lines, old, drop)
	}
	firstBlock := len(lines)
	if sp.kind == kindSSH {
		for i, l := range lines {
			if !drop[i] && isBlock(l) {
				firstBlock = i
				break
			}
		}
	}
	match := sp.matcher(home)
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
			for j := i; j < i+w; j++ {
				drop[j] = true
			}
			if i > 0 && isMarker(lines[i-1]) && !drop[i-1] {
				drop[i-1] = true
			}
		}
		i += w - 1
	}
	next = state
	insertAt := -1
	switch {
	case keep >= 0:
		next = "legacy"
		if keep > 0 && isMarker(lines[keep-1]) {
			next = "added"
		}
	default:
		var add bool
		add, next, report = decide(state)
		if add {
			insertAt = 0
			if anchor >= 0 {
				insertAt = anchor
			}
			if sp.kind == kindSSH && firstBlock < len(lines) && (anchor < 0 || firstBlock < anchor) {
				insertAt = firstBlock
			}
		}
	}
	for i := 0; i <= len(lines); i++ {
		if i == insertAt {
			out = append(out, sp.pair()...)
		}
		if i < len(lines) && !drop[i] {
			out = append(out, lines[i])
		}
	}
	return out, next, report, dropped
}
