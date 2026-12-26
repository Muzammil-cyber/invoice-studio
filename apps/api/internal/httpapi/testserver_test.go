package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/auth"
	"invoice-studio/api/internal/platform/auth/authtest"
	"invoice-studio/api/internal/platform/database/dbtest"
	"invoice-studio/api/internal/platform/storage"
	"invoice-studio/api/internal/render"
)

// testServer is a full API server with its own database, storage and a signed-in
// session. Use ts.do for signed-in requests and ts.anon for signed-out ones.
type testServer struct {
	t      *testing.T
	h      http.Handler
	d      Deps
	owner  dbq.Owner
	cookie *http.Cookie
}

// newTestServer builds a test server; opts may adjust its Deps (e.g. set an
// AI provider) before the router is built.
func newTestServer(t *testing.T, opts ...func(*Deps)) *testServer {
	t.Helper()
	pool := dbtest.New(t)
	q := dbq.New(pool)
	svc := auth.NewService(q, false)
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := Deps{Renderer: testRenderer(t), DB: pool, Queries: q, Auth: svc, Storage: store}
	for _, o := range opts {
		o(&d)
	}
	h, _ := New(d)
	owner, cookie := authtest.SignIn(t, q, svc)
	return &testServer{t: t, h: h, d: d, owner: owner, cookie: cookie}
}

// testRenderer returns a renderer, or nil when Typst or fonts are not installed
// (run `make setup`); tests that need it skip with requireRenderer.
func testRenderer(t *testing.T) *render.Renderer {
	t.Helper()
	root := "../../../.."
	bin, _ := filepath.Abs(filepath.Join(root, ".tools", "bin", "typst"))
	fonts, _ := filepath.Abs(filepath.Join(root, "fonts"))
	if _, err := os.Stat(bin); err != nil {
		return nil
	}
	r, err := render.New(render.Config{TypstBin: bin, FontDir: fonts, WorkDir: t.TempDir()})
	if err != nil {
		t.Logf("renderer unavailable: %v", err)
		return nil
	}
	return r
}

func (ts *testServer) requireRenderer() {
	ts.t.Helper()
	if ts.d.Renderer == nil {
		ts.t.Skip("Typst or fonts not installed: run make setup")
	}
}

// do sends a signed-in JSON request. body may be nil, a string (sent as is) or any
// value (JSON-encoded).
func (ts *testServer) do(method, path string, body any) *httptest.ResponseRecorder {
	ts.t.Helper()
	return ts.send(method, path, body, ts.cookie, nil)
}

// anon sends a request without a session.
func (ts *testServer) anon(method, path string, body any) *httptest.ResponseRecorder {
	ts.t.Helper()
	return ts.send(method, path, body, nil, nil)
}

func (ts *testServer) send(method, path string, body any, cookie *http.Cookie, header http.Header) *httptest.ResponseRecorder {
	ts.t.Helper()
	var rd io.Reader = strings.NewReader("")
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	case io.Reader:
		rd = b
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			ts.t.Fatal(err)
		}
		rd = strings.NewReader(string(raw))
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header[k] = v
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, req)
	return rec
}

// decode unmarshals a response body, failing the test on error.
func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %T: %v (%s)", v, err, rec.Body)
	}
	return v
}
