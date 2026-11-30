package build

// sameDependencies compares normalized reference maps without a JSON round trip.
// Only strings, string lists and JSON null occur here; list order and duplicates
// remain significant, and null is distinct from an empty list or object.
func sameDependencies(a, b map[string]any) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	for key, x := range a {
		y, ok := b[key]
		if !ok {
			return false
		}
		if s, ok := x.(string); ok {
			if t, ok := y.(string); !ok || s != t {
				return false
			}
			continue
		}
		n, ok := dependencyListLen(x)
		if !ok {
			return false
		}
		m, ok := dependencyListLen(y)
		if !ok || n != m {
			return false
		}
		for i := 0; i < n; i++ {
			s, ok := dependencyIDAt(x, i)
			t, other := dependencyIDAt(y, i)
			if !ok || !other || s != t {
				return false
			}
		}
	}
	return true
}
func dependencyListLen(v any) (int, bool) {
	switch v := v.(type) {
	case nil:
		return -1, true
	case []string:
		if v == nil {
			return -1, true
		}
		return len(v), true
	case []any:
		if v == nil {
			return -1, true
		}
		return len(v), true
	default:
		return 0, false
	}
}
func dependencyIDAt(v any, i int) (string, bool) {
	if list, ok := v.([]string); ok {
		return list[i], true
	}
	s, ok := v.([]any)[i].(string)
	return s, ok
}
