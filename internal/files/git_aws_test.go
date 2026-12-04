package files_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/testenv"
)

const credential = "[credential \"https://github.com\"]\n\thelper = !gh auth git-credential\n"

func includeIfBlock(scope string) string {
	return "\n# athome\n[includeIf \"gitdir:~/" + scope + "/\"]\n\tpath = ~/.gitconfig-" + scope + "\n"
}

var gitBlocks = includeIfBlock("personal") + includeIfBlock("work") + includeIfBlock("sidebiz")

func TestGitAppend(t *testing.T) {
	f := newFx(t)
	f.write(".gitconfig", credential)
	f.sync()
	f.assertFile(".gitconfig", credential+"\n[user]\n"+gitBlocks)
	tg := f.state().Targets[".gitconfig"]
	if !tg.UserAdded {
		t.Errorf("state = %+v, want userAdded", tg)
	}
	for _, scope := range []string{"personal", "work", "sidebiz"} {
		if tg.IncludeIf[scope] != "added" {
			t.Errorf("includeIf[%s] = %q, want added", scope, tg.IncludeIf[scope])
		}
	}
}

func TestGitMissing(t *testing.T) {
	f := newFx(t)
	f.sync()
	f.assertFile(".gitconfig", "[user]\n"+gitBlocks)
	if !f.state().Targets[".gitconfig"].Created {
		t.Errorf("state = %+v, want created", f.state().Targets[".gitconfig"])
	}
}

func TestGitLegacyBlocks(t *testing.T) {
	for name, indent := range map[string]string{"tab": "\t", "spaces": "    "} {
		t.Run(name, func(t *testing.T) {
			f := newFx(t)
			in := "[user]\n\temail = p@example.org\n"
			for _, scope := range []string{"personal", "work", "sidebiz"} {
				in += "\n[includeIf \"gitdir:~/" + scope + "/\"]\n" + indent + "path = ~/.gitconfig-" + scope + "\n"
			}
			f.write(".gitconfig", in)
			f.sync()
			f.assertFile(".gitconfig", in)
			inc := f.state().Targets[".gitconfig"].IncludeIf
			if len(inc) != 3 {
				t.Errorf("%d includeIf entries, want 3: %v", len(inc), inc)
			}
			for scope, got := range inc {
				if got != "legacy" {
					t.Errorf("includeIf[%s] = %q, want legacy", scope, got)
				}
			}
		})
	}
}

func TestGitIdempotent(t *testing.T) {
	f := newFx(t)
	f.write(".gitconfig", credential)
	f.sync()
	once := f.read(".gitconfig")
	f.sync()
	f.assertFile(".gitconfig", once)
}

func TestGitIdentity(t *testing.T) {
	git := need(t, "git")
	testenv.IsolateGit(t)
	f := newFx(t)
	f.write(".gitconfig", "[user]\n\temail = pre@example.org\n")
	f.write(".gitconfig-work", "[user]\n\temail = w@example.org\n")
	f.sync()
	if err := os.MkdirAll(f.path("work/r"), 0o755); err != nil {
		t.Fatal(err)
	}
	g := func(args ...string) string {
		cmd := exec.Command(git, args...)
		cmd.Env = append(os.Environ(), "HOME="+f.home, "XDG_CONFIG_HOME="+f.path(".config"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	g("-C", f.path("work/r"), "init", "-q")
	if got := g("-C", f.path("work/r"), "config", "user.email"); got != "w@example.org" {
		t.Errorf("user.email in ~/work/r = %q, want w@example.org", got)
	}
}

func TestAWSKeyExists(t *testing.T) {
	f := newFx(t)
	f.write(awsFragment, awsWanted)
	f.write(".aws/config", "[default]\nregion = us-east-1\n")
	f.sync()
	f.assertFile(".aws/config", "[default]\nregion = us-east-1\noutput = json\n"+
		awsSection("profile work")+awsSection("profile personal")+awsSection("profile sidebiz"))
	added := f.state().Targets[".aws/config"].Added
	if !contains(added, "default/output") || contains(added, "default/region") {
		t.Errorf("added = %q: want default/output recorded and default/region not", added)
	}
}

func TestAWSSectionMissing(t *testing.T) {
	f := newFx(t)
	f.write(awsFragment, awsWanted)
	in := "[default]\nregion = eu-west-1\noutput = json\n"
	f.write(".aws/config", in)
	f.sync()
	f.assertFile(".aws/config", in+awsSection("profile work")+awsSection("profile personal")+awsSection("profile sidebiz"))
	if added := f.state().Targets[".aws/config"].Added; !contains(added, "profile work/region") || !contains(added, "profile work/output") {
		t.Errorf("added = %q", added)
	}
}

func TestAWSKeyInSection(t *testing.T) {
	f := newFx(t)
	f.write(awsFragment, awsWanted)
	f.write(".aws/config", "[profile work]\nregion = us-east-1\n# note\n\n[x]\n")
	f.sync()
	f.assertFile(".aws/config", "[profile work]\nregion = us-east-1\noutput = json\n# note\n\n[x]\n"+
		awsSection("default")+awsSection("profile personal")+awsSection("profile sidebiz"))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
