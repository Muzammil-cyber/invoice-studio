package imageutil

import (
	"os"
	"testing"
)

// Run with TRIM_FILE=<path> to trim an image in place (used for sample assets).
func TestTrimFile(t *testing.T) {
	path := os.Getenv("TRIM_FILE")
	if path == "" {
		t.Skip("set TRIM_FILE to trim a file")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := TrimPNG(src, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
}
