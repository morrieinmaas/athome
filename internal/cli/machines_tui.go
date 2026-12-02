package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/morrieinmaas/athome/internal/machines"
	"github.com/morrieinmaas/athome/internal/tui"
)

// Seams for tests: the machine operations (which reach over ssh).
var (
	machinesAdd    = machines.Add
	machinesSync   = machines.Sync
	machinesRemove = machines.Remove
)

// machinesInfo is what the machines screen shows: the inventory, the tag a new
// machine gets and the add form's default user. An inventory that cannot be
// read is reported on the screen.
func machinesInfo(home string) tui.MachinesInfo {
	info := tui.MachinesInfo{User: os.Getenv("USER")}
	if v := strings.TrimPrefix(Version, "v"); plainVersion.MatchString(v) {
		info.Tag = "v" + v
	}
	if home == "" {
		return info
	}
	ms, err := machines.Load(home)
	if err != nil {
		info.Err = fmt.Sprintf("athome machines: %v", err)
		return info
	}
	for _, m := range ms {
		info.Rows = append(info.Rows, tui.MachineRow{Name: m.Name, Host: m.Address(), State: fmt.Sprintf("%s · %d repos", m.Scope, len(m.Repos))})
	}
	return info
}

// runMachineAction runs the action the machines screen chose plainly, so ssh,
// gh login and the notes use the terminal once the screen has exited.
func runMachineAction(ctx context.Context, home string, res tui.MachinesResult, stdout, stderr io.Writer) int {
	d := machineDeps(home, stdout, stderr)
	var err error
	switch res.Action {
	case "add":
		err = machinesAdd(ctx, d, res.Machine)
	case "sync":
		err = machinesSync(ctx, d, res.Name, false)
	case "sync all":
		err = machinesSync(ctx, d, "", true)
	case "remove":
		err = machinesRemove(ctx, d, res.Name, false)
	}
	if err != nil {
		return report(stderr, "athome machine", err)
	}
	return exitOK
}
