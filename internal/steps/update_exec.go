package steps

import (
	"os"
	"syscall"
)

// updateReexecEnv marks the process athome update re-executes into the freshly
// installed binary; it stops a binary that reports the wrong version from updating forever.
const updateReexecEnv = "ATHOME_UPDATE_REEXEC"

// fromHomeEnv tells the new binary the update was started from the home screen,
// so it returns there when the update is done.
const fromHomeEnv = "ATHOME_FROM_HOME"

func reexecEnviron(base []string, fromHome bool) []string {
	base = append(base, updateReexecEnv+"=1")
	if fromHome {
		base = append(base, fromHomeEnv+"=1")
	}
	return base
}

func execBinary(path string, argv []string, fromHome bool) error {
	return syscall.Exec(path, argv, reexecEnviron(os.Environ(), fromHome))
}
