//go:build unix

package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

type helperProcess struct {
	cmd    *exec.Cmd
	lines  chan string
	stderr *bytes.Buffer
}

func startHelper(t *testing.T, mode string, args ...string) *helperProcess {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainHelper$")
	cmd.Env = append(os.Environ(), "PLUGINKIT_MAIN_TEST_MODE="+mode, "PLUGINKIT_MAIN_TEST_ARGS="+strings.Join(args, "\n"))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	h := &helperProcess{cmd: cmd, lines: make(chan string, 16), stderr: &bytes.Buffer{}}
	cmd.Stderr = h.stderr
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = cmd.Process.Kill() })
	go func() {
		defer close(h.lines)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			h.lines <- scanner.Text()
		}
	}()
	return h
}
func (h *helperProcess) await(t *testing.T, want string) {
	t.Helper()
	select {
	case line := <-h.lines:
		if line != want {
			t.Fatalf("got line %q want %q", line, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("helper timeout waiting for", want)
	}
}
func (h *helperProcess) wait(t *testing.T, want int) {
	t.Helper()
	err := h.cmd.Wait()
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if code != want {
		t.Fatalf("code=%d want=%d err=%v stderr=%s", code, want, err, h.stderr.String())
	}
}
func TestMainExitCodes(t *testing.T) {
	for _, tc := range []struct {
		mode string
		args []string
		want int
	}{
		{"success", []string{"--config", helperConfig(t)}, 0}, {"error", []string{"--config", helperConfig(t)}, 1},
		{"self-cancel", []string{"--config", helperConfig(t)}, 1}, {"success", []string{"--wat"}, 2}, {"success", []string{"--help"}, 0},
		{"pre-canceled", []string{"--config", "missing-pre-canceled.yaml"}, 0},
		{"late-run", []string{"--config", helperConfig(t)}, 1}, {"late-prepare", []string{"--config", helperConfig(t)}, 1},
	} {
		t.Run(tc.mode+strings.Join(tc.args, ""), func(t *testing.T) { startHelper(t, tc.mode, tc.args...).wait(t, tc.want) })
	}
}
func TestMainSignalExit(t *testing.T) {
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		for _, tc := range []struct {
			mode string
			want int
		}{
			{"cancel", 0}, {"cancel-nil", 0}, {"business", 1}, {"close-error", 1}, {"close-cancel", 1}, {"typed-nil", 1}, {"prepare-error", 1}, {"nested-pure", 0}, {"nested-mixed", 1},
		} {
			t.Run(sig.String()+"/"+tc.mode, func(t *testing.T) {
				h := startHelper(t, tc.mode, "--config", helperConfig(t))
				h.await(t, "ready")
				if err := h.cmd.Process.Signal(sig); err != nil {
					t.Fatal(err)
				}
				h.await(t, "canceled")
				h.await(t, "closed")
				h.wait(t, tc.want)
				if tc.want == 0 && h.stderr.Len() != 0 {
					t.Fatalf("graceful exit printed failure: %s", h.stderr.String())
				}
			})
		}
	}
}
func TestMainSecondSignalTerminates(t *testing.T) {
	for _, mode := range []string{"run-sticky", "prepare-sticky"} {
		t.Run(mode, func(t *testing.T) {
			h := startHelper(t, mode, "--config", helperConfig(t))
			h.await(t, "ready")
			if err := h.cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			h.await(t, "canceled")
			if err := h.cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			err := h.cmd.Wait()
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatalf("not terminated: %v", err)
			}
			status, ok := exit.Sys().(syscall.WaitStatus)
			if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
				t.Fatalf("status %v", exit.Sys())
			}
		})
	}
}
func TestSignalSubscriptionReleased(t *testing.T) {
	// This helper test runs in its own process so signals never target the suite.
	if os.Getenv("PLUGINKIT_SIGNAL_RELEASE_HELPER") == "1" {
		ctx, stop, received := notifyTermination(context.Background())
		if os.Getenv("PLUGINKIT_SIGNAL_RELEASE_FIRST") == "1" {
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			<-ctx.Done()
			if !received() {
				os.Exit(7)
			}
		}
		stop()
		stop()
		if ctx.Err() == nil {
			os.Exit(8)
		}
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		<-time.After(time.Hour)
		os.Exit(9)
	}
	for _, first := range []string{"0", "1"} {
		t.Run(first, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSignalSubscriptionReleased$")
			cmd.Env = append(os.Environ(), "PLUGINKIT_SIGNAL_RELEASE_HELPER=1", "PLUGINKIT_SIGNAL_RELEASE_FIRST="+first)
			err := cmd.Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatal(err)
			}
			status, ok := exit.Sys().(syscall.WaitStatus)
			if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
				t.Fatalf("signal not restored: %v", exit.Sys())
			}
		})
	}
}
