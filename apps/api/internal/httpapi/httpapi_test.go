package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/render"
)

func TestTemplatesAndRegistry(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(http.MethodGet, "/api/v1/design/templates", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"grid"`) {
		t.Fatalf("templates: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/design/templates/nope", nil); rec.Code != 404 {
		t.Fatalf("missing template: %d", rec.Code)
	}
	rec = ts.do(http.MethodGet, "/api/v1/design/registry", nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "$schema") {
		t.Fatalf("registry: %d %s", rec.Code, rec.Body)
	}
}

func TestPreviewValidation(t *testing.T) {
	ts := newTestServer(t)
	spec, _ := design.Builtin("margin")

	bad := spec
	bad.Theme.Fonts.Body = "Papyrus"
	rec := ts.do(http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": bad})
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "body.spec.theme.fonts.body") {
		t.Fatalf("expected 422 with location, got %d %s", rec.Code, rec.Body)
	}

	schemaBad := spec
	schemaBad.Page.Size = "a3"
	if rec := ts.do(http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": schemaBad}); rec.Code != 422 {
		t.Fatalf("schema violation: expected 422, got %d", rec.Code)
	}
}

func TestPreviewAndPDF(t *testing.T) {
	ts := newTestServer(t)
	ts.createProfile("Example Studio") // setup always creates one
	ts.requireRenderer()
	spec, _ := design.Builtin("margin")

	// A design without a dark variant renders its default look when dark is asked for.
	rec := ts.do(http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": spec, "variant": "dark", "sample": "long"})
	if rec.Code != 200 {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	out := decode[struct {
		Pages    []string         `json:"pages"`
		Elements []render.Element `json:"elements"`
		Variant  string           `json:"variant"`
	}](t, rec)
	if len(out.Pages) != 2 || len(out.Elements) == 0 || out.Variant != "default" {
		t.Fatalf("pages=%d elements=%d variant=%s", len(out.Pages), len(out.Elements), out.Variant)
	}

	rec = ts.do(http.MethodPost, "/api/v1/design/pdf", map[string]any{"spec": spec})
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(rec.Body.String(), "%PDF-") {
		t.Fatalf("pdf: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestWebFallback(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(http.MethodGet, "/invoices/123", nil)
	if rec.Code != 200 {
		t.Fatalf("SPA fallback: %d", rec.Code)
	}
	// Only the app's own scripts may run; the page can't be framed.
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self'", "object-src 'none'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q lacks %q", csp, want)
		}
	}
	if rec := ts.do(http.MethodGet, "/api/unknown", nil); rec.Code != 404 {
		t.Fatalf("unknown API path: %d", rec.Code)
	}
}

func TestAuthRequired(t *testing.T) {
	ts := newTestServer(t)
	if rec := ts.anon(http.MethodGet, "/api/v1/design/templates", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: want 401, got %d %s", rec.Code, rec.Body)
	}
	if rec := ts.anon(http.MethodGet, "/api/v1/health", nil); rec.Code == http.StatusUnauthorized {
		t.Fatalf("health must be public")
	}
	bogus := &http.Cookie{Name: "is_session", Value: "not-a-real-token"}
	if rec := ts.send(http.MethodGet, "/api/v1/design/templates", nil, bogus, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bogus session: want 401, got %d", rec.Code)
	}
	// Cross-site writes are refused even with a valid session.
	cross := http.Header{"Origin": {"https://evil.example"}}
	if rec := ts.send(http.MethodPost, "/api/v1/design/validate", map[string]any{}, ts.cookie, cross); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST: want 403, got %d", rec.Code)
	}
	same := http.Header{"Origin": {"http://example.com"}}
	if rec := ts.send(http.MethodPost, "/api/v1/design/validate", map[string]any{}, ts.cookie, same); rec.Code == http.StatusForbidden {
		t.Fatalf("same-origin POST refused: %s", rec.Body)
	}
}

func TestOpenAPIMarksPublicOperations(t *testing.T) {
	_, api := New(Deps{})
	doc := api.OpenAPI()
	if len(doc.Security) == 0 {
		t.Fatal("API must require the session scheme by default")
	}
	health := doc.Paths["/api/v1/health"].Get
	if health == nil || health.Security == nil || len(health.Security) != 0 {
		t.Fatalf("health must be marked public in OpenAPI: %+v", health)
	}
}
