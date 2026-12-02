package files

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	zshHeader = "# ~/.zshrc — managed by chezmoi"
	sshHeader = "# ~/.ssh/config — managed by chezmoi"
	stopgap   = "# athome: pre-bootstrap stopgap"
)

var githubHost = regexp.MustCompile(`^Host[ \t]+github\.com\s*$`)

// loadLegacy reads the old bodies chezmoi renders to
// ~/.config/athome/files/legacy/<kind>/v<N>.
func loadLegacy(home, kind string) [][]string {
	if kind == "" {
		return nil
	}
	paths, _ := filepath.Glob(filepath.Join(home, ".config", "athome", "files", "legacy", kind, "v*"))
	sort.Strings(paths)
	var out [][]string
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil {
			out = append(out, parse(b).lines)
		}
	}
	return out
}

// dropLCS marks the lines of lines[lo..hi] that the closest old body accounts
// for, matched in order (a longest common subsequence), so a line the user put
// inside the old body stays even when its text matches an athome line elsewhere.
func dropLCS(lines []string, lo, hi int, old [][]string, drop []bool) {
	r := hi - lo + 1
	best := -1
	var pick []int
	for _, ver := range old {
		m := len(ver)
		L := make([][]int, r+2)
		for i := range L {
			L[i] = make([]int, m+2)
		}
		for i := r; i >= 1; i-- {
			for j := m; j >= 1; j-- {
				switch {
				case bare(lines[lo+i-1]) == ver[j-1]:
					L[i][j] = L[i+1][j+1] + 1
				case L[i+1][j] >= L[i][j+1]:
					L[i][j] = L[i+1][j]
				default:
					L[i][j] = L[i][j+1]
				}
			}
		}
		if L[1][1] <= best {
			continue
		}
		best, pick = L[1][1], pick[:0]
		for i, j := 1, 1; i <= r && j <= m; {
			switch {
			case bare(lines[lo+i-1]) == ver[j-1]:
				pick = append(pick, lo+i-1)
				i++
				j++
			case L[i+1][j] >= L[i][j+1]:
				i++
			default:
				j++
			}
		}
	}
	for _, i := range pick {
		drop[i] = true
	}
}

// legacyZsh drops the old whole-file ~/.zshrc body and the stopgap line. anchor
// is where the old body started, -1 when there was none.
func legacyZsh(lines []string, old [][]string, drop []bool) (anchor int, dropped bool) {
	anchor = -1
	hs := indexPrefix(lines, 0, zshHeader)
	if hs >= 0 {
		he := len(lines) - 1
		for i := hs + 1; i < len(lines); i++ {
			if strings.Contains(lines[i], `source "$HOME/.zshrc.local"   # legacy path`) {
				he = i
				break
			}
		}
		if hs > 0 && strings.HasPrefix(lines[hs-1], "#!") {
			hs--
		}
		dropLCS(lines, hs, he, old, drop)
		anchor = hs
	}
	for i, l := range lines {
		if strings.HasSuffix(bare(l), stopgap) {
			drop[i] = true
		}
	}
	return anchor, slices.Contains(drop, true)
}

// legacySSH drops the old whole-file ~/.ssh/config body and the github.com
// seed blocks. anchor is where the old body started, -1 for none.
func legacySSH(lines []string, old [][]string, drop []bool) (anchor int, dropped bool) {
	anchor = -1
	if hs, he := oldSSHBody(lines); hs >= 0 {
		dropLCS(lines, hs, he, old, drop)
		keepUserHosts(lines, drop, hs, he)
		keepHostsWithUserOptions(lines, drop, hs, he)
		anchor = hs
	}
	dropSSHSeeds(lines, drop)
	return anchor, slices.Contains(drop, true)
}

// oldSSHBody is the line range of the old athome body: the header through the
// end of its github.com block. hs is -1 when there is none.
func oldSSHBody(lines []string) (hs, he int) {
	if hs = indexPrefix(lines, 0, sshHeader); hs < 0 {
		return -1, 0
	}
	for i := hs + 1; i < len(lines); i++ {
		if githubHost.MatchString(lines[i]) {
			for he = i; he+1 < len(lines) && indented.MatchString(lines[he+1]); he++ {
			}
			return hs, he
		}
	}
	return -1, 0
}

// keepUserHosts: a Host block the user added keeps every option.
func keepUserHosts(lines []string, drop []bool, hs, he int) {
	host := -1
	for i := hs; i <= he; i++ {
		if isBlock(lines[i]) {
			host = -1
			if !drop[i] {
				host = i
			}
		} else if host >= 0 && indented.MatchString(lines[i]) {
			drop[i] = false
		}
	}
}

// keepHostsWithUserOptions: an option the user added under an old athome Host
// keeps that Host line.
func keepHostsWithUserOptions(lines []string, drop []bool, hs, he int) {
	host := -1
	for i := hs; i <= he; i++ {
		if isBlock(lines[i]) {
			host = i
		} else if !drop[i] && host >= 0 && indented.MatchString(lines[i]) {
			drop[host] = false
		}
	}
}

// dropSSHSeeds drops the github.com blocks bootstrap and run_before_00 appended.
func dropSSHSeeds(lines []string, drop []bool) {
	for i := range lines {
		if drop[i] || !isSeed(lines[i]) || i+1 >= len(lines) || !githubHost.MatchString(lines[i+1]) {
			continue
		}
		if i > 0 && blank(lines[i-1]) && !drop[i-1] {
			drop[i-1] = true
		}
		drop[i], drop[i+1] = true, true
		for j := i + 2; j < len(lines) && indented.MatchString(lines[j]); j++ {
			drop[j] = true
		}
	}
}

func isSeed(l string) bool {
	return strings.HasPrefix(l, "# === seeded by scripts/lib/ssh.sh") || strings.HasPrefix(l, "# === chezmoi run_before_00 seed")
}

func indexPrefix(lines []string, from int, prefix string) int {
	for i := from; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], prefix) {
			return i
		}
	}
	return -1
}
