package render

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/document"
)

// Visual regression tests, no browser: every built-in template is rendered to
// PNG with fixed fixtures and compared with golden images in testdata/golden.
// Typst output is deterministic (pinned binary and fonts, fixed timestamp), so
// the tolerance only has to absorb anti-aliasing noise.
//
// After an intended visual change, regenerate the goldens and review them:
//
//	go test ./internal/render -run Golden -update
var update = flag.Bool("update", false, "rewrite golden images")

const (
	goldenDir = "testdata/golden"
	goldenPPI = 40 // small files (~1.7 MB in all); enough to catch layout and colour changes
	// A pixel differs when any channel differs by more than this (0-255).
	pixelTolerance = 32
	// A page fails when more than this share of its pixels differ.
	maxDiffRatio = 0.002
)

// goldenSamples are the fixtures rendered with every template: a one-page
// invoice, a long two-page one, and one with optional fields left empty.
var goldenSamples = []string{"short", "long", "missing"}

type goldenCase struct {
	name string
	spec design.Spec
	doc  string
}

func goldenCases(t *testing.T) []goldenCase {
	var out []goldenCase
	for _, base := range design.Builtins() {
		for _, sample := range goldenSamples {
			for _, size := range []string{"a4", "letter"} {
				s := base
				s.Page.Size = size
				out = append(out, goldenCase{fmt.Sprintf("%s-%s-%s", base.ID, sample, size), s, sample})
			}
		}
		if base.HasDark() {
			out = append(out, goldenCase{base.ID + "-dark-short-a4", design.Resolve(base, design.VariantDark), "short"})
		}
	}
	if len(out) == 0 {
		t.Fatal("no built-in templates")
	}
	// Level B edits (rearranged rows, spans, style overrides, decorations) on
	// both page sizes, with a one-page and a two-page invoice.
	lb := levelBSpec(t)
	for _, sample := range []string{"short", "long"} {
		for _, size := range []string{"a4", "letter"} {
			s := lb
			s.Page.Size = size
			out = append(out, goldenCase{fmt.Sprintf("levelb-%s-%s", sample, size), s, sample})
		}
	}
	return out
}

// levelBSpec is the Grid template after Level B editing: see testdata/levelb.json.
func levelBSpec(t *testing.T) design.Spec {
	t.Helper()
	raw, err := os.ReadFile("testdata/levelb.json")
	if err != nil {
		t.Fatal(err)
	}
	var s design.Spec
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"a4", "letter"} {
		s.Page.Size = size
		for _, is := range design.Validate(s) {
			t.Errorf("levelb (%s): %s %s: %s", size, is.Severity, is.Path, is.Message)
		}
	}
	s.Page.Size = "a4"
	return s
}

