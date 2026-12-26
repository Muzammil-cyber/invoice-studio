package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/render"
)

func newServer(t *testing.T) http.Handler {
	t.Helper()
	root := "../../../.."
	bin, _ := filepath.Abs(filepath.Join(root, ".tools", "bin", "typst"))
	fonts, _ := filepath.Abs(filepath.Join(root, "fonts"))
	var r *render.Renderer
	if _, err := os.Stat(bin); err == nil {
		var err error
		if r, err = render.New(render.Config{TypstBin: bin, FontDir: fonts, WorkDir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
	}
	h, _ := New(Deps{Renderer: r})
	return h
}

func do(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTemplatesAndRegistry(t *testing.T) {
	h := newServer(t)
	rec := do(t, h, http.MethodGet, "/api/v1/design/templates", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"grid"`) {
		t.Fatalf("templates: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, h, http.MethodGet, "/api/v1/design/templates/nope", nil); rec.Code != 404 {
		t.Fatalf("missing template: %d", rec.Code)
	}
	rec = do(t, h, http.MethodGet, "/api/v1/design/registry", nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "$schema") {
		t.Fatalf("registry: %d %s", rec.Code, rec.Body)
	}
}

func TestPreviewValidation(t *testing.T) {
	h := newServer(t)
	spec, _ := design.Builtin("margin")

	bad := spec
	bad.Theme.Fonts.Body = "Papyrus"
	rec := do(t, h, http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": bad})
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "body.spec.theme.fonts.body") {
		t.Fatalf("expected 422 with location, got %d %s", rec.Code, rec.Body)
	}

	schemaBad := spec
	schemaBad.Page.Size = "a3"
	if rec := do(t, h, http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": schemaBad}); rec.Code != 422 {
		t.Fatalf("schema violation: expected 422, got %d", rec.Code)
	}
}

func TestPreviewAndPDF(t *testing.T) {
	h := newServer(t)
	if _, err := os.Stat("../../../../.tools/bin/typst"); err != nil {
		t.Skip("typst binary not found")
	}
	spec, _ := design.Builtin("margin")

	// A design without a dark variant renders its default look when dark is asked for.
	rec := do(t, h, http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": spec, "variant": "dark", "sample": "long"})
	if rec.Code != 200 {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Pages    []string         `json:"pages"`
		Elements []render.Element `json:"elements"`
		Variant  string           `json:"variant"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Pages) != 2 || len(out.Elements) == 0 || out.Variant != "default" {
		t.Fatalf("pages=%d elements=%d variant=%s", len(out.Pages), len(out.Elements), out.Variant)
	}

	rec = do(t, h, http.MethodPost, "/api/v1/design/pdf", map[string]any{"spec": spec})
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(rec.Body.String(), "%PDF-") {
		t.Fatalf("pdf: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestWebFallback(t *testing.T) {
	h := newServer(t)
	if rec := do(t, h, http.MethodGet, "/invoices/123", nil); rec.Code != 200 {
		t.Fatalf("SPA fallback: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/unknown", nil); rec.Code != 404 {
		t.Fatalf("unknown API path: %d", rec.Code)
	}
}
