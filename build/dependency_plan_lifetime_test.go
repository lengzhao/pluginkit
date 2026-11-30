package build

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/lengzhao/pluginkit"
)

func TestRootPlanUnknownDependencyKeepsListErrorOrder(t *testing.T) {
	for _, api := range []string{"Build", "WithRoot", "Open", "ValidatePlan"} {
		t.Run(api, func(t *testing.T) {
			kind := fmt.Sprintf("test/dep-error-order/%d", managedTestIDs.Add(1))
			pluginkit.Register(kind, func(_ struct{}, _ struct {
				Items []int `json:"items"`
			}) (int, error) {
				t.Fatal("constructed invalid plan")
				return 0, nil
			})
			graph := map[string]any{"root": map[string]any{"use": kind, "deps": map[string]any{"items": []any{"z-missing", "a-missing"}}}}
			var err error
			switch api {
			case "Build":
				_, _, err = Build[int](context.Background(), graph, "root")
			case "WithRoot":
				err = WithRoot[int](context.Background(), graph, "root", func(context.Context, int) error { t.Fatal("called use"); return nil })
			case "Open":
				_, err = Open[int](context.Background(), graph, "root")
			case "ValidatePlan":
				err = ValidatePlan(graph, "root", reflect.TypeOf(0))
			}
			var detail *Error
			if !errors.As(err, &detail) || detail.Stage != StageDeps || detail.ID != "root" || detail.Use != kind || detail.Err.Error() != `unknown instance "z-missing"` {
				t.Fatalf("changed first error: %v", err)
			}
		})
	}
}

// Catch plans retaining per-staging reference copies after commit or rollback.
func TestManagedPlanReleasesStagingMetadata(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			bindingDecodeCalls.Store(0)
			bindingDecodeFail.Store(fail)
			defer bindingDecodeFail.Store(false)
			graph, _ := bindingGraph(t, []any{"b", "a", "b"}, true, false)
			defs, err := parseGraph(graph)
			if err != nil {
				t.Fatal(err)
			}
			p, err := prepareRootPlan[*bindingRoot]("root", defs)
			if err != nil {
				t.Fatal(err)
			}
			stage, failure := stageRoot[*bindingRoot](context.Background(), p, nil, nil)
			defer stage.owned.close()
			if (failure != nil) != fail {
				t.Fatalf("unexpected staging failure: %v", failure)
			}
			for _, n := range p.steps {
				if n.preparedConfig.IsValid() || n.preparedDeps != nil || n.depIDs != nil || n.depsResolved {
					t.Fatalf("retained staging metadata for %s", n.use.ID)
				}
			}
		})
	}
}
