package build

import (
	"context"
	"errors"
	"testing"
)

func TestWithRootScopeOrdering(t *testing.T) {
	for _, mode := range []string{"success", "prepare", "use", "panic"} {
		t.Run(mode, func(t *testing.T) {
			f := newScopeFixture()
			closed := 0
			f.prepare = func(*scopeNode, context.Context) error {
				if mode == "prepare" {
					return outcomeBusiness
				}
				return nil
			}
			f.close = func(n *scopeNode, ctx context.Context) error {
				closed++
				if ctx.Err() != nil {
					t.Fatal("cleanup context canceled", ctx.Err())
				}
				want := error(context.Canceled)
				if mode == "prepare" {
					want = nil
				}
				if n.ctx.Err() != want {
					t.Fatalf("run context at Close=%v want=%v", n.ctx.Err(), want)
				}
				if mode == "prepare" || mode == "use" {
					return outcomeCleanup
				}
				return nil
			}
			var err error
			var caught any
			func() {
				defer func() { caught = recover() }()
				err = WithRoot[*scopeNode](context.Background(), map[string]any{"root": f.def("root", "")}, "root", func(context.Context, *scopeNode) error {
					if mode == "panic" {
						panic("callback panic")
					}
					if mode == "use" {
						return outcomeBusiness
					}
					return nil
				})
			}()
			if closed != 1 || f.nodes[0].ctx.Err() != context.Canceled {
				t.Fatal("scope not released", closed)
			}
			if mode == "panic" {
				if caught != "callback panic" {
					t.Fatal(caught)
				}
				return
			}
			if caught != nil {
				t.Fatal(caught)
			}
			if mode == "success" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			op := getScopeOp(t, err)
			if !errors.Is(err, outcomeBusiness) || !errors.Is(err, outcomeCleanup) || !errors.Is(err, op.PrimaryError()) || len(op.CleanupErrors()) != 1 {
				t.Fatal(err)
			}
		})
	}
}
