package render

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/document"
)

// repoRoot is relative to this package directory.
const repoRoot = "../../../.."

func newTestRenderer(t *testing.T) *Renderer { return newTestRendererPPI(t, 0) }

// newTestRendererPPI skips the test when Typst or the bundled fonts are
// missing, so a fresh checkout without `make setup` still passes.
func newTestRendererPPI(t *testing.T, ppi int) *Renderer {
	t.Helper()
	bin := filepath.Join(repoRoot, ".tools", "bin", "typst")
	if env := os.Getenv("TYPST_BIN"); env != "" {
		bin = env
	}
	if _, err := os.Stat(bin); err != nil {
		t.Skip("typst binary not found; run scripts/fetch-typst.sh")
	}
	abs, _ := filepath.Abs(bin)
	fonts, _ := filepath.Abs(filepath.Join(repoRoot, "fonts"))
	if ttf, _ := filepath.Glob(filepath.Join(fonts, "*.ttf")); len(ttf) == 0 {
		t.Skip("fonts not found; run scripts/fetch-fonts.sh")
	}
	r, err := New(Config{TypstBin: abs, FontDir: fonts, WorkDir: t.TempDir(), PNGPPI: ppi})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRenderAllTemplates(t *testing.T) {
	r := newTestRenderer(t)
	ctx := context.Background()
	for _, spec := range design.Builtins() {
		for _, sample := range document.SampleNames {
			doc, err := document.Sample(sample)
			if err != nil {
				t.Fatal(err)
			}
			t.Run(spec.ID+"/"+sample, func(t *testing.T) {
				out, err := r.Render(ctx, doc, spec, FormatSVG)
				if err != nil {
					t.Fatal(err)
				}
				wantPages := map[string]int{"short": 1, "long": 2}[sample]
				if len(out.Pages) != wantPages {
					t.Fatalf("got %d pages, want %d", len(out.Pages), wantPages)
				}
				if !bytes.HasPrefix(bytes.TrimSpace(out.Pages[0]), []byte("<svg")) {
					t.Fatal("page 1 is not SVG")
				}
				// Every placed, visible component must have a box.
				got := map[string][]Element{}
				for _, e := range out.Elements {
					got[e.ID] = append(got[e.ID], e)
					if e.Width <= 0 || e.Height < 0 {
						t.Errorf("%s: bad box %+v", e.ID, e)
					}
				}
				for _, row := range spec.Layout.Rows {
					for _, cell := range row.Cells {
						for _, id := range cell.Components {
							if len(got[id]) == 0 {
								t.Errorf("no box for %s", id)
							}
						}
					}
				}
				// The long sample's table must span both pages.
				if sample == "long" && len(got["lineItems"]) != 2 {
					t.Errorf("lineItems boxes: %+v", got["lineItems"])
				}
			})
		}
	}
}

func TestRenderPDFAndPNG(t *testing.T) {
	r := newTestRenderer(t)
	spec, _ := design.Builtin("spec")
	doc, _ := document.Sample("short")
	pdf, err := r.Render(context.Background(), doc, spec, FormatPDF)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf.PDF, []byte("%PDF-")) {
		t.Fatal("not a PDF")
	}
	png, err := r.Render(context.Background(), doc, design.Resolve(spec, design.VariantDark), FormatPNG)
	if err != nil {
		t.Fatal(err)
	}
	if len(png.Pages) != 1 || !bytes.HasPrefix(png.Pages[0], []byte("\x89PNG")) {
		t.Fatal("not a PNG")
	}
}

func TestUserTextIsNotCode(t *testing.T) {
	r := newTestRenderer(t)
	spec, _ := design.Builtin("margin")
	doc, _ := document.Sample("short")
	// Typst markup and code in user fields must render literally.
	doc.Client.Name = `#read("/main.typ") $x^2$ *bold* #panic("boom")`
	doc.Notes = `#import "/lib/util.typ": * ]] )) }}`
	if _, err := r.Render(context.Background(), doc, spec, FormatPDF); err != nil {
		t.Fatalf("user text broke the render: %v", err)
	}
}

func TestLetterSize(t *testing.T) {
	r := newTestRenderer(t)
	spec, _ := design.Builtin("grid")
	spec.Page.Size = "letter"
	doc, _ := document.Sample("long")
	out, err := r.Render(context.Background(), doc, spec, FormatSVG)
	if err != nil {
		t.Fatal(err)
	}
	if out.PageSize.Width != 612 || len(out.Pages) < 2 {
		t.Fatalf("letter: %+v, %d pages", out.PageSize, len(out.Pages))
	}
}

func TestAssetNamesAreRestricted(t *testing.T) {
	r := newTestRenderer(t)
	spec, _ := design.Builtin("margin")
	for _, name := range []string{"../escape.png", "/etc/passwd.png", "logo.typ", "a/b.png", ""} {
		doc, _ := document.Sample("short")
		doc.Assets = map[string][]byte{name: []byte("x")}
		if _, err := r.Render(context.Background(), doc, spec, FormatPDF); err == nil {
			t.Errorf("asset %q was accepted", name)
		}
	}
	// A logo pointing at a missing asset is dropped, not a failure.
	doc, _ := document.Sample("short")
	missing := "missing.png"
	doc.Business.Logo = &missing
	if _, err := r.Render(context.Background(), doc, spec, FormatPDF); err != nil {
		t.Fatalf("missing logo should be ignored: %v", err)
	}
}
