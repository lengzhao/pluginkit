package build

import (
	"reflect"
	"testing"
)

// Frozen pre-index predicate, independent of objectKey.
func originalSameObject(a, b any) bool {
	if a == nil || b == nil {
		return false
	}
	av, bv := reflect.ValueOf(a), reflect.ValueOf(b)
	return av.Type() == bv.Type() && av.Kind() == reflect.Pointer && av.Type().Elem().Size() != 0 && av.Pointer() == bv.Pointer()
}

type identityPointer *int

func TestObjectKeyMatchesOriginalIdentity(t *testing.T) {
	a, b := new(int), new(int)
	var nilInt *int
	var nilString *string
	s := []int{1, 2}
	for _, tc := range []struct {
		name                 string
		a, b                 any
		validA, validB, same bool
	}{
		{"nil", nil, nil, false, false, false},
		{"same", a, a, true, true, true},
		{"equal-content", a, b, true, true, false},
		{"named-pointer", a, identityPointer(a), true, true, false},
		{"typed-nil", nilInt, nilInt, true, true, true},
		{"different-nil-types", nilInt, nilString, true, true, false},
		{"zero-size", new(struct{}), new(struct{}), false, false, false},
		{"scalar", 1, 1, false, false, false},
		{"map", map[string]int{}, map[string]int{}, false, false, false},
		{"slice", s, s[:1], false, false, false},
		{"func", func() {}, func() {}, false, false, false},
		{"chan", make(chan int), make(chan int), false, false, false},
		{"opaque-pointer", reflect.ValueOf(a).UnsafePointer(), reflect.ValueOf(a).UnsafePointer(), false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ka, oa := objectKey(tc.a)
			kb, ob := objectKey(tc.b)
			if oa != tc.validA || ob != tc.validB {
				t.Fatalf("key validity: %v %v", oa, ob)
			}
			same := oa && ob && ka == kb
			if same != tc.same || originalSameObject(tc.a, tc.b) != tc.same {
				t.Fatalf("identity=%v want %v", same, tc.same)
			}
		})
	}
}
