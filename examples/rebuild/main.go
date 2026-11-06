// Example rebuild uses ordinary constructors and methods, with no plugin proxies.
package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

type Filter interface{ Apply(string) string }
type Config struct {
	Prefix string `json:"prefix"`
	Fail   bool   `json:"fail"`
}
type filter struct {
	cfg   Config
	upper bool
}

func (f *filter) Apply(s string) string {
	if f.upper {
		s = strings.ToUpper(s)
	}
	return f.cfg.Prefix + s
}
func (f *filter) Prepare(context.Context) error {
	if f.cfg.Fail {
		return errors.New("candidate preparation failed")
	}
	return nil
}
func (f *filter) Close(context.Context) error { return nil }

type app struct{ filter Filter }
type Deps struct {
	Filter Filter `json:"filter"`
}

func (a *app) Handle(s string) string { return a.filter.Apply(s) }
func init() {
	pluginkit.Register("rebuild/prefix", func(c Config) (Filter, error) { return &filter{cfg: c}, nil })
	pluginkit.Register("rebuild/upper", func(c Config) (Filter, error) { return &filter{cfg: c, upper: true}, nil })
	pluginkit.Register("rebuild/app", func(_ struct{}, d Deps) (*app, error) { return &app{d.Filter}, nil })
}
func definition(kind, prefix string, fail bool) map[string]any {
	return map[string]any{"use": kind, "config": map[string]any{"prefix": prefix, "fail": fail}}
}
func graph(kind, prefix string, fail bool) map[string]any {
	return map[string]any{"root": map[string]any{"use": "rebuild/app", "deps": map[string]any{"filter": "filter"}}, "filter": definition(kind, prefix, fail)}
}
func run() error {
	ctx := context.Background()
	runtime, err := build.Open[*app](ctx, graph("rebuild/prefix", "old: ", false), "root")
	if err != nil {
		return err
	}
	defer runtime.Close()
	printValue := func() error {
		return runtime.Use(ctx, func(root *app) error { fmt.Println(root.Handle("hello")); return nil })
	}
	if err = printValue(); err != nil {
		return err
	}
	report, err := runtime.UpdateInstance(ctx, "filter", definition("rebuild/upper", "new: ", false))
	if err != nil {
		return err
	}
	fmt.Printf("specified committed=%v actions=%v\n", report.Committed, report.Changes)
	if err = printValue(); err != nil {
		return err
	}
	report, err = runtime.Update(ctx, graph("rebuild/prefix", "failed: ", true))
	fmt.Printf("failed committed=%v err=%v\n", report.Committed, err)
	if err = printValue(); err != nil {
		return err
	}
	report, err = runtime.Update(ctx, graph("rebuild/prefix", "whole: ", false))
	if err != nil {
		return err
	}
	fmt.Printf("whole committed=%v\n", report.Committed)
	if err = printValue(); err != nil {
		return err
	}
	report, err = runtime.Update(ctx, graph("rebuild/prefix", "whole: ", false))
	if err != nil {
		return err
	}
	fmt.Printf("repeat committed=%v\n", report.Committed)
	return nil
}
func main() {
	if err := run(); err != nil {
		panic(err)
	}
}
