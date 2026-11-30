// Package plugins registers the example's application and message plugins.
package plugins

import (
	"context"
	"fmt"

	"github.com/lengzhao/pluginkit"
)

type messageConfig struct {
	Text string `json:"text"`
}
type message struct{ text string }

func (m *message) Prepare(context.Context) error { fmt.Println("prepare message"); return nil }
func (m *message) Close(context.Context) error   { fmt.Println("close message"); return nil }

type applicationDeps struct {
	Message *message `json:"message"`
}
type application struct{ message *message }

func (a *application) Prepare(context.Context) error { fmt.Println("prepare application"); return nil }
func (a *application) Run(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fmt.Println(a.message.text)
	return nil
}
func (a *application) Close(context.Context) error { fmt.Println("close application"); return nil }

func init() {
	pluginkit.Register("example/main-message", func(c messageConfig) (*message, error) { return &message{text: c.Text}, nil })
	pluginkit.Register("example/main-application", func(_ struct{}, d applicationDeps) (*application, error) {
		return &application{message: d.Message}, nil
	})
}
