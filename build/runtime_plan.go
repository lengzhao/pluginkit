package build

import (
	"encoding/json"
	"reflect"

	"github.com/lengzhao/pluginkit/config"
)

func prepareManagedPlan[T any](rootID string, defs map[string]config.PluginUse) (*plan, map[string]any, error) {
	p, err := prepareRootPlan[T](rootID, defs)
	if err != nil {
		if detail, ok := err.(*planFailure); ok {
			return nil, nil, detail.cause
		}
		return nil, nil, err
	}
	configs := map[string]any{}
	for _, n := range p.steps {
		if n.spec.ConfigType == nil {
			configs[n.use.ID] = nil
			continue
		}
		v := n.preparedConfig
		if snapshot, ok := snapshotConfig(v); ok {
			configs[n.use.ID] = snapshot.Interface()
		} else {
			configs[n.use.ID] = v.Interface()
			n.preparedConfig = reflect.Value{}
		}
	}
	return p, configs, nil
}
func runtimeChanges[T any](old *managedGraph[T], p *plan, configs map[string]any) (map[string]*managedRecord, UpdateReport) {
	borrowed := map[string]*managedRecord{}
	oldNodes := map[string]*node{}
	if old != nil {
		for _, n := range old.plan.steps {
			oldNodes[n.use.ID] = n
		}
	}
	rebuild := map[string]bool{}
	report := UpdateReport{}
	for _, n := range p.steps {
		prev := oldNodes[n.use.ID]
		dirty := prev == nil
		if prev != nil {
			dirty = prev.use.Use != n.use.Use || !reflect.DeepEqual(old.configs[n.use.ID], configs[n.use.ID]) || !sameJSON(prev.use.Deps, n.use.Deps)
		}
		ids, _ := collectDepIDs(n.use.Deps)
		for _, id := range ids {
			dirty = dirty || rebuild[id]
		}
		rebuild[n.use.ID] = dirty
		action := Unchanged
		if dirty {
			action = Rebuilt
			if prev == nil {
				action = Added
			}
		} else {
			borrowed[n.use.ID] = old.records[n.use.ID]
		}
		report.Changes = append(report.Changes, InstanceChange{ID: n.use.ID, Action: action})
	}
	if old != nil {
		for _, n := range old.plan.steps {
			if _, exists := configs[n.use.ID]; !exists {
				report.Changes = append(report.Changes, InstanceChange{ID: n.use.ID, Action: Removed})
			}
		}
	}
	return borrowed, report
}
func sameJSON(a, b any) bool {
	x, e1 := json.Marshal(a)
	y, e2 := json.Marshal(b)
	return e1 == nil && e2 == nil && string(x) == string(y)
}
