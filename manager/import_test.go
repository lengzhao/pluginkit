package manager

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestImportModesPreservePolicies(t *testing.T) {
	for _, tc := range []struct {
		name, data, root, category, legacyError string
		legacyOK                                bool
	}{
		{name: "loose fields", data: "main: {use: missing, config: scalar, deps: scalar}", root: "main", category: "structure", legacyOK: true},
		{name: "empty", data: "", root: "main", category: "root", legacyError: "empty yaml"},
		{name: "multiple roots", data: "a: {use: missing}\nb: {use: missing}", root: "a", legacyError: "cannot determine root: multiple unreferenced instances [a b]"},
		{name: "root before structure", data: "other: []", root: "main", category: "root", legacyError: "other: plugin must be an object"},
		{name: "empty root before syntax", data: "main: [", root: "", category: "root", legacyError: "yaml:"},
		{name: "structure", data: "main: []", root: "main", category: "structure", legacyError: "main: plugin must be an object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := FromYAML([]byte(tc.data))
			if tc.legacyOK {
				if err != nil || doc.RootID != "main" || doc.Plugin.Use != "missing" || doc.Plugin.Config != nil || doc.Plugin.Deps != nil {
					t.Fatal(doc, err)
				}
			} else if err == nil || !strings.HasPrefix(err.Error(), tc.legacyError) {
				t.Fatalf("legacy error: %v", err)
			}
			doc, err = FromYAMLWithRoot([]byte(tc.data), tc.root)
			if tc.category == "" {
				if err != nil || doc.RootID != "a" || len(doc.Shared) != 1 {
					t.Fatal(doc, err)
				}
			} else {
				var detail *ImportError
				if !errors.As(err, &detail) || detail.Category != tc.category || errors.Unwrap(detail) == nil {
					t.Fatalf("explicit import: %v", err)
				}
			}
		})
	}
}
func TestImportModesPreserveWireValues(t *testing.T) {
	text := "main: {use: missing, config: {n: 9007199254740993, name: '你好😀'}}\n---\nignored: {use: missing}"
	encoded := []byte{0xff, 0xfe}
	for _, r := range utf16.Encode([]rune(text)) {
		encoded = binary.LittleEndian.AppendUint16(encoded, r)
	}
	for _, data := range [][]byte{[]byte(text), encoded} {
		for _, explicit := range []bool{false, true} {
			var doc Document
			var err error
			if explicit {
				doc, err = FromYAMLWithRoot(data, "main")
			} else {
				doc, err = FromYAML(data)
			}
			if err != nil || doc.RootID != "main" || len(doc.Shared) != 0 || fmt.Sprint(doc.Plugin.Config["n"]) != "9007199254740993" || doc.Plugin.Config["name"] != "你好😀" {
				t.Fatalf("explicit=%v doc=%+v err=%v", explicit, doc, err)
			}
			switch doc.Plugin.Config["n"].(type) {
			case int, int64:
			default:
				t.Fatalf("integer type changed: %T (%v)", doc.Plugin.Config["n"], doc.Plugin.Config["n"])
			}

		}
	}
}
func TestExplicitImportRetainsRawCause(t *testing.T) {
	_, legacy := FromYAML([]byte("main: {use: missing, config: {n: !!int SENSITIVE_VALUE}}"))
	_, explicit := FromYAMLWithRoot([]byte("main: {use: missing, config: {n: !!int SENSITIVE_VALUE}}"), "main")
	var detail *ImportError
	if legacy == nil || !strings.Contains(legacy.Error(), "SENSITIVE_VALUE") || !errors.As(explicit, &detail) || strings.Contains(explicit.Error(), "SENSITIVE_VALUE") {
		t.Fatal(legacy, explicit)
	}
	cause := errors.Unwrap(detail)
	if cause == nil || cause.Error() != legacy.Error() || !errors.Is(explicit, cause) {
		t.Fatal("raw parser cause changed", cause)
	}
}
