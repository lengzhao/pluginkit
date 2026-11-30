package manager

// ImportError classifies failures of FromYAMLWithRoot without displaying document
// values. Category is "yaml", "root" or "structure". Unwrap retains the cause.
// The legacy FromYAML importer keeps its existing error behavior.
type ImportError struct {
	Category string
	cause    error
}

func (e *ImportError) Error() string {
	switch e.Category {
	case "yaml":
		return "invalid YAML document"
	case "root":
		return "selected root is missing or empty"
	case "structure":
		return "invalid document structure"
	default:
		return "invalid imported document"
	}
}
func (e *ImportError) Unwrap() error { return e.cause }
