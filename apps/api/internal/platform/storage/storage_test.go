package storage

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestLocal(t *testing.T) {
	s, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.Put(ctx, "logos/abc.png", strings.NewReader("png")); err != nil {
		t.Fatal(err)
	}
	r, err := s.Open(ctx, "logos/abc.png")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if string(b) != "png" {
		t.Fatalf("read %q", b)
	}
	if err := s.Delete(ctx, "logos/abc.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(ctx, "logos/abc.png"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	for _, bad := range []string{"../x", "/etc/passwd", "a/../b", "logos//x", "", "Logos/x"} {
		if err := s.Put(ctx, bad, strings.NewReader("x")); err == nil {
			t.Errorf("key %q accepted", bad)
		}
	}
}
