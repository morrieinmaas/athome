package files_test

import (
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
)

// TOML, INI and bat: tables, sections, flags.

func TestBatQuotedArgument(t *testing.T) {
	f := newFx(t)
	const in = "--map-syntax \"a b:Go\"\n--map-syntax \"a c:Go\"\n"
	f.wantMerge(batCfg, batFr, in, "--style=x\n", "", in+"--style=x\n")
}

func TestTOMLTableDefinedElsewhereClashesForThatKeyOnly(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "a.x = 1\n", "ok = 1\n[a]\ny = 2\n", "", "a.x = 1\nok = 1\n")
	f.wantReport("kept your value: /a/y")

	g := newFx(t)
	g.wantMerge(starship, starshipFr, "a = {x = 1}\n", "ok = 1\n[a]\ny = 2\n", "", "a = {x = 1}\nok = 1\n")
}

func TestINIContinuationLineIsUnparsable(t *testing.T) {
	f := newFx(t)
	const in = "[s]\na = line1\n  line2\n"
	f.wantMerge(matter, matterFr, in, "[s]\nb = 2\n", "", in)
	f.wantReport("could not parse: " + matter)
}

func TestTOMLEmptyTableThenAScalarIsKept(t *testing.T) {
	f := newFx(t)
	f.wantMerge(starship, starshipFr, "[a]\n", "a = 1\n", "", "[a]\n")
	f.wantReport("kept your value: /a")
}

func TestTOMLArrayTableSurvivesTeardown(t *testing.T) {
	f := newFx(t)
	const in = "[[aliases]]\nx = 1\n"
	f.wantMerge(starship, starshipFr, in, "b = 2\n", "", "b = 2\n"+in)
	if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
	f.assertFile(starship, in)
}

func TestINIRepeatedSectionIsUnparsable(t *testing.T) {
	f := newFx(t)
	const in = "[s]\na = 1\n[s]\nb = 2\n"
	f.wantMerge(matter, matterFr, in, "[t]\nc = 3\n", "", in)
	f.wantReport("could not parse: " + matter)
}
