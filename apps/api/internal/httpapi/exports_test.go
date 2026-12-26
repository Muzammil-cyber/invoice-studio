package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"invoice-studio/api/internal/export"
)

func exportServer(t *testing.T) *testServer {
	t.Helper()
	return newTestServer(t, func(d *Deps) {
		d.Exports = export.New(export.Config{Dir: t.TempDir(), AppVersion: "test"}, d.DB, d.Storage, nil, nil)
	})
}

func readZip(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = b
	}
	return out
}

func TestFullExportHasEveryTableAndFileAndNoSecrets(t *testing.T) {
	ts := exportServer(t)
	f := workFixture{ts: ts, profile: invSeedProfile(t, ts, invProfileSeed{isDefault: true})}
	// A client whose name would run as a formula in a spreadsheet.
	evil := `=HYPERLINK("http://example.com","x")`
	f.client = invSeedClient(t, ts, evil, invPtr("USD"), nil)
	logo := logoPNG(t)
	if rec := ts.upload("/api/v1/business-profiles/"+f.profile+"/logo", "logo.png", logo); rec.Code != http.StatusOK {
		t.Fatalf("logo: %d %s", rec.Code, rec.Body)
	}
	inv := invCreate(t, ts, map[string]any{"clientId": f.client, "lines": []any{invLine("Design work", "3", "47.5")}})
	invIssue(t, ts, inv.ID, nil)
	p := f.project(t, "Website rebuild", "50")
	f.log(t, p.ID, workDate(-1), "2", nil)

	// Export (runs inline in tests), list it and download it.
	run := workPost[ExportRun](t, ts, "/api/v1/exports", nil, http.StatusAccepted)
	if run.Status != "succeeded" || run.Filename == nil || run.FileCount == nil || *run.FileCount < 1 {
		t.Fatalf("export: %+v", run)
	}
	list := workGet[ExportListBody](t, ts, "/api/v1/exports")
	if len(list.Items) != 1 || list.Items[0].ID != run.ID {
		t.Fatalf("list: %+v", list)
	}
	rec := ts.do(http.MethodGet, "/api/v1/exports/"+run.ID.String()+"/download", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("download: %d %v", rec.Code, rec.Header())
	}
	files := readZip(t, rec.Body.Bytes())

	var m export.Manifest
	if err := json.Unmarshal(files["manifest.json"], &m); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if m.Format != "invoice-studio-export" || m.FormatVersion != export.FormatVersion || len(files["README.md"]) == 0 {
		t.Fatalf("manifest header: %+v", m)
	}

	// Every table in the database is exported or deliberately excluded, and
	// every registered table is in the archive as JSON and CSV.
	tables, err := export.Tables(context.Background(), ts.d.DB)
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]bool{}
	for _, e := range export.Registry {
		registered[e.Table] = true
	}
	inManifest := map[string]export.EntityManifest{}
	for _, e := range m.Entities {
		inManifest[e.Name] = e
	}
	for _, tbl := range tables {
		if _, excluded := export.IsExcluded(tbl); excluded {
			if _, ok := inManifest[tbl]; ok {
				t.Errorf("excluded table %s was exported", tbl)
			}
			continue
		}
		if !registered[tbl] {
			t.Errorf("table %s is neither in export.Registry nor in export.Excluded: add it to internal/export/registry.go", tbl)
			continue
		}
		e, ok := inManifest[tbl]
		if !ok {
			t.Errorf("table %s missing from the manifest", tbl)
			continue
		}
		if files[e.JSON] == nil || files[e.CSV] == nil || len(e.Fields) == 0 {
			t.Errorf("table %s: files %s/%s or fields missing", tbl, e.JSON, e.CSV)
		}
		var rows []map[string]any
		if err := json.Unmarshal(files[e.JSON], &rows); err != nil {
			t.Errorf("%s: %v", e.JSON, err)
		} else if int64(len(rows)) != e.Rows {
			t.Errorf("%s: %d rows, manifest says %d", e.JSON, len(rows), e.Rows)
		}
		recs, err := csv.NewReader(bytes.NewReader(files[e.CSV])).ReadAll()
		if err != nil || int64(len(recs)) != e.Rows+1 || len(recs[0]) != len(e.Fields) {
			t.Errorf("%s: %d records, %v", e.CSV, len(recs), err)
		}
	}

	// No secrets anywhere in the archive.
	var hash, token string
	if err := ts.d.DB.QueryRow(context.Background(), `SELECT password_hash FROM owner`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if err := ts.d.DB.QueryRow(context.Background(), `SELECT token_hash FROM sessions LIMIT 1`).Scan(&token); err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		for _, secret := range []string{hash, token, ts.cookie.Value, "password_hash", "token_hash", "storage_key"} {
			if bytes.Contains(b, []byte(secret)) {
				t.Errorf("%s contains a secret (%.12s…)", name, secret)
			}
		}
	}
	if _, ok := inManifest["sessions"]; ok {
		t.Error("sessions exported")
	}
	if ai := inManifest["ai_generations"]; len(ai.Fields) > 0 {
		for _, fl := range ai.Fields {
			if fl.Name == "request" || fl.Name == "response" {
				t.Errorf("AI payload column %s exported", fl.Name)
			}
		}
	}

	// Stored files are included byte for byte.
	foundLogo := false
	for _, fm := range m.Files {
		if fm.Kind == "logo" {
			foundLogo = !fm.Missing && files[fm.Path] != nil && strings.HasPrefix(fm.Path, "files/"+fm.FileID+"/")
		}
	}
	if !foundLogo {
		t.Fatalf("logo not in archive: %+v", m.Files)
	}

	// Values: decimals as strings in JSON, ISO dates, formula-safe CSV.
	var invoices []map[string]any
	_ = json.Unmarshal(files["json/invoices.json"], &invoices)
	if len(invoices) != 1 || invoices[0]["total"] != "142.5000" || invoices[0]["status"] != "issued" {
		t.Fatalf("invoice json: %+v", invoices)
	}
	if d, _ := invoices[0]["issue_date"].(string); len(d) != 10 {
		t.Fatalf("issue_date %v", invoices[0]["issue_date"])
	}
	if _, ok := invoices[0]["business_snapshot"].(map[string]any); !ok {
		t.Fatalf("snapshot should be embedded JSON: %T", invoices[0]["business_snapshot"])
	}
	var clientsJSON []map[string]any
	_ = json.Unmarshal(files["json/clients.json"], &clientsJSON)
	if clientsJSON[0]["name"] != evil {
		t.Fatalf("JSON must keep the exact name: %v", clientsJSON[0]["name"])
	}
	if !strings.Contains(string(files["csv/clients.csv"]), `"'=HYPERLINK(""http://example.com"",""x"")"`) {
		t.Fatalf("CSV cell not protected:\n%s", files["csv/clients.csv"])
	}

	// Downloads and requests are audited.
	var n int
	_ = ts.d.DB.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action IN ('export.requested', 'export.completed', 'export.downloaded')`).Scan(&n)
	if n != 3 {
		t.Fatalf("audit entries: %d", n)
	}
}

func TestListCSVExportsRespectFilters(t *testing.T) {
	ts := newTestServer(t)
	f := workFixture{ts: ts, profile: invSeedProfile(t, ts, invProfileSeed{isDefault: true})}
	f.client = invSeedClient(t, ts, "@Example Client", invPtr("USD"), nil)
	invSeedClient(t, ts, "Other Client", invPtr("EUR"), nil)
	invCreate(t, ts, map[string]any{"clientId": f.client, "lines": []any{invLine("Draft work", "1", "10")}})
	issued := invCreate(t, ts, map[string]any{"clientId": f.client, "lines": []any{invLine("Issued work", "2", "5")}})
	invIssue(t, ts, issued.ID, nil)

	rec := ts.do(http.MethodGet, "/api/v1/exports/invoices.csv?status=draft", nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "invoices-") {
		t.Fatalf("invoices csv: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	recs, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(recs) != 2 || recs[0][0] != "number" || recs[1][3] != "'@Example Client" {
		t.Fatalf("invoices csv rows: %v %v", recs, err)
	}

	rec = ts.do(http.MethodGet, "/api/v1/exports/clients.csv?q=other", nil)
	recs, err = csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(recs) != 2 || recs[1][0] != "Other Client" {
		t.Fatalf("clients csv: %v %v", recs, err)
	}
	for _, path := range []string{"/api/v1/exports/payments.csv", "/api/v1/exports/expenses.csv?billed=unbilled", "/api/v1/exports/time.csv"} {
		rec := ts.do(http.MethodGet, path, nil)
		recs, err := csv.NewReader(rec.Body).ReadAll()
		if rec.Code != http.StatusOK || err != nil || len(recs) != 1 {
			t.Fatalf("%s: %d %v %v", path, rec.Code, recs, err)
		}
	}
	invExpect(t, ts.do(http.MethodGet, "/api/v1/exports/invoices.csv?issuedFrom=nope", nil), http.StatusUnprocessableEntity, "issuedFrom")
	if rec := ts.anon(http.MethodGet, "/api/v1/exports/invoices.csv", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous CSV: %d", rec.Code)
	}
}
