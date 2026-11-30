package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
			return nil, parseFailure(path, raw, err, "invalid JSON configuration", nil)
		}
		return graph, nil
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		category := "invalid YAML syntax"
		if err == io.EOF {
			category = "empty document"
		}
		return nil, parseFailure(path, raw, err, category, nil)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		at := &doc
		if len(doc.Content) > 0 {
			at = doc.Content[0]
		}
		return nil, parseFailure(path, raw, errors.New("configuration must be an object"), "expected an object document", at)
	}
	if err := validateYAML(doc.Content[0], make(map[*yaml.Node]bool)); err != nil {
		return nil, parseFailure(path, raw, err, "invalid YAML configuration", nil)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			err = errors.New("configuration must contain exactly one document")
			at := &extra
			if len(extra.Content) > 0 {
				at = extra.Content[0]
			}
			return nil, parseFailure(path, raw, err, "multiple documents", at)
		}
		return nil, parseFailure(path, raw, err, "invalid YAML syntax", nil)
	}
	var graph map[string]any
	if err := doc.Decode(&graph); err != nil {
		return nil, parseFailure(path, raw, err, "invalid YAML value", nil)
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
					return diagnosticAt("cyclic key alias", n.Content[i])
				}
				aliases[key] = true
				key = key.Alias
			}
			if key == nil {
				return diagnosticAt("invalid key alias", n.Content[i])
			}
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" {
				return diagnosticAt("key must be a string", n.Content[i])
			}
			if keys[key.Value] {
				return diagnosticAt("duplicate key", n.Content[i])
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
		return nil, &parseDiagnostic{category: "expected an object document", line: 1, column: 1, offset: int64(len(raw) - len(bytes.TrimLeft(raw, " \r\n\t")))}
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
				return nil, &parseDiagnostic{category: "duplicate key", offset: decoder.InputOffset()}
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
