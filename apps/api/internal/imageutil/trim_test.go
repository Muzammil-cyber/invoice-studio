package imageutil

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestTrimPNG(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 100, 80))
	for y := 30; y < 50; y++ {
		for x := 20; x < 60; x++ {
			src.Set(x, y, color.NRGBA{10, 20, 30, 255})
		}
	}
	src.Set(2, 2, color.NRGBA{255, 255, 255, 255}) // a stray speck must not stop the trim
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	out, err := TrimPNG(buf.Bytes(), 2)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Size(); got != (image.Point{44, 24}) {
		t.Fatalf("trimmed size %v, want 44x24", got)
	}
}
