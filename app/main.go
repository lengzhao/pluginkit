package app

import (
	"context"
	"fmt"
	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/app/presets/standard"
	"io"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
)

// Main runs the default or explicitly selected bootstrap graph and exits.
// Only the host owns process streams, signals and final error reporting.
func Main() {
	os.Exit(runHost(launch.Invocation{Args: os.Args[1:], In: os.Stdin, Out: os.Stdout, Err: os.Stderr}))
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	return runHost(launch.Invocation{Args: args, Out: stdout, Err: stderr})
}
func runHost(call launch.Invocation) int {
	if call.Out == nil {
		call.Out = io.Discard
	}
	if call.Err == nil {
		call.Err = io.Discard
	}
	path, rest, help, err := parseBootstrapPrefix(call.Args)
	if err != nil {
		fmt.Fprintln(call.Err, err)
		fmt.Fprintln(call.Err, basicUsage)
		return 2
	}
	if help {
		fmt.Fprintln(call.Out, basicUsage)
		return 0
	}
	standard.Register()
	ctx, stop, received := notifyTermination(context.Background())
	defer stop()
	call.Args = rest
	return finishStartup(executeStartup(ctx, path, call), received, call.Err)
}

func finishStartup(err error, received func() bool, stderr io.Writer) int {
	code := launchExitCode(err, received)
	if code != 0 {
		fmt.Fprintln(stderr, &phaseError{phase: "operation", err: err})
	}
	return code
}

func notifySignals(parent context.Context, signals ...os.Signal) (context.Context, func(), func() bool) {
	ctx, cancel := context.WithCancel(parent)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, signals...)
	var received atomic.Bool
	var once sync.Once
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ch:
			// Release our subscription before cancellation becomes observable. Under
			// default handling, a subsequent signal can terminate an uncooperative
			// Prepare or Run; other subscribers or inherited dispositions still apply.
			signal.Stop(ch)
			received.Store(true)
			cancel()
		case <-ctx.Done():
			signal.Stop(ch)
		}
	}()
	stop := func() { once.Do(func() { signal.Stop(ch); cancel(); <-done }) }
	return ctx, stop, received.Load
}
