package files_test

import (
	"testing"

	"github.com/morrieinmaas/athome/internal/files"
)

// YAML: flow style, block scalars, lists, empty maps.

func TestYAMLAdvancedIsUnparsable(t *testing.T) {
	for _, in := range []string{"a: &x 1\n", "a: *x\n", "<<: *x\n", "a: !!str 1\n"} {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, in, "b: 2\n", "", in)
		f.wantReport("could not parse: " + ghCfg)
	}
}

func TestYAMLProbes(t *testing.T) {
	t.Run("a spaced colon is one key", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "editor : vim\n", "editor: nvim\n", "", "editor : vim\n")
	})
	t.Run("quote and hash in a quoted scalar", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "a: 'it''s # x' # c\n", "a: new\n", `{"/a":"it's # x"}`, "a: new # c\n")
	})
	t.Run("nan", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "a: .nan\n", "a: 1\n", `{"/a":".nan"}`, "a: 1\n")
	})
	t.Run("a block scalar with a hash line", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "a: |\n  x\n  # kept\nb: 1\n", "b: 2\n", `{"/b":1}`, "a: |\n  x\n  # kept\nb: 2\n")
	})
	t.Run("a repeated key at depth", func(t *testing.T) {
		f := newFx(t)
		const in = "a:\n  b: 1\n  b: 2\n"
		f.wantMerge(ghCfg, ghFr, in, "c: 3\n", "", in)
		f.wantReport("could not parse: " + ghCfg)
	})
	t.Run("a repeated key in a list item", func(t *testing.T) {
		f := newFx(t)
		const in = "l:\n  - a: 1\n    a: 2\n"
		f.wantMerge(ghCfg, ghFr, in, "c: 3\n", "", in)
		f.wantReport("could not parse: " + ghCfg)
	})
}

func TestYAMLFlowStyleIsLeftAlone(t *testing.T) {
	for _, in := range []string{"a: [it's, b]\n", "a: {k: don't}\n", "a: [x, # it's\n  b]\n", "n: {x: 1}\n"} {
		f := newFx(t)
		desired := "a: [y]\n"
		if in[0] == 'n' {
			desired = "n:\n  y: 2\n"
		}
		f.write(".config/athome/files/gh/config.yml", desired)
		f.write(ghCfg, in)
		f.sync()
		f.assertFile(ghCfg, in)
	}
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "n:\n  x: {a: 1}\n", "n:\n  y: 2\n", "", "n:\n  x: {a: 1}\n")
	f.wantReport("kept your value: /n/y")
}

func TestYAMLKeepChompingIsUnparsable(t *testing.T) {
	f := newFx(t)
	const in = "n:\n  s: |+\n    hi\n\nz: 1\n"
	f.wantMerge(ghCfg, ghFr, in, "n:\n  y: 2\n", "", in)
	f.wantReport("could not parse: " + ghCfg)
}

// A list/scalar flip rewrites the entry where it is, whatever is around it.
func TestYAMLFlipInPlace(t *testing.T) {
	cases := []struct{ name, in, desired, keys, want string }{
		{"only entry of its map", "git:\n  paging:\n    - x\n", "git:\n  paging: y\n", `{"/git/paging":["x"]}`, "git:\n  paging: y\n"},
		{"flow text before it", "z: 1\nn:\n  y: [1]\n  l: x\n", "n:\n  l:\n    - a\n", `{"/n/l":"x"}`, "z: 1\nn:\n  y: [1]\n  l:\n    - a\n"},
		{"block scalar ends the file", "a: |\n  x\nb: 1", "b:\n  - q\n", `{"/b":1}`, "a: |\n  x\nb:\n  - q"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFx(t)
			f.wantMerge(ghCfg, ghFr, c.in, c.desired, c.keys, c.want)
		})
	}
}

func TestYAMLBlockScalarCommentWithAPlus(t *testing.T) {
	f := newFx(t)
	in := "a: | # c++\n  x\n"
	f.wantMerge(ghCfg, ghFr, in, "b: 2\n", "", in+"b: 2\n")
}

func TestYAMLFlipKeepsItsPlace(t *testing.T) {
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "n:\n  l: x\n  z: 1\n", "n:\n  l:\n    - a\n  z: 1\n", `{"/n/l":"x"}`, "n:\n  l:\n    - a\n  z: 1\n")
}

// A map athome emptied in one sync is filled again in a later one.
func TestEmptiedYAMLMapIsFilledInALaterSync(t *testing.T) {
	f := newFx(t)
	f.write(ghCfg, "a: 1\n")
	for _, frag := range []string{"n:\n  x: 1\n", "z: 1\n", "n:\n  y: 1\n"} {
		f.write(ghFr, frag)
		f.sync()
	}
	f.assertFile(ghCfg, "a: 1\nn:\n  y: 1\n")
	for _, r := range f.state().Reports {
		t.Errorf("report %q", r)
	}
}

// R13: a YAML key with no value is an empty map, as `{}` is in JSONC.
func TestYAMLKeyWithNoValueIsAnEmptyMap(t *testing.T) {
	t.Run("filled again after teardown", func(t *testing.T) {
		f := newFx(t)
		f.write(lazygit, "# athome\n")
		f.write(lazygitFr, "gui:\n  showIcons: true\n")
		f.sync()
		f.assertFile(lazygit, "# athome\ngui:\n  showIcons: true\n")
		if err := files.Unsync(f.home, func(p string) (string, error) { return p, nil }); err != nil {
			t.Fatal(err)
		}
		f.assertFile(lazygit, "# athome\ngui:\n")
		f.sync()
		f.assertFile(lazygit, "# athome\ngui:\n  showIcons: true\n")
	})
	t.Run("renamed after the user deleted a sibling", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(lazygit, lazygitFr, "gui:\n  theme: x\n", "gui:\n  showIcons: true\n", "", "gui:\n  theme: x\n  showIcons: true\n")
		f.write(lazygit, "gui:\n  showIcons: true\n")
		f.write(lazygitFr, "gui:\n  nerdFonts: true\n")
		f.sync()
		f.assertFile(lazygit, "gui:\n  nerdFonts: true\n")
	})
	t.Run("a value wanted where the user has none", func(t *testing.T) {
		f := newFx(t)
		f.wantMerge(ghCfg, ghFr, "editor:\n", "editor: nvim\n", "", "editor:\n")
		f.wantReport("kept your value: /editor")
	})
}

func TestYAMLBackToAnEmptyMapLeavesNoSpace(t *testing.T) {
	f := newFx(t)
	f.wantMerge(ghCfg, ghFr, "editor: nvim\n", "editor:\n", `{"/editor":"nvim"}`, "editor:\n")
}
