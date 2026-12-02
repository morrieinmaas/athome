package steps

import (
	"reflect"
	"testing"
)

// The re-exec'd binary learns it came from home through ATHOME_FROM_HOME=1,
// only when UpdateOpts.FromHome was set.
func TestReexecEnvironFromHome(t *testing.T) {
	base := []string{"A=1"}
	with := reexecEnvironFrom(append([]string{}, base...), true)
	if want := []string{"A=1", "ATHOME_UPDATE_REEXEC=1", "ATHOME_FROM_HOME=1"}; !reflect.DeepEqual(with, want) {
		t.Errorf("FromHome: got %v, want %v", with, want)
	}
	without := reexecEnvironFrom(append([]string{}, base...), false)
	for _, kv := range without {
		if kv == "ATHOME_FROM_HOME=1" {
			t.Errorf("without FromHome the environment holds %q: %v", kv, without)
		}
	}
}
