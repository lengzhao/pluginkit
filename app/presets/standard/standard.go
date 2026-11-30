// Package standard supplies the default startup graph. Importing it does not register plugins.
package standard

import (
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/plugins/cli"
	"github.com/lengzhao/pluginkit/app/plugins/file"
	runplugin "github.com/lengzhao/pluginkit/app/plugins/run"
	"sync"
)

var register = sync.OnceFunc(func() {
	pluginkit.Register(cli.Kind, cli.New)
	pluginkit.Register(file.Kind, file.New)
	pluginkit.Register(runplugin.Kind, runplugin.New)
})

// Register enables standard kinds once; conflicting registry entries remain programming errors.
func Register() { register() }

// Graph returns a fresh default startup graph; it does not register kinds.
func Graph() map[string]any {
	return map[string]any{
		"bootstrap": map[string]any{"use": cli.Kind, "config": map[string]any{"defaultCommand": "run"}, "deps": map[string]any{"commands": []any{map[string]any{"use": runplugin.Kind, "deps": map[string]any{"source": "files"}}}}},
		"files":     map[string]any{"use": file.Kind},
	}
}
