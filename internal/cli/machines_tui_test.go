package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morrieinmaas/athome/internal/machines"
	"github.com/morrieinmaas/athome/internal/tui"
)

type machineCalls struct{ calls []string }

// machinesSandbox makes the home screen pick the machines screen's result res.
func machinesSandbox(t *testing.T, res tui.MachinesResult) (*machineCalls, *tui.MachinesInfo) {
	t.Helper()
	home, _ := tuiSandbox(t)
	chez := filepath.Join(home, ".config", "chezmoi")
	os.MkdirAll(chez, 0o755)
	os.WriteFile(filepath.Join(chez, "chezmoi.toml"), []byte("[data]\n  machineType = \"work\"\n"), 0o644)
	if err := machines.Save(home, []machines.Machine{{Name: "box", Scope: "work/x", Target: "h", User: "u", Port: 22, Athome: "v0.1.0"}}); err != nil {
		t.Fatal(err)
	}
	c := &machineCalls{}
	info := &tui.MachinesInfo{}
	oldAdd, oldSync, oldRm, oldHome := machinesAdd, machinesSync, machinesRemove, runHome
	t.Cleanup(func() { machinesAdd, machinesSync, machinesRemove, runHome = oldAdd, oldSync, oldRm, oldHome })
	runHome = func(_ context.Context, _ io.Reader, _ io.Writer, _ tui.HomeInfo, i tui.MachinesInfo) (tui.HomeResult, error) {
		*info = i
		return tui.HomeResult{Choice: "machines", Machines: res}, nil
	}
	machinesAdd = func(_ context.Context, _ machines.Deps, m machines.Machine) error {
		c.calls = append(c.calls, "add "+m.Name+" "+m.Athome)
		return nil
	}
	machinesSync = func(_ context.Context, _ machines.Deps, name string, all bool) error {
		c.calls = append(c.calls, "sync "+name+" "+map[bool]string{true: "all", false: "one"}[all])
		return nil
	}
	machinesRemove = func(_ context.Context, _ machines.Deps, name string, force bool) error {
		c.calls = append(c.calls, "remove "+name+" "+map[bool]string{true: "force", false: "safe"}[force])
		return nil
	}
	return c, info
}

func TestMachinesScreenDispatch(t *testing.T) {
	for _, c := range []struct {
		res  tui.MachinesResult
		want string
	}{
		{tui.MachinesResult{Action: "add", Machine: machines.Machine{Name: "n", Athome: "v1.0.0"}}, "add n v1.0.0"},
		{tui.MachinesResult{Action: "sync", Name: "box"}, "sync box one"},
		{tui.MachinesResult{Action: "sync all"}, "sync  all"},
		{tui.MachinesResult{Action: "remove", Name: "box"}, "remove box safe"},
	} {
		calls, info := machinesSandbox(t, c.res)
		if code, _, _ := run2(); code != 0 {
			t.Fatalf("%s: exit %d", c.want, code)
		}
		if len(calls.calls) != 1 || calls.calls[0] != c.want {
			t.Errorf("calls = %v, want %q", calls.calls, c.want)
		}
		if len(info.Rows) != 1 || info.Rows[0] != (tui.MachineRow{Name: "box", Host: "u@h", State: "work/x · 0 repos"}) {
			t.Errorf("info = %+v", info)
		}
	}
}

func TestMachinesScreenErrorExits1(t *testing.T) {
	machinesSandbox(t, tui.MachinesResult{Action: "sync", Name: "box"})
	machinesSync = func(context.Context, machines.Deps, string, bool) error { return io.ErrUnexpectedEOF }
	if code, _, errOut := run2(); code != 1 || !strings.Contains(errOut, "unexpected EOF") {
		t.Errorf("exit %d err %q", code, errOut)
	}
}
