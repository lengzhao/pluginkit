package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

// RunFile loads exactly one YAML (or JSON) object from path and calls Run.
// It does not discover, merge, interpolate, watch, or reload configuration.
func RunFile(ctx context.Context, path string, opts Options) error {
	if ctx == nil {
		return &phaseError{phase: "arguments", err: errors.New("nil context")}
	}
	if err := ctx.Err(); err != nil {
		return &phaseError{phase: "open", err: err}
	}
	graph, err := loadGraph(path)
	if err != nil {
		return err
	}
	return Run(ctx, graph, opts)
}
func loadGraph(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, &phaseError{phase: "load", err: err}
	}
	if json.Valid(raw) {
		graph, err := decodeJSONGraph(raw)
		if err != nil {
			return nil, &phaseError{phase: "parse", err: err}
		}
		return graph, nil
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		return nil, &phaseError{phase: "parse", err: err}
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, &phaseError{phase: "parse", err: errors.New("configuration must be an object")}
	}
	if err := validateYAML(doc.Content[0], make(map[*yaml.Node]bool)); err != nil {
		return nil, &phaseError{phase: "parse", err: err}
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			err = errors.New("configuration must contain exactly one document")
		}
		return nil, &phaseError{phase: "parse", err: err}
	}
	var graph map[string]any
	if err := doc.Decode(&graph); err != nil {
		return nil, &phaseError{phase: "parse", err: err}
	}
	return graph, nil
}
func validateYAML(n *yaml.Node, seen map[*yaml.Node]bool) error {
	if n == nil || seen[n] {
		return nil
	}
	seen[n] = true
	if n.Kind == yaml.AliasNode {
		return validateYAML(n.Alias, seen)
	}
	if n.Kind == yaml.MappingNode {
		keys := make(map[string]bool, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			aliases := map[*yaml.Node]bool{}
			for key != nil && key.Kind == yaml.AliasNode {
				if aliases[key] {
					return fmt.Errorf("line %d: cyclic configuration key alias", n.Content[i].Line)
				}
				aliases[key] = true
				key = key.Alias
			}
			if key == nil {
				return fmt.Errorf("line %d: invalid configuration key alias", n.Content[i].Line)
			}
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" {
				return fmt.Errorf("line %d: configuration keys must be strings", key.Line)
			}
			if keys[key.Value] {
				return fmt.Errorf("line %d: duplicate configuration key", key.Line)
			}
			keys[key.Value] = true
		}
	}
	for _, child := range n.Content {
		if err := validateYAML(child, seen); err != nil {
			return err
		}
	}
	return nil
}

// Standard JSON decoding supports surrogate-pair escapes that yaml.v3 rejects.
// Tokens preserve duplicate keys until validation and UseNumber preserves ints.
func decodeJSONGraph(raw []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	value, err := readJSONValue(decoder)
	if err != nil {
		return nil, err
	}
	graph, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("configuration must be an object")
	}
	return graph, nil
}
func readJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := map[string]any{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("configuration keys must be strings")
			}
			if _, exists := object[key]; exists {
				return nil, errors.New("duplicate configuration key")
			}
			value, err := readJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		_, err := decoder.Token()
		return object, err
	case json.Delim('['):
		array := []any{}
		for decoder.More() {
			value, err := readJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		_, err := decoder.Token()
		return array, err
	default:
		return token, nil
	}
}
