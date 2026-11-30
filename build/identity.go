package build

import "reflect"

// objectIdentity preserves the managed staging pointer-identity rule.
// The key alone does not keep the object alive; index entries retain records.
type objectIdentity struct {
	typ  reflect.Type
	addr uintptr
}

func objectKey(value any) (objectIdentity, bool) {
	v := reflect.ValueOf(value)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.Type().Elem().Size() == 0 {
		return objectIdentity{}, false
	}
	return objectIdentity{typ: v.Type(), addr: v.Pointer()}, true
}
