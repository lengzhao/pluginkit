package app

import (
	"bytes"
	"context"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/app/presets/standard"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestStartupBinaryBoundaries(t *testing.T) {
	for _, fixture := range []string{"libraryhost", "managerhost"} {
		t.Run(fixture, func(t *testing.T) {
			binary := filepath.Join(t.TempDir(), "host")
			build := exec.Command("go", "build", "-o", binary, "./testdata/"+fixture)
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build: %v %s", err, out)
			}
			cmd := exec.Command(binary)
			cmd.Env = append(os.Environ(), "PLUGINKIT_STARTUP_CATALOG=1")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatal(err, string(out))
			}
			want := "standard=false manager=false\n"
			if fixture == "managerhost" {
				want = "standard=false manager=true\n"
			}
			if string(out) != want {
				t.Fatal(string(out))
			}
			if fixture == "managerhost" {
				cmd = exec.Command(binary, "manager")
				if err := cmd.Run(); err == nil {
					t.Fatal("registration enabled unconfigured command")
				}
				marker := filepath.Join(t.TempDir(), "action")
				boot := writeConfig(t, "bootstrap:\n  use: pluginkit/app/cli\n  config: {defaultCommand: run}\n  deps:\n    commands:\n      - use: pluginkit/command/run\n        deps: {source: source}\n      - use: pluginkit/command/manager\n        config: {addr: invalid-address}\n        deps: {source: source}\nsource: {use: test/inert-source}\n")
				for _, args := range [][]string{{"help"}, {"help", "manager"}, {"manager", "--help"}, {"run", "--help"}} {
					cmd = exec.Command(binary, append([]string{"--bootstrap", boot}, args...)...)
					cmd.Env = append(os.Environ(), "PLUGINKIT_STARTUP_ACTION="+marker)
					out, err = cmd.CombinedOutput()
					if err != nil || !bytes.Contains(out, []byte("usage:")) {
						t.Fatalf("%v: %s %v", args, out, err)
					}
					if _, err := os.Stat(marker); !os.IsNotExist(err) {
						t.Fatal("help performed IO", err)
					}
				}
			}
		})
	}
}

type integrationSource struct{ events *[]string }

func (s *integrationSource) Load(context.Context, string) (configio.Document, error) {
	*s.events = append(*s.events, "load")
	return configio.Document{Data: []byte("main: {use: test/startup-root}")}, nil
}
func (s *integrationSource) Close(context.Context) error {
	*s.events = append(*s.events, "source-close")
	return nil
}

type integrationRoot struct{ events *[]string }

func (r *integrationRoot) Run(context.Context) error {
	*r.events = append(*r.events, "run")
	return nil
}
func (r *integrationRoot) Close(context.Context) error {
	*r.events = append(*r.events, "root-close")
	return nil
}
func TestStartupScopesCloseInsideOut(t *testing.T) {
	events := []string{}
	pluginkit.Register("test/startup-source", func() (*integrationSource, error) { return &integrationSource{&events}, nil })
	pluginkit.Register("test/startup-root", func() (*integrationRoot, error) {
		events = append(events, "new")
		return &integrationRoot{&events}, nil
	})
	standard.Register()
	graph := standard.Graph()
	graph["files"] = map[string]any{"use": "test/startup-source"}
	if err := launch.Execute(context.Background(), graph, launch.Invocation{}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(events, []string{"load", "new", "run", "root-close", "source-close"}) {
		t.Fatal(events)
	}
}
func TestBootstrapPathsStayRelativeToWorkingDirectory(t *testing.T) {
	f := newFixture()
	dir := t.TempDir()
	bootdir := filepath.Join(dir, "boot")
	if err := os.Mkdir(bootdir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("main: {use: "+f.kind+"}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bootdir, "startup.yaml"), []byte("bootstrap: {use: pluginkit/app/cli, config: {defaultCommand: run}, deps: {commands: [{use: pluginkit/command/run, deps: {source: files}}]}}\nfiles: {use: pluginkit/source/file}"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var out, stderr bytes.Buffer
	if code := runCLI([]string{"--bootstrap", "boot/startup.yaml"}, &out, &stderr); code != 0 {
		t.Fatal(code, stderr.String())
	}
	if len(f.snapshot()) == 0 {
		t.Fatal("business did not run")
	}
	// A valid boot graph with a missing explicit root must not infer the only root.
	var output bytes.Buffer
	if code := runCLI([]string{"--bootstrap", "boot/startup.yaml", "--root", "missing"}, &out, &output); code != 1 || !strings.Contains(output.String(), "missing") {
		t.Fatal(code, output.String())
	}
}
