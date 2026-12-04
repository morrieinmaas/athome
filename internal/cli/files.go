package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/morrieinmaas/athome/internal/files"
	"github.com/morrieinmaas/athome/internal/steps"
)

// exitLockTimeout is `athome files sync` when another run holds the lock.
const exitLockTimeout = 75

func runFiles(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "sync" {
		fmt.Fprint(stderr, "Usage: athome files sync [--non-interactive] [--yes] [--readd-includes]\n")
		return exitUsage
	}
	fs := flag.NewFlagSet("athome files sync", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	nonInter := fs.Bool("non-interactive", false, "never prompt")
	yes := fs.Bool("yes", false, "answer prompts with their default")
	readd := fs.Bool("readd-includes", false, "add include lines you declined")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		fmt.Fprint(stderr, "Usage: athome files sync [--non-interactive] [--yes] [--readd-includes]\n")
		return exitUsage
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(stderr, "athome files: %v\n", err)
		return exitError
	}
	err = files.Sync(context.Background(), files.Env{
		Home: home, Interactive: isInteractive(*nonInter, stdinIsTTY()), Yes: *yes, ReaddIncludes: *readd,
		Stdin: os.Stdin, Stdout: stdout,
		MigrateInput: func(ctx context.Context) (files.MigrateInput, error) {
			return steps.FilesMigrateInput(ctx, newRunner(), home)
		},
	})
	switch {
	case errors.Is(err, files.ErrLockTimeout):
		fmt.Fprintf(stderr, "athome files: %v\n", err)
		return exitLockTimeout
	case err != nil:
		fmt.Fprintf(stderr, "athome files: %v\n", err)
		return exitError
	}
	return exitOK
}
