package files_test

import (
	"os/exec"
	"strings"
	"testing"
)

// The seed comments carry an em dash; spelled as an escape here.
const (
	seedSSHLib = "# === seeded by scripts/lib/ssh.sh — the chezmoi-managed ~/.ssh/config replaces this ===\n"
	seedBefore = "# === chezmoi run_before_00 seed — overwritten by canonical config later in this same apply ===\n"
)

func (f *fx) syncZsh(in string) string {
	f.t.Helper()
	f.installLegacy("personal")
	f.write(".zshrc", in)
	f.sync()
	return f.read(".zshrc")
}

func (f *fx) syncSSH(in string) string { return f.syncSSHFor("personal", in) }

func (f *fx) syncSSHFor(machine, in string) string {
	f.t.Helper()
	f.installLegacy(machine)
	f.write(".ssh/config", in)
	f.sync()
	return f.read(".ssh/config")
}

func TestLegacyHookAnywhere(t *testing.T) {
	f := newFx(t)
	got := f.syncZsh("export A=1\nsource ~/.zsh/athome.zsh\neval \"$(x)\"\nsource ~/.zsh/athome.zsh\n")
	if want := "export A=1\n" + includeLine[".zshrc"] + "\neval \"$(x)\"\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if inc := f.state().Targets[".zshrc"].Include; inc != "legacy" {
		t.Errorf("state include = %q, want legacy", inc)
	}
}

func TestLegacyCommentedHook(t *testing.T) {
	f := newFx(t)
	got := f.syncZsh("# source ~/.zsh/athome.zsh\n")
	if want := pair(".zshrc") + "# source ~/.zsh/athome.zsh\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLegacyNamesOnly(t *testing.T) {
	alias := "alias ea='nvim ~/.zsh/athome.zsh'\n"
	f := newFx(t)
	if got, want := f.syncZsh(alias), pair(".zshrc")+alias; got != want {
		t.Errorf("alias only: got %q, want %q", got, want)
	}
	g := newFx(t)
	in := alias + "source ~/.zsh/athome.zsh\n"
	if got, want := g.syncZsh(in), alias+includeLine[".zshrc"]+"\n"; got != want {
		t.Errorf("alias plus hook: got %q, want %q", got, want)
	}
}

