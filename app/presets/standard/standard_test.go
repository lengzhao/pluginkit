package standard

import (
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/plugins/cli"
	"os"
	"os/exec"
	"sync"
	"testing"
)

func TestDefaultGraphDetached(t *testing.T) {
	a, b := Graph(), Graph()
	a["bootstrap"].(map[string]any)["config"].(map[string]any)["defaultCommand"] = "changed"
	if b["bootstrap"].(map[string]any)["config"].(map[string]any)["defaultCommand"] != "run" {
		t.Fatal("shared graph")
	}
}
func TestRegisterOnceAndConflict(t *testing.T) {
	if mode := os.Getenv("PLUGINKIT_REGISTER_TEST"); mode != "" {
		if mode == "conflict" {
			pluginkit.Register(cli.Kind, func() (int, error) { return 1, nil })
		}
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(Register)
		}
		wg.Wait()
		Register()
		return
	}
	for _, mode := range []string{"normal", "conflict"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRegisterOnceAndConflict$")
		cmd.Env = append(os.Environ(), "PLUGINKIT_REGISTER_TEST="+mode)
		out, err := cmd.CombinedOutput()
		if (err != nil) != (mode == "conflict") {
			t.Fatalf("%s %v %s", mode, err, out)
		}
	}
}
