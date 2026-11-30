package build

import "reflect"

// snapshotConfig copies only comparison data, never the constructor argument.
// Unsupported private references, opaque values and very deep/cyclic graphs
// retain the existing independent prepareConfig path. No unsafe access is used.
func snapshotConfig(v reflect.Value) (reflect.Value, bool) {
	budget := 1024
	return snapshotValue(v, 0, &budget)
}

func snapshotValue(v reflect.Value, depth int, budget *int) (reflect.Value, bool) {
	*budget--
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
				if referenceType(v.Field(i).Type()) {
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
		return v, true
	}
}
func referenceType(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return true
	case reflect.Array:
		return referenceType(t.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if referenceType(t.Field(i).Type) {
				return true
			}
		}
	}
	return false
}
