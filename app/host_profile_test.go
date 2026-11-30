package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/lengzhao/pluginkit/app/launch"
)

type profileLauncher struct {
	events   *[]string
	execute  func(context.Context, launch.Invocation) error
	closeErr error
}

func (p *profileLauncher) Prepare(context.Context) error {
	*p.events = append(*p.events, "prepare")
	return nil
}
func (p *profileLauncher) Execute(ctx context.Context, call launch.Invocation) error {
	*p.events = append(*p.events, "execute")
	return p.execute(ctx, call)
}
func (p *profileLauncher) Close(context.Context) error {
	*p.events = append(*p.events, "close")
	return p.closeErr
}
func TestHostProfilePassesLegacyArgumentsAndFinishesAfterCleanup(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"-h"}, {"--bootstrap", "not-a-file"}, {"config", "dump"}} {
		t.Run(fmt.Sprint(args), func(t *testing.T) {
			var events []string
			var out, stderr bytes.Buffer
			input := bytes.NewBufferString("input")
			kind := registerStartupTest(t, func() (*profileLauncher, error) {
				return &profileLauncher{events: &events, execute: func(ctx context.Context, call launch.Invocation) error {
					if !reflect.DeepEqual(call.Args, args) || call.In != input || call.Out != &out || call.Err != &stderr {
						t.Fatal("host intercepted arguments or streams")
					}
					call.Args[0] = "changed"
					return errors.New("selected failure")
				}}, nil
			})
			finishCalls := 0
			profile := HostProfile{Bootstrap: map[string]any{"bootstrap": map[string]any{"use": kind}}, Finish: func(err error, w io.Writer) int {
				finishCalls++
				events = append(events, "finish")
				if err == nil || w != &stderr {
					t.Fatal("missing terminal failure/stream")
				}
				fmt.Fprint(w, "legacy diagnostic")
				return 23
			}}
			original := append([]string(nil), args...)
			if code := runHost(launch.Invocation{Args: args, In: input, Out: &out, Err: &stderr}, profile); code != 23 || finishCalls != 1 {
				t.Fatalf("code=%d finishes=%d", code, finishCalls)
			}
			if !reflect.DeepEqual(args, original) || stderr.String() != "legacy diagnostic" || out.Len() != 0 || !reflect.DeepEqual(events, []string{"prepare", "execute", "close", "finish"}) {
				t.Fatalf("events=%v out=%s err=%s", events, &out, &stderr)
			}
		})
	}
}
func TestHostProfileRejectsInvalidProfilesBeforeInitialization(t *testing.T) {
	var events []string
	kind := registerStartupTest(t, func() (*profileLauncher, error) { events = append(events, "new"); return &profileLauncher{}, nil })
	valid := HostProfile{Bootstrap: map[string]any{"bootstrap": map[string]any{"use": kind}}, Finish: func(error, io.Writer) int { t.Fatal("invalid profile called finish"); return 0 }}
	for _, profiles := range [][]HostProfile{{{}}, {{Bootstrap: valid.Bootstrap}}, {{Finish: valid.Finish}}, {valid, valid}} {
		var stderr bytes.Buffer
		if code := runHost(launch.Invocation{Err: &stderr}, profiles...); code != 2 || stderr.Len() == 0 || len(events) != 0 {
			t.Fatalf("invalid profile: code=%d events=%v", code, events)
		}
	}
}
func TestHostProfileReportsCleanupAndPrefixErrorsOnce(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		t.Run(fmt.Sprint(prefix), func(t *testing.T) {
			var events []string
			boom := errors.New("close failed")
			kind := registerStartupTest(t, func() (*profileLauncher, error) {
				return &profileLauncher{events: &events, execute: func(context.Context, launch.Invocation) error { return nil }, closeErr: boom}, nil
			})
			count := 0
			profile := HostProfile{Bootstrap: map[string]any{"bootstrap": map[string]any{"use": kind}}, FrameworkPrefix: prefix, Finish: func(err error, _ io.Writer) int {
				count++
				if prefix {
					var usage *launch.UsageError
					if !errors.As(err, &usage) {
						t.Fatal(err)
					}
				} else if !errors.Is(err, boom) {
					t.Fatal("lost cleanup", err)
				}
				return 19
			}}
			var args []string
			if prefix {
				args = []string{"--bootstrap"}
			}
			if code := runHost(launch.Invocation{Args: args}, profile); code != 19 || count != 1 {
				t.Fatalf("code=%d count=%d", code, count)
			}
			if prefix && len(events) != 0 {
				t.Fatal("prefix error constructed bootstrap")
			}
		})
	}
}