func TestGolden(t *testing.T) {
	r := newTestRendererPPI(t, goldenPPI)
	if *update {
		if err := os.RemoveAll(goldenDir); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(goldenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Mismatches are written to one temp dir, created on the first failure.
	failDir := sync.OnceValue(func() string {
		d, _ := os.MkdirTemp("", "invoice-golden-")
		return d
	})
	for _, c := range goldenCases(t) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc, err := document.Sample(c.doc)
			if err != nil {
				t.Fatal(err)
			}
			out, err := r.Render(context.Background(), doc, c.spec, FormatPNG)
			if err != nil {
				t.Fatal(err)
			}
			if *update {
				for i, page := range out.Pages {
					if err := os.WriteFile(goldenPath(c.name, i), page, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				return
			}
			want, _ := filepath.Glob(filepath.Join(goldenDir, c.name+"-p*.png"))
			if len(want) != len(out.Pages) {
				t.Fatalf("rendered %d pages, golden has %d (regenerate with -update if intended)", len(out.Pages), len(want))
			}
			for i, page := range out.Pages {
				name := fmt.Sprintf("%s-p%d", c.name, i+1)
				diff, ratio, err := compareGolden(goldenPath(c.name, i), page)
				if err != nil {
					t.Errorf("%s: %v", name, err)
				} else if ratio <= maxDiffRatio {
					continue
				} else {
					t.Errorf("%s: %.3f%% of pixels differ (limit %.3f%%)", name, ratio*100, maxDiffRatio*100)
				}
				actual := filepath.Join(failDir(), name+"-actual.png")
				_ = os.WriteFile(actual, page, 0o644)
				t.Logf("actual: %s", actual)
				if diff != nil {
					dp := filepath.Join(failDir(), name+"-diff.png")
					if f, err := os.Create(dp); err == nil {
						_ = png.Encode(f, diff)
						_ = f.Close()
						t.Logf("diff:   %s", dp)
					}
				}
			}
		})
	}
}

func goldenPath(name string, page int) string {
	return filepath.Join(goldenDir, fmt.Sprintf("%s-p%d.png", name, page+1))
}

// compareGolden returns a diff image (differing pixels in red over a faded
// copy of the golden) and the share of pixels that differ.
func compareGolden(path string, got []byte) (image.Image, float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	want, err := png.Decode(f)
	if err != nil {
		return nil, 0, fmt.Errorf("golden: %w", err)
	}
	have, err := png.Decode(bytes.NewReader(got))
	if err != nil {
		return nil, 0, fmt.Errorf("rendered: %w", err)
	}
	if want.Bounds() != have.Bounds() {
		return nil, 1, fmt.Errorf("size %v, golden %v", have.Bounds().Size(), want.Bounds().Size())
	}
	b := want.Bounds()
	diff := image.NewRGBA(b)
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			w := color.NRGBAModel.Convert(want.At(x, y)).(color.NRGBA)
			h := color.NRGBAModel.Convert(have.At(x, y)).(color.NRGBA)
			if channelDiff(w, h) > pixelTolerance {
				n++
				diff.Set(x, y, color.NRGBA{R: 230, A: 255})
				continue
			}
			g := uint8((int(w.R) + int(w.G) + int(w.B)) / 3)
			g = 255 - (255-g)/4
			diff.Set(x, y, color.NRGBA{R: g, G: g, B: g, A: 255})
		}
	}
	return diff, float64(n) / float64(b.Dx()*b.Dy()), nil
}

func channelDiff(a, b color.NRGBA) int {
	d := 0
	for _, p := range [][2]uint8{{a.R, b.R}, {a.G, b.G}, {a.B, b.B}, {a.A, b.A}} {
		v := int(p[0]) - int(p[1])
		if v < 0 {
			v = -v
		}
		d = max(d, v)
	}
	return d
}

// The "missing" fixture leaves out the logo, payment details, notes and tax
// IDs and has a very long client name and address. Every template must still
// render it on one page with every content component placed.
func TestMissingFieldsFixture(t *testing.T) {
	r := newTestRenderer(t)
	doc, err := document.Sample("missing")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Business.Logo != nil || doc.Payment != nil || doc.Notes != "" || doc.Client.TaxID != "" {
		t.Fatal("the missing fixture should have no logo, payment details, notes or tax ID")
	}
	for _, spec := range design.Builtins() {
		for _, size := range []string{"a4", "letter"} {
			t.Run(spec.ID+"/"+size, func(t *testing.T) {
				spec.Page.Size = size
				out, err := r.Render(context.Background(), doc, spec, FormatSVG)
				if err != nil {
					t.Fatal(err)
				}
				if len(out.Pages) != 1 {
					t.Errorf("got %d pages, want 1", len(out.Pages))
				}
				got := map[string]bool{}
				for _, e := range out.Elements {
					got[e.ID] = true
				}
				for id, c := range spec.Components {
					switch c.Type {
					case "lineItems", "totals", "client", "business":
						if !got[id] {
							t.Errorf("no box for %s", id)
						}
					}
				}
			})
		}
	}
}