func TestLegacyZshBody(t *testing.T) {
	f := newFx(t)
	tail := "\n# Scaleway CLI autocomplete initialization.\neval \"$(scw autocomplete script shell=zsh)\"\n"
	got := f.syncZsh(oldZsh(t) + tail)
	if want := pair(".zshrc") + tail; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLegacyZshAbove(t *testing.T) {
	f := newFx(t)
	got := f.syncZsh("export EARLY=1\n" + oldZsh(t) + "alias late=1\n")
	if want := "export EARLY=1\n" + pair(".zshrc") + "alias late=1\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// insertAt puts text before line n (1-based) of s.
func insertAt(s string, n int, text string) string {
	lines := strings.SplitAfter(s, "\n")
	return strings.Join(lines[:n-1], "") + text + strings.Join(lines[n-1:], "")
}

func TestLegacyZshInside(t *testing.T) {
	f := newFx(t)
	got := f.syncZsh(insertAt(oldZsh(t), 50, "export MINE=1\n"))
	if want := pair(".zshrc") + "export MINE=1\n"; got != want {
		t.Errorf("single line: got %q, want %q", got, want)
	}

	zsh := need(t, "zsh")
	g := newFx(t)
	block := "for d in a b; do\n  echo $d\ndone\n"
	got = g.syncZsh(insertAt(oldZsh(t), 50, block))
	if want := pair(".zshrc") + block; got != want {
		t.Errorf("block: got %q, want %q", got, want)
	}
	if out, err := exec.Command(zsh, "-n", g.path(".zshrc")).CombinedOutput(); err != nil {
		t.Errorf("zsh -n: %v\n%s", err, out)
	}
}

func TestLegacyZshOlder(t *testing.T) {
	scw := "eval \"$(scw autocomplete script shell=zsh)\"\n"
	f := newFx(t)
	older := strings.Replace(oldZsh(t), " ssh-nudge.zsh canopy-theme.zsh", "", 1)
	if older == oldZsh(t) {
		t.Fatal("the old body no longer has the ssh-nudge source loop this test edits")
	}
	if got, want := f.syncZsh(older+scw), pair(".zshrc")+scw; got != want {
		t.Errorf("older body: got %q, want %q", got, want)
	}
	g := newFx(t)
	head := strings.Join(strings.SplitAfter(oldZsh(t), "\n")[:60], "")
	if got, want := g.syncZsh(head+"alias mine=1\n"), pair(".zshrc")+"alias mine=1\n"; got != want {
		t.Errorf("truncated body: got %q, want %q", got, want)
	}
}

func TestLegacyStopgap(t *testing.T) {
	f := newFx(t)
	in := "eval \"$(/usr/bin/mise activate zsh)\"   # athome: pre-bootstrap stopgap\neval \"$(mise activate zsh)\"\n"
	if got, want := f.syncZsh(in), pair(".zshrc")+"eval \"$(mise activate zsh)\"\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLegacySSHBody(t *testing.T) {
	f := newFx(t)
	got := f.syncSSH(oldSSH(t, "personal") + "\nHost *\n    Include config.d/*\n")
	if want := pair(".ssh/config") + "\nHost *\n    Include config.d/*\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLegacySSHSeeds(t *testing.T) {
	f := newFx(t)
	in := "Host mine\n    HostName mine.example\n" +
		"\n" + seedSSHLib + "Host github.com\n    HostName github.com\n    User git\n    IdentityFile ~/.ssh/id_ed25519\n    IdentityFile ~/.ssh/h_ed25519\n" +
		"\n" + seedBefore + "Host github.com\n    HostName github.com\n    IdentityFile ~/.ssh/h_ed25519\n"
	if got, want := f.syncSSH(in), pair(".ssh/config")+"Host mine\n    HostName mine.example\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	g := newFx(t)
	if got := g.syncSSHFor("remote", oldSSH(t, "remote")); got != pair(".ssh/config") {
		t.Errorf("old remote body: got %q, want the pair alone", got)
	}
}

func afterConfigLocal(old, add string) string {
	return strings.Replace(old, "Include config.local\n", "Include config.local\n"+add, 1)
}

func TestLegacySSHUserHost(t *testing.T) {
	f := newFx(t)
	host := "Host mine\n    HostName 192.0.2.1\n"
	if got, want := f.syncSSH(afterConfigLocal(oldSSH(t, "personal"), host)), pair(".ssh/config")+host; got != want {
		t.Errorf("user host: got %q, want %q", got, want)
	}
	g := newFx(t)
	gitlab := "Host gitlab.com\n    User git\n    IdentitiesOnly yes\n    ServerAliveInterval 60\n"
	if got, want := g.syncSSH(afterConfigLocal(oldSSH(t, "personal"), gitlab)), pair(".ssh/config")+gitlab; got != want {
		t.Errorf("host matching athome's options: got %q, want %q", got, want)
	}
}

func TestLegacySSHOption(t *testing.T) {
	f := newFx(t)
	got := f.syncSSH(oldSSH(t, "personal") + "    Port 443\n")
	if want := pair(".ssh/config") + "Host github.com\n    Port 443\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLegacySSHPlaced(t *testing.T) {
	f := newFx(t)
	got := f.syncSSH("Include config.d/*\ninclude athome/*.conf\nHost a\n    User me\nInclude athome/*.conf\n")
	if want := "Include config.d/*\ninclude athome/*.conf\nHost a\n    User me\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLegacyAllBodies(t *testing.T) {
	for _, machine := range []string{"personal", "work", "remote"} {
		for _, v := range versions(t, "ssh-config") {
			t.Run(machine+"/ssh/"+v[strings.LastIndex(v, "/")+1:], func(t *testing.T) {
				f := newFx(t)
				f.installLegacy(machine)
				f.write(".ssh/config", render(t, machine, v))
				f.sync()
				f.assertFile(".ssh/config", pair(".ssh/config"))
			})
		}
	}
	for _, v := range versions(t, "zshrc") {
		t.Run("zshrc/"+v[strings.LastIndex(v, "/")+1:], func(t *testing.T) {
			f := newFx(t)
			f.installLegacy("personal")
			f.write(".zshrc", render(t, "personal", v))
			f.sync()
			f.assertFile(".zshrc", pair(".zshrc"))
		})
	}
}

func TestLegacyIdempotent(t *testing.T) {
	zsh := []string{"", oldZsh(t), "x=1\n" + oldZsh(t) + "y=2\n", "eval \"$(scw autocomplete script shell=zsh)\"\n"}
	for i, in := range zsh {
		f := newFx(t)
		once := f.syncZsh(in)
		f.sync()
		if twice := f.read(".zshrc"); twice != once {
			t.Errorf("zsh input %d: second sync changed the file:\n%q\n%q", i, once, twice)
		}
		n := 0
		for _, l := range strings.Split(once, "\n") {
			if strings.Contains(l, "zsh/athome.zsh") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("zsh input %d: %d hook lines, want 1:\n%s", i, n, once)
		}
	}
	old := oldSSH(t, "personal")
	ssh := []string{"", old, old + "\nHost *\n    Include config.d/*\n", "Host a\n"}
	for i, in := range ssh {
		f := newFx(t)
		once := f.syncSSH(in)
		f.sync()
		if twice := f.read(".ssh/config"); twice != once {
			t.Errorf("ssh input %d: second sync changed the file:\n%q\n%q", i, once, twice)
		}
		n := 0
		for _, l := range strings.Split(once, "\n") {
			if strings.EqualFold(l, "include athome/*.conf") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("ssh input %d: %d include lines, want 1:\n%s", i, n, once)
		}
	}
}
