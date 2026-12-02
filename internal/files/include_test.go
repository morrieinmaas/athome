package files_test

import (
	"os"
	"strings"
	"testing"
)

func TestIncludeEmpty(t *testing.T) {
	cases := []struct{ name, target, in string }{
		{"empty zshrc", ".zshrc", ""},
		{"missing zshrc", ".zshrc", "\x00missing"},
		{"empty ssh", ".ssh/config", ""},
		{"missing ssh", ".ssh/config", "\x00missing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFx(t)
			if c.in != "\x00missing" {
				f.write(c.target, c.in)
			}
			f.sync()
			f.assertFile(c.target, pair(c.target))
		})
	}
}

func TestMissingFileIsCreated(t *testing.T) {
	f := newFx(t)
	f.sync()
	if !f.state().Targets[".zshrc"].Created {
		t.Errorf("state .zshrc = %+v, want created", f.state().Targets[".zshrc"])
	}
	for target := range includeLine {
		if target == ".ssh/config" {
			continue
		}
		f.assertFile(target, pair(target))
	}
}

func TestCreatedFileMode(t *testing.T) {
	f := newFx(t)
	f.sync()
	if got := f.mode(".ssh/config"); got != 0o600 {
		t.Errorf(".ssh/config created with %v, want 0600", got)
	}
	if got := f.mode(".zshrc"); got != 0o644 {
		t.Errorf(".zshrc created with %v, want 0644", got)
	}
}

func TestIncludeTop(t *testing.T) {
	f := newFx(t)
	in := "export A=1\n\n  # indented comment\neval \"$(tool init zsh)\"\n"
	f.write(".zshrc", in)
	f.sync()
	f.assertFile(".zshrc", pair(".zshrc")+in)
}

func TestIncludeSSHAboveHost(t *testing.T) {
	f := newFx(t)
	f.write(".ssh/config", "# mine\nHost a\n    User me\nMatch all\n")
	f.sync()
	f.assertFile(".ssh/config", "# mine\n"+pair(".ssh/config")+"Host a\n    User me\nMatch all\n")
}

func TestIncludeSSHHostEquals(t *testing.T) {
	f := newFx(t)
	in := "Host=x\n    User y\n"
	f.write(".ssh/config", in)
	f.sync()
	f.assertFile(".ssh/config", pair(".ssh/config")+in)
}

func TestIncludeNoTrailingNewline(t *testing.T) {
	f := newFx(t)
	f.write(".zshrc", "export A=1")
	f.sync()
	f.assertFile(".zshrc", pair(".zshrc")+"export A=1\n")
}

func TestIncludeDuplicate(t *testing.T) {
	f := newFx(t)
	p := pair(".zshrc")
	f.write(".zshrc", p+"x\n"+p)
	f.sync()
	f.assertFile(".zshrc", p+"x\n")
}

func TestIncludeMoved(t *testing.T) {
	for _, target := range []string{".zshrc", ".config/git/config", ".config/tmux/tmux.conf"} {
		t.Run(target, func(t *testing.T) {
			f := newFx(t)
			in := "x\n" + pair(target)
			f.write(target, in)
			f.sync()
			f.assertFile(target, in)
		})
	}
}

func TestSSHIncludeBelowHost(t *testing.T) {
	f := newFx(t)
	f.write(".ssh/config", "Host a\n    User me\nInclude athome/*.conf\n")
	f.sync()
	f.assertFile(".ssh/config", pair(".ssh/config")+"Host a\n    User me\n")
}

func TestIncludeSpellings(t *testing.T) {
	f := newFx(t)
	same := []string{
		"source ~/.zsh/athome.zsh\n",
		"source $HOME/.zsh/athome.zsh\n",
		"source " + f.home + "/.zsh/athome.zsh\n", // the spec's /home/u: the user's absolute home
	}
	for _, in := range same {
		f.write(".zshrc", in)
		f.sync()
		// Recognised, not duplicated; the unguarded line gets a [[ -f ]] guard.
		f.assertFile(".zshrc", includeLine[".zshrc"]+"\n")
	}
	// A fresh home: the spellings above left the include state at legacy.
	g := newFx(t)
	quoted := "source \"~/.zsh/athome.zsh\"\n"
	g.write(".zshrc", quoted)
	g.sync()
	g.assertFile(".zshrc", pair(".zshrc")+quoted)
}

