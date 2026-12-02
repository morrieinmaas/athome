package machines

import "testing"

func TestAddress(t *testing.T) {
	for _, c := range []struct {
		m    Machine
		want string
	}{
		{Machine{User: "u", Target: "h"}, "u@h"},
		{Machine{User: "u", Target: "h", Port: 22}, "u@h"},
		{Machine{User: "u", Target: "h", Port: 2222}, "u@h:2222"},
	} {
		if got := c.m.Address(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.m, got, c.want)
		}
	}
}