func TestProfileMainProcess(t *testing.T) {
	if os.Getenv("PLUGINKIT_PROFILE_MAIN_HELPER") == "1" {
		var events []string
		kind := registerStartupTest(t, func() (*profileLauncher, error) {
			return &profileLauncher{events: &events, execute: func(_ context.Context, call launch.Invocation) error {
				if len(call.Args) != 1 || call.Args[0] != "--help" {
					return errors.New("arguments intercepted")
				}
				fmt.Fprint(call.Out, "application help")
				return errors.New("application terminal")
			}}, nil
		})
		os.Args = []string{"profile-app", "--help"}
		Main(HostProfile{Bootstrap: map[string]any{"bootstrap": map[string]any{"use": kind}}, Finish: func(err error, w io.Writer) int {
			if !reflect.DeepEqual(events, []string{"prepare", "execute", "close"}) || err == nil {
				return 42
			}
			fmt.Fprint(w, "custom terminal")
			return 37
		}})
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProfileMainProcess$", "--", "--help")
	// The test binary has test flags; helper passes only its application tail to Main.
	cmd.Env = append(os.Environ(), "PLUGINKIT_PROFILE_MAIN_HELPER=1")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 37 || string(out) != "application helpcustom terminal" || strings.Contains(string(out), "pluginkit app") {
		t.Fatalf("exit=%v output=%q", err, out)
	}
}

func TestHostProfileFrameworkHelpOnlyDescribesFramework(t *testing.T) {
	var out bytes.Buffer
	count := 0
	p := HostProfile{Bootstrap: map[string]any{}, FrameworkPrefix: true, Finish: func(err error, _ io.Writer) int {
		count++
		if err != nil {
			t.Fatal(err)
		}
		return 0
	}}
	if code := runHost(launch.Invocation{Args: []string{"--help"}, Out: &out}, p); code != 0 || count != 1 {
		t.Fatal(code, count)
	}
	if !strings.Contains(out.String(), "--bootstrap") || strings.Contains(out.String(), "--config") || strings.Contains(out.String(), "--root") || strings.Contains(out.String(), "help [command]") {
		t.Fatalf("invented application commands: %s", &out)
	}
}
func TestHostProfilePrefixReplacesBootstrapAndPreservesRest(t *testing.T) {
	var events []string
	unused := registerStartupTest(t, func() (*profileLauncher, error) { t.Fatal("default profile graph constructed"); return nil, nil })
	selected := registerStartupTest(t, func() (*profileLauncher, error) {
		return &profileLauncher{events: &events, execute: func(_ context.Context, call launch.Invocation) error {
			if !reflect.DeepEqual(call.Args, []string{"legacy", "--option"}) {
				t.Fatal(call.Args)
			}
			return nil
		}}, nil
	})
	path := writeConfig(t, fmt.Sprintf("bootstrap: {use: %s}\n", selected))
	p := HostProfile{Bootstrap: map[string]any{"bootstrap": map[string]any{"use": unused}}, FrameworkPrefix: true, Finish: func(err error, _ io.Writer) int {
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, "finish")
		return 31
	}}
	if code := runHost(launch.Invocation{Args: []string{"--bootstrap", path, "legacy", "--option"}}, p); code != 31 || !reflect.DeepEqual(events, []string{"prepare", "execute", "close", "finish"}) {
		t.Fatal(code, events)
	}
}
