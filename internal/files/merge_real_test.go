package files

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Every fragment the repo ships merges into an empty file and gives its own
// values back, and a second merge changes nothing.
func TestShippedFragmentsMerge(t *testing.T) {
	for _, sp := range mergeSpecs {
		src := filepath.Join("..", "..", "home", "dot_config", "athome", "files", filepath.Base(filepath.Dir(sp.frag)), filepath.Base(sp.frag))
		frag, err := os.ReadFile(src)
		if err != nil {
			continue // a template: rendered by chezmoi, covered by the e2e run
		}
		t.Run(sp.rel, func(t *testing.T) {
			want, err := sp.c.leaves(frag)
			if err != nil {
				t.Fatalf("fragment does not parse: %v", err)
			}
			m, err := mergeKeys(sp.c, nil, want, nil, nil)
			if err != nil {
				t.Fatalf("merge into an empty file: %v", err)
			}
			got, err := sp.c.leaves(m.data)
			if err != nil {
				t.Fatalf("merged file does not parse: %v\n%s", err, m.data)
			}
			if !reflect.DeepEqual(leafValues(got), leafValues(want)) {
				t.Errorf("merged values differ\n%s", m.data)
			}
			again, err := mergeKeys(sp.c, m.data, want, m.keys, m.sections)
			if err != nil || string(again.data) != string(m.data) || len(again.notes) > 0 {
				t.Errorf("second merge changed the file or reported: %v %q", err, again.notes)
			}
			back, err := mergeKeys(sp.c, m.data, nil, m.keys, m.sections)
			if left, lerr := sp.c.leaves(back.data); err != nil || lerr != nil || len(left) != 0 {
				t.Errorf("undo left %q (%v)", back.data, err)
			}
		})
	}
}
