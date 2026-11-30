// app-startup demonstrates an opt-in Manager and a configurable CLI startup graph.
package main

import (
	"context"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app"
	_ "github.com/lengzhao/pluginkit/app/plugins/manager"
)

type config struct {
	Message string `json:"message"`
}
type application struct{ message string }

func (a *application) Run(context.Context) error { fmt.Println(a.message); return nil }
func init() {
	pluginkit.Register("example/startup", func(c config) (*application, error) { return &application{c.Message}, nil })
}
func main() { app.Main() }
