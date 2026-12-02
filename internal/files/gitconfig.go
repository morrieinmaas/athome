package files

import "strings"

var gitScopes = []string{"personal", "work", "sidebiz"}

func includeIfHeader(scope string) string { return `[includeIf "gitdir:~/` + scope + `/"]` }

func isHeader(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "[") }

// userSection is the line of the last [user] header, -1 for none.
func userSection(lines []string) int {
	user := -1
	for i, l := range lines {
		if strings.EqualFold(strings.TrimSpace(l), "[user]") {
			user = i
		}
	}
	return user
}

// applyGit appends, per scope, the marked includeIf block that gives the
// per-directory identity, unless one already sits after [user]. A missing
// [user] is added first, so a later `git config --global user.email` lands
// above the blocks and the identities still win inside their trees.
func applyGit(lines []string, cr string, t Target) ([]string, Target) {
	user := userSection(lines)
	if t.IncludeIf == nil {
		t.IncludeIf = map[string]string{}
	}
	var todo []string
	for _, scope := range gitScopes {
		at := -1
		for i, l := range lines {
			if strings.HasPrefix(strings.TrimSpace(l), includeIfHeader(scope)) {
				at = i
			}
		}
		switch {
		case user >= 0 && at > user:
			t.IncludeIf[scope] = "legacy"
			if isMarker(lines[at-1]) {
				t.IncludeIf[scope] = "added"
			}
		case t.IncludeIf[scope] == "" || t.IncludeIf[scope] == "never":
			todo = append(todo, scope)
		}
	}
	if len(todo) == 0 {
		return lines, t
	}
	out := append([]string(nil), lines...)
	if user < 0 {
		out = appendChunk(out, cr, "[user]")
		t.UserAdded = true
	}
	for _, scope := range todo {
		out = appendChunk(out, cr, marker, includeIfHeader(scope), "\tpath = ~/.gitconfig-"+scope)
		t.IncludeIf[scope] = "added"
	}
	return out, t
}
