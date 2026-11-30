package manager

import (
	"encoding/json"
	"fmt"
	"gopkg.in/yaml.v3"
	"net/http"
	"time"
)

// FromYAMLWithRoot imports a document using an explicit root rather than inference.
// Registry and configuration semantics remain editor diagnostics, not import errors.
func FromYAMLWithRoot(data []byte, rootID string) (Document, error) {
	if rootID == "" {
		return Document{}, &ImportError{Category: "root", cause: fmt.Errorf("rootId is required")}
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return Document{}, &ImportError{Category: "yaml", cause: err}
	}
	_, ok := raw[rootID]
	if !ok {
		return Document{}, &ImportError{Category: "root", cause: fmt.Errorf("selected root is missing")}
	}
	instances := make(map[string]PluginNode, len(raw))
	for id, value := range raw {
		if err := checkInitialRawNode(value); err != nil {
			return Document{}, &ImportError{Category: "structure", cause: fmt.Errorf("instance %q: %w", id, err)}
		}
		node, err := parsePluginNode(value)
		if err != nil {
			return Document{}, &ImportError{Category: "structure", cause: err}
		}
		instances[id] = node
	}
	doc := Document{RootID: rootID, Plugin: instances[rootID], Shared: instances}
	delete(doc.Shared, rootID)
	return doc, nil
}
func checkInitialRawNode(raw any) error {
	m, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("plugin must be an object")
	}
	if use, _ := m["use"].(string); use == "" {
		return fmt.Errorf("plugin.use is required")
	}
	if cfg, exists := m["config"]; exists && cfg != nil {
		if _, ok := cfg.(map[string]any); !ok {
			return fmt.Errorf("plugin.config must be an object")
		}
	}
	if deps, exists := m["deps"]; exists && deps != nil {
		values, ok := deps.(map[string]any)
		if !ok {
			return fmt.Errorf("plugin.deps must be an object")
		}
		for _, v := range values {
			if err := checkInitialDep(v); err != nil {
				return err
			}
		}
	}
	return nil
}
func checkInitialDep(raw any) error {
	switch v := raw.(type) {
	case string:
		if v == "" {
			return fmt.Errorf("reference id is required")
		}
		return nil
	case []any:
		for _, item := range v {
			if _, list := item.([]any); list {
				return fmt.Errorf("nested dependency list")
			}
			if err := checkInitialDep(item); err != nil {
				return err
			}
		}
		return nil
	default:
		return checkInitialRawNode(raw)
	}
}

// NewWithDocument returns a pure Handler with a detached initial document.
// InitialYAML cannot also be set. No application constructors are invoked.
// Config values must be ordinary YAML/JSON scalars, time.Time, []byte,
// map[string]any or []any. Dependencies also accept PluginNode/[]PluginNode.
// Custom mutable Go objects must be converted to document values first.
func NewWithDocument(opts Options, doc Document) (http.Handler, error) {
	if opts.InitialYAML != "" {
		return nil, fmt.Errorf("InitialYAML and initial Document are mutually exclusive")
	}
	if doc.RootID == "" {
		return nil, fmt.Errorf("rootId is required")
	}
	if _, exists := doc.Shared[doc.RootID]; exists {
		return nil, fmt.Errorf("shared instance conflicts with rootId")
	}
	// Check wire representability and cycles without a lossy decode round trip.
	if _, err := json.Marshal(doc); err != nil {
		return nil, err
	}
	if err := checkInitialNode(doc.Plugin); err != nil {
		return nil, err
	}
	for _, node := range doc.Shared {
		if err := checkInitialNode(node); err != nil {
			return nil, err
		}
	}
	value, err := copyInitialValue(doc)
	if err != nil {
		return nil, err
	}
	snapshot := value.(Document)
	return newHandler(opts, &snapshot)
}

// Copy only document values we can fully detach. Arbitrary custom Go objects
// (including structs hiding mutable state) must be converted by their caller.
func copyInitialValue(raw any) (any, error) {
	switch v := raw.(type) {
	case nil, bool, string, json.Number, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, time.Time:
		return v, nil
	case []byte:
		if v == nil {
			return v, nil
		}
		out := make([]byte, len(v))
		copy(out, v)
		return out, nil
	case map[string]any:
		if v == nil {
			return v, nil
		}
		out := make(map[string]any, len(v))
		for k, item := range v {
			copy, err := copyInitialValue(item)
			if err != nil {
				return nil, err
			}
			out[k] = copy
		}
		return out, nil
	case []any:
		if v == nil {
			return v, nil
		}
		out := make([]any, len(v))
		for i, item := range v {
			copy, err := copyInitialValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = copy
		}
		return out, nil
	case []PluginNode:
		if v == nil {
			return v, nil
		}
		out := make([]PluginNode, len(v))
		for i, item := range v {
			copy, err := copyInitialValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = copy.(PluginNode)
		}
		return out, nil
	case map[string]PluginNode:
		if v == nil {
			return v, nil
		}
		out := make(map[string]PluginNode, len(v))
		for k, item := range v {
			copy, err := copyInitialValue(item)
			if err != nil {
				return nil, err
			}
			out[k] = copy.(PluginNode)
		}
		return out, nil
	case PluginNode:
		cfg, err := copyInitialValue(v.Config)
		if err != nil {
			return nil, err
		}
		deps, err := copyInitialValue(v.Deps)
		if err != nil {
			return nil, err
		}
		return PluginNode{Use: v.Use, Config: cfg.(map[string]any), Deps: deps.(map[string]any)}, nil
	case Document:
		node, err := copyInitialValue(v.Plugin)
		if err != nil {
			return nil, err
		}
		shared, err := copyInitialValue(v.Shared)
		if err != nil {
			return nil, err
		}
		return Document{RootID: v.RootID, Plugin: node.(PluginNode), Shared: shared.(map[string]PluginNode)}, nil
	default:
		return nil, fmt.Errorf("unsupported initial document value type %T; use YAML/JSON document values", raw)
	}
}

func checkInitialNode(node PluginNode) error {
	if node.Use == "" {
		return fmt.Errorf("plugin.use is required")
	}
	for _, raw := range node.Deps {
		if err := checkInitialModelDep(raw); err != nil {
			return err
		}
	}
	return nil
}
func checkInitialModelDep(raw any) error {
	switch v := raw.(type) {
	case PluginNode:
		return checkInitialNode(v)
	case []PluginNode:
		for _, n := range v {
			if err := checkInitialNode(n); err != nil {
				return err
			}
		}
		return nil
	case []any:
		for _, n := range v {
			switch n.(type) {
			case []any, []PluginNode:
				return fmt.Errorf("nested dependency list")
			}
			if err := checkInitialModelDep(n); err != nil {
				return err
			}
		}
		return nil
	default:
		return checkInitialDep(v)
	}
}
