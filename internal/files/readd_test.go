package files_test

import (
	"bytes"
	"strings"
	"testing"
)

const stateWith = `{"version": 1, "targets": {".zshrc": {"include": "INCLUDE", "created": false}}}`

func (f *fx) zshState(include string) {
	f.setState(strings.Replace(stateWith, "INCLUDE", include, 1))
}

const prompt = "athome's include line is gone. Add it back? [Y/n]"

func TestReaddLegacy(t *testing.T) {
	f := newFx(t)
	f.zshState("legacy")
	f.write(".zshrc", "x\n")
	var out bytes.Buffer
	f.sync(answers("\n", &out))
	f.assertFile(".zshrc", pair(".zshrc")+"x\n")
	if !strings.Contains(out.String(), prompt) {
		t.Errorf("no prompt in %q", out.String())
	}

	g := newFx(t)
	g.zshState("legacy")
	g.write(".zshrc", "x\n")
	g.sync()
	g.assertFile(".zshrc", "x\n")
	if !hasReport(g.state(), "include removed: .zshrc") {
		t.Errorf("reports = %q", g.state().Reports)
	}
}

func TestReaddNever(t *testing.T) {
	f := newFx(t)
	f.zshState("never")
	f.write(".zshrc", "x\n")
	var out bytes.Buffer
	f.sync(func(e *filesEnv) { e.Stdout = &out })
	f.assertFile(".zshrc", pair(".zshrc")+"x\n")
	if got := f.state().Targets[".zshrc"].Include; got != "added" {
		t.Errorf("state include = %q, want added", got)
	}
	if out.Len() != 0 {
		t.Errorf("a never include is added without a prompt, got %q", out.String())
	}
}

func TestReaddAskedYes(t *testing.T) {
	f := newFx(t)
	f.zshState("added")
	f.write(".zshrc", "x\n")
	var out bytes.Buffer
	f.sync(answers("\n", &out))
	f.assertFile(".zshrc", pair(".zshrc")+"x\n")
	if !strings.Contains(out.String(), prompt) {
		t.Errorf("no prompt in %q", out.String())
	}
}

func TestReaddAskedNo(t *testing.T) {
	f := newFx(t)
	f.zshState("added")
	f.write(".zshrc", "x\n")
	var out bytes.Buffer
	f.sync(answers("n\n", &out))
	f.assertFile(".zshrc", "x\n")
	if got := f.state().Targets[".zshrc"].Include; got != "declined" {
		t.Errorf("state include = %q, want declined", got)
	}
	var again bytes.Buffer
	f.sync(answers("n\n", &again))
	if strings.Contains(again.String(), "Add it back") {
		t.Errorf("a declined include was asked again: %q", again.String())
	}
	f.assertFile(".zshrc", "x\n")
}

func TestReaddNonInteractive(t *testing.T) {
	f := newFx(t)
	f.zshState("added")
	f.write(".zshrc", "x\n")
	f.sync()
	f.assertFile(".zshrc", "x\n")
	if !hasReport(f.state(), "include removed: .zshrc") {
		t.Errorf("reports = %q", f.state().Reports)
	}
}

func TestReaddYesKeepsDeclined(t *testing.T) {
	f := newFx(t)
	f.zshState("declined")
	f.write(".zshrc", "x\n")
	var out bytes.Buffer
	f.sync(answers("", &out), func(e *filesEnv) { e.Yes = true })
	f.assertFile(".zshrc", "x\n")
	if got := f.state().Targets[".zshrc"].Include; got != "declined" {
		t.Errorf("state include = %q, want declined", got)
	}
}

func TestReaddFlag(t *testing.T) {
	f := newFx(t)
	f.zshState("declined")
	f.write(".zshrc", "x\n")
	f.sync(func(e *filesEnv) { e.ReaddIncludes = true })
	f.assertFile(".zshrc", pair(".zshrc")+"x\n")
	if got := f.state().Targets[".zshrc"].Include; got != "added" {
		t.Errorf("state include = %q, want added", got)
	}
}
