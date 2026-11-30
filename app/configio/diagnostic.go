package configio

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// All categories are fixed strings chosen by the parser, never config data or
// third-party error messages. Keep the original cause on phaseError unchanged.
type parseDiagnostic struct {
	category     string
	file         string
	line, column int
	offset       int64
}

func (d *parseDiagnostic) Error() string {
	text := ""
	if d.file != "" {
		text = fmt.Sprintf("file=%q: ", d.file)
	}
	if d.line > 0 {
		text += fmt.Sprintf("line=%d column=%d: ", d.line, d.column)
	}
	return text + d.category
}
func diagnosticAt(category string, node *yaml.Node) *parseDiagnostic {
	d := &parseDiagnostic{category: category}
	if node != nil {
		d.line = node.Line
		d.column = node.Column
	}
	return d
}
func parseFailure(path string, raw []byte, err error, category string, node *yaml.Node) error {
	d := diagnosticAt(category, node)
	if known, ok := err.(*parseDiagnostic); ok {
		copy := *known
		d = &copy
	}
	d.file = path
	if d.offset > 0 {
		d.line, d.column = 1, 1
		for i, b := range string(raw) {
			if int64(i) >= d.offset {
				break
			}
			if b == '\n' {
				d.line++
				d.column = 1
			} else {
				d.column++
			}
		}
	}
	return &ParseError{cause: err, diagnostic: d}
}

// ParseError displays only safe parser diagnostics while retaining its cause.
type ParseError struct {
	cause      error
	diagnostic *parseDiagnostic
}

func (e *ParseError) Error() string { return e.diagnostic.Error() }
func (e *ParseError) Unwrap() error { return e.cause }
