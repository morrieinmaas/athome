package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/morrieinmaas/athome/internal/steps"
)

// notifyContext is a seam for tests.
var notifyContext = notifyRecording

// exit ends the process; tests replace it.
var exit = os.Exit

// firedSignal is the number of the signal that last cancelled a notifyRecording context.
var firedSignal atomic.Int32

// notifyRecording is signal.NotifyContext that also records which signal fired,
// so the exit status can be 128 plus its number.
func notifyRecording(parent context.Context, sigs ...os.Signal) (context.Context, context.CancelFunc) {
	firedSignal.Store(0)
	ctx, cancel := context.WithCancel(parent)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, sigs...)
	go func() {
		select {
		case sig := <-ch:
			if n, ok := sig.(syscall.Signal); ok {
				firedSignal.Store(int32(n))
			}
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, func() { signal.Stop(ch); cancel() }
}

// interruptCode is the exit status of an interrupted run: 128 plus the number
// of the signal that stopped it, 130 (Ctrl-C) when it was a key.
func interruptCode() int {
	if n := firedSignal.Load(); n != 0 {
		return exitSignalBase + int(n)
	}
	return exitInterrupted
}

const (
	// exitSignalBase plus a signal number is the status of a run that signal ended.
	exitSignalBase = 128
	// exitInterrupted is the status bash gives a run ended by Ctrl-C (128 + SIGINT).
	exitInterrupted = exitSignalBase + int(syscall.SIGINT)
)

// bindCancel makes a signal at an open prompt abort the run like bash, instead of
// taking the prompt's default: it cleans up and exits 130.
func bindCancel(ctx context.Context, env *steps.Env, stderr io.Writer) {
	if env.Ask == nil {
		return
	}
	env.Ask.Done = ctx.Done()
	env.Ask.OnCancel = func() {
		fmt.Fprint(stderr, "\nathome: interrupted\n")
		env.RunCleanup()
		exit(interruptCode())
	}
}
