package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"invoice-studio/api/internal/design"
)

func TestSavedTemplates(t *testing.T) {
	ts := newTestServer(t)
	grid, _ := design.Builtin("grid")
	edited := grid
	edited.Theme.Colors.Accent = "#123456"

	// Built-ins can't be overwritten; the change is saved as a copy.
	invExpect(t, ts.do(http.MethodPut, "/api/v1/design/templates/grid", map[string]any{"name": "Grid", "spec": edited}), 409, "Save your changes as a new template")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/design/templates", map[string]any{"name": "  ", "spec": edited}), 422, "body.name")
	bad := edited
	bad.Theme.Fonts.Heading = "Comic Sans"
	invExpect(t, ts.do(http.MethodPost, "/api/v1/design/templates", map[string]any{"name": "Broken", "spec": bad}), 422, "body.spec.")

	rec := ts.do(http.MethodPost, "/api/v1/design/templates", map[string]any{"name": " My grid ", "spec": edited})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	saved := decode[TemplateSummary](t, rec)
	if saved.Builtin || saved.Name != "My grid" || saved.BasedOn != "grid" || saved.Version != 1 || saved.ID == "grid" {
		t.Fatalf("saved: %+v", saved)
	}

	// Listed after the built-ins, and its spec comes back with its own id and name.
	list := decode[[]TemplateSummary](t, ts.do(http.MethodGet, "/api/v1/design/templates", nil))
	if last := list[len(list)-1]; last.ID != saved.ID || !list[0].Builtin {
		t.Fatalf("list: %+v", list)
	}
	got := decode[design.Spec](t, ts.do(http.MethodGet, "/api/v1/design/templates/"+saved.ID, nil))
	if got.ID != saved.ID || got.Name != "My grid" || got.Theme.Colors.Accent != "#123456" {
		t.Fatalf("get: id=%s name=%s accent=%s", got.ID, got.Name, got.Theme.Colors.Accent)
	}

	// A profile and an invoice can use it; issuing freezes the design.
	profile := invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Northwind", nil, nil)
	if rec := ts.do(http.MethodPut, "/api/v1/business-profiles/"+profile, mergeProfile(profileBody("Northwind Studio"), saved.ID)); rec.Code != 200 {
		t.Fatalf("profile with saved template: %d %s", rec.Code, rec.Body)
	}
	inv := invCreate(t, ts, map[string]any{"clientId": client, "lines": []any{invLine("Work", "1", "100")}})
	if inv.TemplateID != saved.ID {
		t.Fatalf("draft template = %q, want the profile's saved template", inv.TemplateID)
	}
	invIssue(t, ts, inv.ID, nil)

	// Saving again adds a version; the issued invoice keeps the old design.
	edited.Theme.Colors.Accent = "#654321"
	rec = ts.do(http.MethodPut, "/api/v1/design/templates/"+saved.ID, map[string]any{"name": "My grid", "spec": edited})
	if rec.Code != 200 || decode[TemplateSummary](t, rec).Version != 2 {
		t.Fatalf("save v2: %d %s", rec.Code, rec.Body)
	}
	var snap json.RawMessage
	if err := ts.d.DB.QueryRow(context.Background(), `SELECT design_snapshot FROM invoices WHERE id = $1`, inv.ID).Scan(&snap); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(snap), "#123456") || strings.Contains(string(snap), "#654321") {
		t.Fatalf("issued invoice's design changed: %s", snap[:min(200, len(snap))])
	}

	// Deleting hides it from lists, but drafts using it still work.
	draft := invCreate(t, ts, map[string]any{"clientId": client, "templateId": saved.ID, "lines": []any{}})
	if rec := ts.do(http.MethodDelete, "/api/v1/design/templates/"+saved.ID, nil); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	list = decode[[]TemplateSummary](t, ts.do(http.MethodGet, "/api/v1/design/templates", nil))
	for _, s := range list {
		if s.ID == saved.ID {
			t.Fatal("deleted template still listed")
		}
	}
	if rec := ts.do(http.MethodPut, "/api/v1/invoices/"+draft.ID, map[string]any{"clientId": client, "templateId": saved.ID, "lines": []any{}}); rec.Code != 200 {
		t.Fatalf("draft with deleted template: %d %s", rec.Code, rec.Body)
	}
	invExpect(t, ts.do(http.MethodDelete, "/api/v1/design/templates/grid", nil), 409, "Built-in")
	invExpect(t, ts.do(http.MethodGet, "/api/v1/design/templates/00000000-0000-0000-0000-000000000001", nil), 404, "doesn't exist")
}

func mergeProfile(body map[string]any, templateID string) map[string]any {
	body["defaultTemplateId"] = templateID
	return body
}
