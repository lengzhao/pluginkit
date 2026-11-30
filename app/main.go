package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
)

// Main runs the default application CLI and exits the process. It supports
// --config (default config.yaml), --root (default main), and --help. Exit codes
// are 0 for success or graceful signal cancellation, 2 for usage errors, and 1
// for other failures. Custom hosts should use Run or RunFile instead.
func Main() { os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr)) }

func runCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("app", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "config.yaml", "configuration file")
	root := fs.String("root", "main", "root instance ID")
	usage := func(w io.Writer) { fmt.Fprintln(w, "usage: app [--config path] [--root id]\n       app --help") }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			usage(stdout)
			return 0
		}
		fmt.Fprintln(stderr, err)
		usage(stderr)
		return 2
	}
	if *path == "" || *root == "" || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "config and root must be nonempty; positional arguments are not supported")
		usage(stderr)
		return 2
	}
	ctx, stop, received := notifyTermination(context.Background())
	defer stop()
	return runCommand(ctx, *path, Options{RootID: *root}, received, stderr)
}

func runCommand(ctx context.Context, path string, opts Options, received func() bool, stderr io.Writer) int {
	err := RunFile(ctx, path, opts)
	op := outerOperation(err)
	if err == nil || (op != nil && received() && op.CancellationOnly()) {
		return 0
	}
	fmt.Fprintln(stderr, err)
	return 1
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
