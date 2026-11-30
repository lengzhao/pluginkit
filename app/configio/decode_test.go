package configio

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDecodeStrictDocuments(t *testing.T) {
	graph, err := Decode(Document{Data: []byte(`{"n":9007199254740993,"s":"\ud83d\ude00"}`), Origin: "input"})
	if err != nil || graph["n"] != json.Number("9007199254740993") || graph["s"] != "😀" {
		t.Fatalf("%#v %v", graph, err)
	}
	for _, body := range []string{"", "null", "[]", "a: 1\n---\na: 2", "a: {1: secret}", `{"a":1,"\u0061":2}`, "a: &key x\nb: {*key: 1, x: 2}"} {
		_, err := Decode(Document{Data: []byte(body), Origin: "input"})
		var pe *ParseError
		if !errors.As(err, &pe) || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), `file="input"`) {
			t.Fatalf("unsafe/missing parse error: %q: %v", body, err)
		}
	}
}
