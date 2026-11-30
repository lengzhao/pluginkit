//go:build unix

package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"reflect"
	"syscall"
	"testing"
	"time"

	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/build"
)

func TestProfileSignalOwnershipProcess(t *testing.T) {
	if mode := os.Getenv("PLUGINKIT_PROFILE_SIGNAL_HELPER"); mode != "" {
		var events []string
		framework := mode == "framework"
		kind := registerStartupTest(t, func() (*profileLauncher, error) {
			return &profileLauncher{events: &events, execute: func(ctx context.Context, call launch.Invocation) error {
				if framework {
					fmt.Fprintln(call.Out, "ready")
					<-ctx.Done()
					return ctx.Err()
				}
				local, stop := signal.NotifyContext(ctx, syscall.SIGTERM)
				defer stop()
				fmt.Fprintln(call.Out, "ready")
				<-local.Done()
				if ctx.Err() != nil {
					return errors.New("framework subscribed despite disabled signal policy")
				}
				return nil
			}}, nil
		})
		os.Args = []string{"profile-signal"}
		Main(HostProfile{Bootstrap: map[string]any{"bootstrap": map[string]any{"use": kind}}, FrameworkSignals: framework, Finish: func(err error, _ io.Writer) int {
			if !reflect.DeepEqual(events, []string{"prepare", "execute", "close"}) {
				return 43
			}
			if framework {
				var op *build.OperationError
				if !errors.As(err, &op) || !op.CancellationOnly() {
					return 44
				}
			} else if err != nil {
				return 45
			}
			return 0
		}})
		return
	}
	for _, mode := range []string{"framework", "application"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestProfileSignalOwnershipProcess$")
			cmd.Env = append(os.Environ(), "PLUGINKIT_PROFILE_SIGNAL_HELPER="+mode)
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer cmd.Process.Kill()
			ready := make(chan string, 1)
			go func() { line, _ := bufio.NewReader(stdout).ReadString('\n'); ready <- line }()
			select {
			case line := <-ready:
				if line != "ready\n" {
					t.Fatalf("helper not ready: %q", line)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("helper readiness timeout")
			}
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("signal policy %s: %v stderr=%s", mode, err, &stderr)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("signal policy timeout")
			}
		})
	}
}
