package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"invoice-studio/api/internal/design"
)

func importBody(name string, content string) map[string]any {
	return map[string]any{"name": name, "content": content}
}

func TestDesignImport(t *testing.T) {
	ts := newTestServer(t)

	// Export is the spec the studio holds; importing it gives a new saved template.
	grid := decode[design.Spec](t, ts.do(http.MethodGet, "/api/v1/design/templates/grid", nil))
	grid.Theme.Colors.Accent = "#2D5A8C"
	file, _ := json.MarshalIndent(grid, "", "  ")
	rec := ts.do(http.MethodPost, "/api/v1/design/templates/import", importBody("", string(file)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	got := decode[TemplateSummary](t, rec)
	if got.Name != "Grid" || got.Builtin || got.BasedOn != "grid" || got.Version != 1 {
		t.Fatalf("imported: %+v", got)
	}
	spec := decode[design.Spec](t, ts.do(http.MethodGet, "/api/v1/design/templates/"+got.ID, nil))
	if spec.ID != got.ID || spec.Theme.Colors.Accent != "#2D5A8C" {
		t.Fatalf("imported spec: id=%s accent=%s", spec.ID, spec.Theme.Colors.Accent)
	}
	versions := decode[struct{ Items []TemplateVersionSummary }](t, ts.do(http.MethodGet, "/api/v1/design/templates/"+got.ID+"/versions", nil))
	if len(versions.Items) != 1 || versions.Items[0].Source != "import" {
		t.Fatalf("versions after import: %+v", versions.Items)
	}

	// A name given at import time wins over the file's.
	rec = ts.do(http.MethodPost, "/api/v1/design/templates/import", importBody(" Client A ", string(file)))
	if rec.Code != http.StatusCreated || decode[TemplateSummary](t, rec).Name != "Client A" {
		t.Fatalf("import with name: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := ts.d.DB.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'template.imported'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("audit entries: %d %v", n, err)
	}

	mutate := func(fn func(m map[string]any)) string {
		var m map[string]any
		_ = json.Unmarshal(file, &m)
		fn(m)
		b, _ := json.Marshal(m)
		return string(b)
	}
	cases := []struct {
		name, content, want string
	}{
		{"not json", "{ not json", "isn't valid JSON (problem on line 1)"},
		{"not an object", `["a"]`, "doesn't contain a design"},
		{"trailing content", string(file) + "{}", "extra content"},
		{"no spec version", mutate(func(m map[string]any) { delete(m, "specVersion") }), "has no specVersion"},
		{"newer spec version", mutate(func(m map[string]any) { m["specVersion"] = 2 }), "reads version 1"},
		{"unknown field", mutate(func(m map[string]any) { m["script"] = "alert(1)" }), "unexpected property"},
		{"unknown nested field", mutate(func(m map[string]any) {
			m["theme"].(map[string]any)["onload"] = "x"
		}), "body.content.theme"},
		{"out of range", mutate(func(m map[string]any) {
			m["page"].(map[string]any)["margins"].(map[string]any)["top"] = 500
		}), "body.content.page.margins.top"},
		{"bad enum", mutate(func(m map[string]any) { m["page"].(map[string]any)["size"] = "a3" }), "body.content.page.size"},
		{"unknown font", mutate(func(m map[string]any) {
			m["theme"].(map[string]any)["fonts"].(map[string]any)["heading"] = "Comic Sans"
		}), "body.content.theme.fonts.heading"},
		{"missing required component", mutate(func(m map[string]any) {
			m["components"].(map[string]any)["totals"].(map[string]any)["visible"] = false
		}), "visible totals component"},
		{"too large", `{"specVersion":1,"pad":"` + strings.Repeat("x", MaxDesignFileBytes) + `"}`, "at most 256 KB"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			invExpect(t, ts.do(http.MethodPost, "/api/v1/design/templates/import", importBody("Bad", c.content)), 422, c.want)
		})
	}
	// Nothing invalid was saved.
	list := decode[[]TemplateSummary](t, ts.do(http.MethodGet, "/api/v1/design/templates", nil))
	for _, s := range list {
		if s.Name == "Bad" {
			t.Fatal("an invalid import was saved")
		}
	}
}

func TestTemplateVersionHistory(t *testing.T) {
	ts := newTestServer(t)
	grid, _ := design.Builtin("grid")
	save := func(method, path, accent string) TemplateSummary {
		t.Helper()
		s := grid
		s.Theme.Colors.Accent = accent
		rec := ts.do(method, path, map[string]any{"name": "History", "spec": s})
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return decode[TemplateSummary](t, rec)
	}
	tpl := save(http.MethodPost, "/api/v1/design/templates", "#111111")
	base := "/api/v1/design/templates/" + tpl.ID
	save(http.MethodPut, base, "#222222")
	save(http.MethodPut, base, "#333333")

	type page struct {
		Items      []TemplateVersionSummary
		NextCursor string
	}
	// Newest first, paged by cursor.
	p1 := decode[page](t, ts.do(http.MethodGet, base+"/versions?limit=2", nil))
	if len(p1.Items) != 2 || p1.Items[0].Version != 3 || !p1.Items[0].Current || p1.Items[1].Current || p1.NextCursor == "" {
		t.Fatalf("page 1: %+v", p1)
	}
	p2 := decode[page](t, ts.do(http.MethodGet, base+"/versions?limit=2&cursor="+p1.NextCursor, nil))
	if len(p2.Items) != 1 || p2.Items[0].Version != 1 || p2.NextCursor != "" || p2.Items[0].CreatedAt.IsZero() {
		t.Fatalf("page 2: %+v", p2)
	}
	invExpect(t, ts.do(http.MethodGet, base+"/versions?cursor=abc", nil), 400, "cursor is not valid")

	// An old version can be previewed...
	v1 := decode[design.Spec](t, ts.do(http.MethodGet, base+"/versions/1", nil))
	if v1.Theme.Colors.Accent != "#111111" {
		t.Fatalf("version 1 accent = %s", v1.Theme.Colors.Accent)
	}
	// ...and restored: a new version with the old design; history is kept.
	rec := ts.do(http.MethodPost, base+"/versions/1/restore", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if got := decode[TemplateSummary](t, rec); got.Version != 4 {
		t.Fatalf("restored version = %d, want 4", got.Version)
	}
	cur := decode[design.Spec](t, ts.do(http.MethodGet, base, nil))
	if cur.Theme.Colors.Accent != "#111111" || cur.Name != "History" {
		t.Fatalf("after restore: accent=%s name=%s", cur.Theme.Colors.Accent, cur.Name)
	}
	all := decode[page](t, ts.do(http.MethodGet, base+"/versions", nil))
	if len(all.Items) != 4 {
		t.Fatalf("versions after restore: %+v", all.Items)
	}
	if top := all.Items[0]; top.Version != 4 || top.Source != "restore" || top.RestoredFrom != 1 || !top.Current {
		t.Fatalf("restored entry: %+v", top)
	}
	if v3 := decode[design.Spec](t, ts.do(http.MethodGet, base+"/versions/3", nil)); v3.Theme.Colors.Accent != "#333333" {
		t.Fatalf("version 3 changed: %s", v3.Theme.Colors.Accent)
	}
	var n int
	if err := ts.d.DB.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'template.restored'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit entries: %d %v", n, err)
	}

	invExpect(t, ts.do(http.MethodPost, base+"/versions/4/restore", nil), 409, "already the current design")
	invExpect(t, ts.do(http.MethodPost, base+"/versions/99/restore", nil), 404, "version doesn't exist")
	invExpect(t, ts.do(http.MethodGet, base+"/versions/99", nil), 404, "version doesn't exist")
	invExpect(t, ts.do(http.MethodGet, "/api/v1/design/templates/grid/versions", nil), 409, "no version history")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/design/templates/grid/versions/1/restore", nil), 409, "no version history")
	invExpect(t, ts.do(http.MethodGet, "/api/v1/design/templates/00000000-0000-0000-0000-000000000001/versions", nil), 404, "doesn't exist")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/design/templates/00000000-0000-0000-0000-000000000001/versions/1/restore", nil), 404, "doesn't exist")
}
