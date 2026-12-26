// Package imageutil prepares uploaded images (logos) for documents.
package imageutil

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
)

// TrimPNG crops fully transparent borders from a PNG, keeping a margin of
// `pad` pixels, so logos fill the space a design gives them. Images without
// transparent borders are returned unchanged.
func TrimPNG(src []byte, pad int) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("decode png: %w", err)
	}
	b := img.Bounds()
	// Count clearly visible pixels per row and column. A row or column counts
	// as content only when it has more than a few, so isolated specks of dust
	// or noise near the edges don't stop the trim.
	cols := make([]int, b.Dx())
	rows := make([]int, b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0x4000 { // over 25% opacity
				cols[x-b.Min.X]++
				rows[y-b.Min.Y]++
			}
		}
	}
	first := func(counts []int, limit int) int {
		for i, c := range counts {
			if c > limit {
				return i
			}
		}
		return -1
	}
	last := func(counts []int, limit int) int {
		for i := len(counts) - 1; i >= 0; i-- {
			if counts[i] > limit {
				return i
			}
		}
		return -1
	}
	colLimit, rowLimit := max(2, b.Dy()/100), max(2, b.Dx()/100)
	minX, maxX := first(cols, colLimit), last(cols, colLimit)
	minY, maxY := first(rows, rowLimit), last(rows, rowLimit)
	if minX < 0 || minY < 0 { // nothing substantial
		return src, nil
	}
	minX, maxX, minY, maxY = minX+b.Min.X, maxX+b.Min.X, minY+b.Min.Y, maxY+b.Min.Y
	crop := image.Rect(minX-pad, minY-pad, maxX+1+pad, maxY+1+pad).Intersect(b)
	if crop == b {
		return src, nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	draw.Draw(out, out.Bounds(), img, crop.Min, draw.Src)
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