func TestIncludeZshenv(t *testing.T) {
	f := newFx(t)
	f.write(".zshenv", "")
	f.sync()
	f.assertFile(".zshenv", "# athome\n[[ -f \"$HOME/.zsh/athome-env.zsh\" ]] && source \"$HOME/.zsh/athome-env.zsh\"\n")
}

func TestIncludeCRLF(t *testing.T) {
	f := newFx(t)
	f.write(".zshrc", "a\r\nb\r\n")
	f.sync()
	f.assertFile(".zshrc", "# athome\r\n"+includeLine[".zshrc"]+"\r\na\r\nb\r\n")
}

func TestIncludeUnicode(t *testing.T) {
	f := newFx(t)
	in := "# büro-π ✓\n"
	f.write(".zshrc", in)
	f.sync()
	f.assertFile(".zshrc", pair(".zshrc")+in)
}

func TestIncludeLarge(t *testing.T) {
	f := newFx(t)
	in := strings.Repeat("# x\n", 1<<18) // 1 MiB
	f.write(".zshrc", in)
	f.sync()
	f.assertFile(".zshrc", pair(".zshrc")+in)
}

func TestIncludeMode(t *testing.T) {
	f := newFx(t)
	f.writeMode(".ssh/config", "Host a\n", 0o600)
	f.writeMode(".aws/config", "[default]\nregion = us-east-1\n", 0o600)
	f.write(awsFragment, awsWanted) // makes the sync rewrite ~/.aws/config
	f.writeMode(".zshrc", "x\n", 0o640)
	f.sync()
	for rel, want := range map[string]os.FileMode{".ssh/config": 0o600, ".aws/config": 0o600, ".zshrc": 0o640} {
		if got := f.mode(rel); got != want {
			t.Errorf("%s mode = %v, want %v", rel, got, want)
		}
	}
	if !strings.Contains(f.read(".aws/config"), "output = json") {
		t.Errorf("the aws file was not rewritten, so its mode proves nothing:\n%s", f.read(".aws/config"))
	}
}

func TestSymlinkTarget(t *testing.T) {
	f := newFx(t)
	f.write("dotfiles/zshrc", "x\n")
	if err := os.Symlink(f.path("dotfiles/zshrc"), f.path(".zshrc")); err != nil {
		t.Fatal(err)
	}
	f.sync()
	fi, err := os.Lstat(f.path(".zshrc"))
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf(".zshrc is no longer a link: %v %v", fi, err)
	}
	f.assertFile("dotfiles/zshrc", pair(".zshrc")+"x\n")
}

func TestGhosttyOverride(t *testing.T) {
	const report = "ghostty: font-size in config is overridden by athome; move it to ~/.config/ghostty/local"
	athome := "font-size = 12\nconfig-file = ?theme\nconfig-file = ?local\n"

	f := newFx(t)
	f.write(".config/ghostty/athome", athome)
	f.write(".config/ghostty/config", "font-size = 14\n")
	f.sync()
	f.assertFile(".config/ghostty/config", pair(".config/ghostty/config")+"font-size = 14\n")
	if !hasReport(f.state(), report) {
		t.Errorf("reports = %q, want %q", f.state().Reports, report)
	}

	g := newFx(t)
	g.write(".config/ghostty/athome", athome)
	g.write(".config/ghostty/config", "theme = x\n")
	g.sync()
	for _, r := range g.state().Reports {
		if strings.HasPrefix(r, "ghostty:") {
			t.Errorf("unexpected ghostty report %q for a key athome does not set", r)
		}
	}
}
