package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

func TestCLIArguments(t *testing.T) {
	f := newFixture()
	path := writeConfig(t, fmt.Sprintf("main: {use: %s}\nother: {use: %s}", f.kind, f.kind))
	for _, tc := range []struct {
		name string
		args []string
		code int
		out  bool
	}{
		{"success", []string{"--config", path}, 0, false}, {"root", []string{"--config", path, "--root", "other"}, 0, false},
		{"help", []string{"--help"}, 0, true}, {"unknown", []string{"--unknown"}, 2, false}, {"positional", []string{path}, 2, false},
		{"missing", []string{"--config"}, 2, false}, {"empty config", []string{"--config="}, 2, false}, {"empty root", []string{"--root="}, 2, false},
		{"missing file", []string{"--config", path + ".missing"}, 1, false}, {"missing root", []string{"--config", path, "--root", "missing"}, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := runCLI(tc.args, &stdout, &stderr)
			if got != tc.code {
				t.Fatalf("code %d stderr %s", got, stderr.String())
			}
			if tc.out {
				if stdout.Len() == 0 || stderr.Len() != 0 {
					t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
				}
			} else if tc.code != 0 {
				if stdout.Len() != 0 || stderr.Len() == 0 {
					t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
				}
			}
			if tc.code == 1 && strings.Count(stderr.String(), "pluginkit app") != 1 {
				t.Fatal("duplicate error output", stderr.String())
			}
		})
	}
	t.Run("default", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if err := os.WriteFile("config.yaml", []byte(fmt.Sprintf("main: {use: %s}", f.kind)), 0600); err != nil {
			t.Fatal(err)
		}
		var out, errout bytes.Buffer
		if code := runCLI(nil, &out, &errout); code != 0 {
			t.Fatalf("%d %s", code, errout.String())
		}
	})
	t.Run("execution failure", func(t *testing.T) {
		f.run = func(*testNode, context.Context) error { return errBusiness }
		var out, errout bytes.Buffer
		if code := runCLI([]string{"--config", path}, &out, &errout); code != 1 {
			t.Fatalf("%d %s", code, errout.String())
		}
	})
}

// Only the explicitly started helper process calls Main, which calls os.Exit.
func TestMainHelper(t *testing.T) {
	mode := os.Getenv("PLUGINKIT_MAIN_TEST_MODE")
	if mode == "" {
		return
	}
	f := &fixture{}
	wait := func(ctx context.Context, sticky bool) error {
		fmt.Println("ready")
		<-ctx.Done()
		fmt.Println("canceled")
		if sticky {
			<-time.After(time.Hour)
		}
		return ctx.Err()
	}
	f.prepare = func(_ *testNode, ctx context.Context) error {
		if strings.HasPrefix(mode, "prepare") {
			return wait(ctx, mode == "prepare-sticky")
		}
		return nil
	}
	f.run = func(_ *testNode, ctx context.Context) error {
		switch mode {
		case "success":
			return nil
		case "error":
			return errBusiness
		case "self-cancel":
			return context.Canceled
		}
		err := wait(ctx, mode == "run-sticky")
		if mode == "typed-nil" {
			return (*build.Error)(nil)
		}
		if mode == "cancel-nil" {
			return nil
		}
		if mode == "business" {
			return errBusiness
		}
		return err
	}
	f.close = func(_ *testNode, ctx context.Context) error {
		if ctx.Err() != nil {
			panic("cleanup context canceled")
		}
		fmt.Println("closed")
		switch mode {
		case "close-error", "prepare-error":
			return errCleanup
		case "close-cancel":
			return context.Canceled
		}
		return nil
	}
	pluginkit.Register("test/main-fixture", func() (*testNode, error) { return &testNode{cfg: nodeConfig{Name: "root"}, f: f}, nil })
	os.Args = append([]string{"fixture"}, strings.Split(os.Getenv("PLUGINKIT_MAIN_TEST_ARGS"), "\n")...)
	Main()
}
func helperConfig(t *testing.T) string {
	t.Helper()
	return writeConfig(t, "main: {use: test/main-fixture}")
}
func TestCLIHelpWithoutConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	var out, errout bytes.Buffer
	if code := runCLI([]string{"--help"}, &out, &errout); code != 0 {
		t.Fatalf("%d %s", code, errout.String())
	}
	if _, err := os.Stat(filepath.Join(".", "config.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestCLIParseDiagnosticSafe(t *testing.T) {
	f := newFixture()
	path := writeConfig(t, fmt.Sprintf("main: {use: %s, config: {name: !!int SAMPLE_VALUE}}", f.kind))
	var out, errout bytes.Buffer
	if code := runCLI([]string{"--config", path}, &out, &errout); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(errout.String(), "SAMPLE_VALUE") {
		t.Fatal("configuration value leaked to stderr")
	}
}
