package file

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileSource(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(p, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	s, _ := New()
	doc, err := s.Load(context.Background(), p)
	if err != nil || doc.Origin != p || string(doc.Data) != "first" {
		t.Fatal(doc, err)
	}
	_ = os.WriteFile(p, []byte("second"), 0600)
	if string(doc.Data) != "first" {
		t.Fatal("snapshot changed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Load(ctx, p+"missing"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
