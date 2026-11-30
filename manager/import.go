package manager

import (
	"fmt"
	"gopkg.in/yaml.v3"
)

// importYAMLDocument shares decoding and node construction, while retaining the
// legacy inferred-root policy and the explicit import's strict checks/errors.
func importYAMLDocument(data []byte, rootID string, explicit bool) (Document, error) {
	if explicit && rootID == "" {
		return Document{}, &ImportError{Category: "root", cause: fmt.Errorf("rootId is required")}
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		if explicit {
			return Document{}, &ImportError{Category: "yaml", cause: err}
		}
		return Document{}, err
	}
	if explicit {
		if _, ok := raw[rootID]; !ok {
			return Document{}, &ImportError{Category: "root", cause: fmt.Errorf("selected root is missing")}
		}
	} else if len(raw) == 0 {
		return Document{}, fmt.Errorf("empty yaml")
	}
	instances := make(map[string]PluginNode, len(raw))
	for id, value := range raw {
		if explicit {
			if err := checkInitialRawNode(value); err != nil {
				return Document{}, &ImportError{Category: "structure", cause: fmt.Errorf("instance %q: %w", id, err)}
			}
		}
		node, err := parsePluginNode(value)
		if err != nil {
			if explicit {
				return Document{}, &ImportError{Category: "structure", cause: err}
			}
			return Document{}, fmt.Errorf("%s: %w", id, err)
		}
		instances[id] = node
	}
	if explicit {
		root := instances[rootID]
		delete(instances, rootID)
		return Document{RootID: rootID, Plugin: root, Shared: instances}, nil
	}
	rootID, shared, err := splitRootAndShared(instances)
	if err != nil {
		return Document{}, err
	}
	return Document{RootID: rootID, Plugin: instances[rootID], Shared: shared}, nil
}
