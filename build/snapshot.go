package build

import (
	"math"
	"reflect"
)

// snapshotConfig copies only comparison data, never the constructor argument.
// Unsupported private references, opaque/NaN values and very deep/cyclic graphs
// retain the existing independent prepareConfig path. No unsafe access is used.
func snapshotConfig(v reflect.Value) (reflect.Value, bool) {
	budget := 1024
	return snapshotValue(v, 0, &budget)
}

func snapshotValue(v reflect.Value, depth int, budget *int) (reflect.Value, bool) {
	*budget -= 1
	if depth > 64 || *budget < 0 {
		return reflect.Value{}, false
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return reflect.Zero(v.Type()), true
		}
		child, ok := snapshotValue(v.Elem(), depth+1, budget)
		if !ok {
			return reflect.Value{}, false
		}
		out := reflect.New(v.Type().Elem())
		out.Elem().Set(child)
		if out.Type() != v.Type() {
			out = out.Convert(v.Type())
		}
		return out, true
	case reflect.Interface:
		if v.IsNil() {
			return reflect.Zero(v.Type()), true
		}
		child, ok := snapshotValue(v.Elem(), depth+1, budget)
		if !ok {
			return reflect.Value{}, false
		}
		out := reflect.New(v.Type()).Elem()
		out.Set(child)
		return out, true
	case reflect.Map:
		if v.IsNil() {
			return reflect.Zero(v.Type()), true
		}
		if v.Len() > *budget/2 {
			return reflect.Value{}, false
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		iter := v.MapRange()
		for iter.Next() {
			key, ok := snapshotValue(iter.Key(), depth+1, budget)
			if !ok || !key.Equal(iter.Key()) {
				return reflect.Value{}, false
			}
			child, ok := snapshotValue(iter.Value(), depth+1, budget)
			if !ok {
				return reflect.Value{}, false
			}
			out.SetMapIndex(key, child)
		}
		return out, true
	case reflect.Slice, reflect.Array:
		if v.Len() > *budget {
			return reflect.Value{}, false
		}
		var out reflect.Value
		if v.Kind() == reflect.Slice {
			if v.IsNil() {
				return reflect.Zero(v.Type()), true
			}
			out = reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		} else {
			out = reflect.New(v.Type()).Elem()
		}
		for i := 0; i < v.Len(); i++ {
			child, ok := snapshotValue(v.Index(i), depth+1, budget)
			if !ok {
				return reflect.Value{}, false
			}
			out.Index(i).Set(child)
		}
		return out, true
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).PkgPath != "" {
				if !privateSnapshotSafe(v.Field(i), depth+1, budget) {
					return reflect.Value{}, false
				}
				continue
			}
			child, ok := snapshotValue(v.Field(i), depth+1, budget)
			if !ok {
				return reflect.Value{}, false
			}
			out.Field(i).Set(child)
		}
		return out, true
	case reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return reflect.Value{}, false
	default:
		if scalarNaN(v) {
			return reflect.Value{}, false
		}
		return v, true
	}
}

// Private scalar state can be copied as part of the whole struct. References
// and non-reflexive values retain the legacy path; NaN behind a shared pointer,
// map or slice otherwise loses DeepEqual's original identity shortcut.
func privateSnapshotSafe(v reflect.Value, depth int, budget *int) bool {
	*budget -= 1
	if depth > 64 || *budget < 0 {
		return false
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return false
	case reflect.Array:
		if v.Len() > *budget {
			return false
		}
		for i := 0; i < v.Len(); i++ {
			if !privateSnapshotSafe(v.Index(i), depth+1, budget) {
				return false
			}
		}
	case reflect.Struct:
		if v.NumField() > *budget {
			return false
		}
		for i := 0; i < v.NumField(); i++ {
			if !privateSnapshotSafe(v.Field(i), depth+1, budget) {
				return false
			}
		}
	default:
		return !scalarNaN(v)
	}
	return true
}
func scalarNaN(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		return math.IsNaN(v.Float())
	case reflect.Complex64, reflect.Complex128:
		value := v.Complex()
		return math.IsNaN(real(value)) || math.IsNaN(imag(value))
	}
	return false
}
