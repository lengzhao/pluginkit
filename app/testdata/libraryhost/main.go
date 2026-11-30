package main

import (
	"context"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app"
)

func main() {
	_ = app.Run(context.Background(), nil, app.Options{})
	_, standard := pluginkit.Lookup("pluginkit/app/cli")
	_, manager := pluginkit.Lookup("pluginkit/command/manager")
	fmt.Printf("standard=%v manager=%v\n", standard, manager)
}
