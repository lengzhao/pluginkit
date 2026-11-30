package main

import (
	"context"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app"
	"github.com/lengzhao/pluginkit/app/configio"
	_ "github.com/lengzhao/pluginkit/app/plugins/manager"
	"os"
)

type source struct{}

func (source) Load(context.Context, string) (configio.Document, error) {
	if p := os.Getenv("PLUGINKIT_STARTUP_ACTION"); p != "" {
		_ = os.WriteFile(p, []byte("load"), 0600)
	}
	return configio.Document{}, fmt.Errorf("unexpected load")
}
func init() { pluginkit.Register("test/inert-source", func() (source, error) { return source{}, nil }) }
func main() {
	if os.Getenv("PLUGINKIT_STARTUP_CATALOG") == "1" {
		_, standard := pluginkit.Lookup("pluginkit/app/cli")
		_, manager := pluginkit.Lookup("pluginkit/command/manager")
		fmt.Printf("standard=%v manager=%v\n", standard, manager)
		return
	}
	app.Main()
}
