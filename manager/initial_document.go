package manager

import (
	"encoding/json"
	"fmt"
	"gopkg.in/yaml.v3"
	"net/http"
	"reflect"
)

// FromYAMLWithRoot imports a document using an explicit root rather than inference.
// Registry and configuration semantics remain editor diagnostics, not import errors.
func FromYAMLWithRoot(data []byte, rootID string) (Document, error) {
	if rootID == "" {
		return Document{}, fmt.Errorf("rootId is required")
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return Document{}, err
	}
	_, ok := raw[rootID]
	if !ok {
		return Document{}, fmt.Errorf("selected root is missing")
	}
	instances := make(map[string]PluginNode, len(raw))
	for id, value := range raw {
		if err := checkInitialRawNode(value); err != nil {
			return Document{}, fmt.Errorf("instance %q: %w", id, err)
		}
		node, err := parsePluginNode(value)
		if err != nil {
			return Document{}, err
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
	snapshot := copyInitialValue(reflect.ValueOf(doc)).Interface().(Document)
	return newHandler(opts, &snapshot)
}

// Preserve concrete scalar types (notably integers and json.Number). Maps,
// slices, pointers and exported struct fields are detached recursively.
func copyInitialValue(v reflect.Value) reflect.Value {
	if !v.IsValid() {
		return v
	}
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.New(v.Type()).Elem()
		out.Set(copyInitialValue(v.Elem()))
		return out
	case reflect.Pointer:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.New(v.Type().Elem())
		out.Elem().Set(copyInitialValue(v.Elem()))
		return out
	case reflect.Map:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		it := v.MapRange()
		for it.Next() {
			out.SetMapIndex(it.Key(), copyInitialValue(it.Value()))
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(copyInitialValue(v.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(v.Type()).Elem()
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(copyInitialValue(v.Index(i)))
		}
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		for i := 0; i < v.NumField(); i++ {
			if out.Field(i).CanSet() && v.Type().Field(i).IsExported() {
				out.Field(i).Set(copyInitialValue(v.Field(i)))
			}
		}
		return out
	default:
		return v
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
