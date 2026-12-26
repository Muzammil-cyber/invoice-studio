package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type clientBody struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Email           string  `json:"email"`
	Country         string  `json:"country"`
	DefaultCurrency string  `json:"defaultCurrency"`
	PaymentTerms    *int    `json:"paymentTerms"`
	Notes           string  `json:"notes"`
	ArchivedAt      *string `json:"archivedAt"`
	Outstanding     []struct {
		Currency string `json:"currency"`
		Amount   string `json:"amount"`
	} `json:"outstanding"`
	Credit []struct {
		Currency string `json:"currency"`
		Amount   string `json:"amount"`
	} `json:"credit"`
	InvoiceCounts struct {
		Draft, Issued, Void int
	} `json:"invoiceCounts"`
	CanDelete bool `json:"canDelete"`
}

type clientPage struct {
	Items      []clientBody `json:"items"`
	NextCursor string       `json:"nextCursor"`
}

func (ts *testServer) createClient(body map[string]any) clientBody {
	ts.t.Helper()
	rec := ts.do(http.MethodPost, "/api/v1/clients", body)
	if rec.Code != 200 {
		ts.t.Fatalf("create client: %d %s", rec.Code, rec.Body)
	}
	return decode[clientBody](ts.t, rec)
}

func (ts *testServer) listClients(query string) clientPage {
	ts.t.Helper()
	rec := ts.do(http.MethodGet, "/api/v1/clients?"+query, nil)
	if rec.Code != 200 {
		ts.t.Fatalf("list clients: %d %s", rec.Code, rec.Body)
	}
	return decode[clientPage](ts.t, rec)
}

func (ts *testServer) exec(sql string, args ...any) {
	ts.t.Helper()
	if _, err := ts.d.DB.Exec(context.Background(), sql, args...); err != nil {
		ts.t.Fatalf("exec %q: %v", sql, err)
	}
}

func names(p clientPage) string {
	out := make([]string, len(p.Items))
	for i, c := range p.Items {
		out[i] = c.Name
	}
	return strings.Join(out, ",")
}

func TestClientCRUD(t *testing.T) {
	ts := newTestServer(t)

	if rec := ts.anon(http.MethodGet, "/api/v1/clients", nil); rec.Code != 401 {
		t.Fatalf("anon: %d", rec.Code)
	}

	c := ts.createClient(map[string]any{
		"name": "  Acme GmbH ", "email": "billing@acme.example", "country": "de", "defaultCurrency": "eur",
		"paymentTerms": 30, "notes": "Pays late", "address": "Hauptstr. 1\n10115 Berlin",
	})
	if c.Name != "Acme GmbH" || c.Country != "DE" || c.DefaultCurrency != "EUR" || c.PaymentTerms == nil || *c.PaymentTerms != 30 ||
		c.Notes != "Pays late" || !c.CanDelete || len(c.Outstanding) != 0 || c.Credit == nil {
		t.Fatalf("created: %+v", c)
	}

	rec := ts.do(http.MethodGet, "/api/v1/clients/"+c.ID, nil)
	if rec.Code != 200 || decode[clientBody](t, rec).Name != "Acme GmbH" {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/clients/"+uuid.NewString(), nil); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/clients/not-a-uuid", nil); rec.Code != 422 {
		t.Fatalf("bad id: %d", rec.Code)
	}

	rec = ts.do(http.MethodPut, "/api/v1/clients/"+c.ID, map[string]any{"name": "Acme AG", "country": ""})
	if rec.Code != 200 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	u := decode[clientBody](t, rec)
	if u.Name != "Acme AG" || u.Country != "" || u.PaymentTerms != nil || u.Email != "" {
		t.Fatalf("updated (PUT replaces every field): %+v", u)
	}
	if rec := ts.do(http.MethodPut, "/api/v1/clients/"+uuid.NewString(), map[string]any{"name": "X"}); rec.Code != 404 {
		t.Fatalf("update missing: %d", rec.Code)
	}
}

func TestClientValidation(t *testing.T) {
	ts := newTestServer(t)
	cases := []struct {
		body map[string]any
		loc  string
	}{
		{map[string]any{"name": " "}, "body.name"},
		{map[string]any{"name": "A", "email": "nope"}, "body.email"},
		{map[string]any{"name": "A", "country": "XX"}, "body.country"},
		{map[string]any{"name": "A", "defaultCurrency": "ABC"}, "body.defaultCurrency"},
		{map[string]any{"name": "A", "paymentTerms": 400}, "body.paymentTerms"},
		{map[string]any{"name": strings.Repeat("a", 201)}, "body.name"},
		{map[string]any{"name": "A", "notes": strings.Repeat("a", 5001)}, "body.notes"},
		{map[string]any{"email": "a@b.example"}, "body"},
	}
	for _, c := range cases {
		rec := ts.do(http.MethodPost, "/api/v1/clients", c.body)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), `"location":"`+c.loc+`"`) {
			t.Errorf("%v: want 422 at %s, got %d %s", c.body, c.loc, rec.Code, rec.Body)
		}
	}
}

func TestClientListSearchAndPagination(t *testing.T) {
	ts := newTestServer(t)
	for i := range 7 {
		ts.createClient(map[string]any{"name": fmt.Sprintf("client %02d", i)})
	}
	ts.createClient(map[string]any{"name": "Zeta Ltd", "contactName": "Maria Lopez", "email": "ap@zeta.example"})
	ts.createClient(map[string]any{"name": "alpha_co", "email": "hi@alpha.example"})
	ts.createClient(map[string]any{"name": "Same"})
	ts.createClient(map[string]any{"name": "same"})

	// Pages of 3 cover every active client once, in name order.
	var all []string
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		q := url.Values{"limit": {"3"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		p := ts.listClients(q.Encode())
		pages++
		for _, c := range p.Items {
			if seen[c.ID] {
				t.Fatalf("client %s on two pages", c.Name)
			}
			seen[c.ID] = true
			all = append(all, c.Name)
		}
		if p.NextCursor == "" {
			break
		}
		cursor = p.NextCursor
	}
	if len(all) != 11 || pages != 4 {
		t.Fatalf("got %d clients over %d pages: %v", len(all), pages, all)
	}
	if all[0] != "alpha_co" || all[1] != "client 00" || all[len(all)-1] != "Zeta Ltd" {
		t.Fatalf("order: %v", all)
	}

	if got := names(ts.listClients("q=MARIA")); got != "Zeta Ltd" {
		t.Fatalf("search contact: %q", got)
	}
	if got := names(ts.listClients("q=zeta.example")); got != "Zeta Ltd" {
		t.Fatalf("search email: %q", got)
	}
	// LIKE wildcards are matched literally.
	if got := names(ts.listClients("q=_")); got != "alpha_co" {
		t.Fatalf("search underscore: %q", got)
	}
	if got := names(ts.listClients("q=%25")); got != "" {
		t.Fatalf("search percent: %q", got)
	}

	if rec := ts.do(http.MethodGet, "/api/v1/clients?cursor=garbage", nil); rec.Code != 400 {
		t.Fatalf("bad cursor: %d", rec.Code)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/clients?limit=500", nil); rec.Code != 422 {
		t.Fatalf("limit too high: %d", rec.Code)
	}
	if p := ts.listClients(""); len(p.Items) != 11 || p.NextCursor != "" {
		t.Fatalf("default page: %d %q", len(p.Items), p.NextCursor)
	}
}

func TestClientArchiveAndDelete(t *testing.T) {
	ts := newTestServer(t)
	keep := ts.createClient(map[string]any{"name": "Keep"})
	gone := ts.createClient(map[string]any{"name": "Gone"})
	billed := ts.createClient(map[string]any{"name": "Billed"})
	paid := ts.createClient(map[string]any{"name": "Paid"})

	rec := ts.do(http.MethodPost, "/api/v1/clients/"+gone.ID+"/archive", nil)
	if rec.Code != 200 || decode[clientBody](t, rec).ArchivedAt == nil {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body)
	}
	if got := names(ts.listClients("")); got != "Billed,Keep,Paid" {
		t.Fatalf("active: %q", got)
	}
	if got := names(ts.listClients("archived=only")); got != "Gone" {
		t.Fatalf("archived: %q", got)
	}
	if got := names(ts.listClients("archived=include")); got != "Billed,Gone,Keep,Paid" {
		t.Fatalf("all: %q", got)
	}
	rec = ts.do(http.MethodPost, "/api/v1/clients/"+gone.ID+"/unarchive", nil)
	if rec.Code != 200 || decode[clientBody](t, rec).ArchivedAt != nil {
		t.Fatalf("unarchive: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(http.MethodPost, "/api/v1/clients/"+uuid.NewString()+"/archive", nil); rec.Code != 404 {
		t.Fatalf("archive missing: %d", rec.Code)
	}

	profile := seedProfile(ts)
	seedInvoice(ts, profile, billed.ID, "draft", "USD", "100", "0")
	ts.exec(`INSERT INTO payments (client_id, currency, amount, received_on) VALUES ($1, 'USD', 10, current_date)`, paid.ID)

	for _, c := range []clientBody{billed, paid} {
		rec := ts.do(http.MethodDelete, "/api/v1/clients/"+c.ID, nil)
		if rec.Code != 409 || !strings.Contains(rec.Body.String(), "Archive the client instead") {
			t.Fatalf("delete %s: want 409, got %d %s", c.Name, rec.Code, rec.Body)
		}
		rec = ts.do(http.MethodGet, "/api/v1/clients/"+c.ID, nil)
		if decode[clientBody](t, rec).CanDelete {
			t.Fatalf("%s: canDelete should be false", c.Name)
		}
	}
	if rec := ts.do(http.MethodDelete, "/api/v1/clients/"+gone.ID, nil); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/clients/"+gone.ID, nil); rec.Code != 404 {
		t.Fatalf("deleted client still there: %d", rec.Code)
	}
	if rec := ts.do(http.MethodDelete, "/api/v1/clients/"+gone.ID, nil); rec.Code != 404 {
		t.Fatalf("delete twice: %d", rec.Code)
	}
	_ = keep
}

func seedProfile(ts *testServer) string {
	ts.t.Helper()
	var id string
	if err := ts.d.DB.QueryRow(context.Background(), `INSERT INTO business_profiles (name) VALUES ('Studio') RETURNING id`).Scan(&id); err != nil {
		ts.t.Fatal(err)
	}
	return id
}

var invoiceSeq int

// seedInvoice inserts an invoice directly; issued ones get a number and dates.
func seedInvoice(ts *testServer, profile, client, status, currency, total, paid string) string {
	ts.t.Helper()
	invoiceSeq++
	var id string
	err := ts.d.DB.QueryRow(context.Background(), `
		INSERT INTO invoices (business_profile_id, client_id, status, number, currency, issue_date, issued_at, voided_at, subtotal, total, amount_paid)
		VALUES ($1, $2, $3,
		        CASE WHEN $3 = 'draft' THEN NULL ELSE 'INV-' || $4::text END, $5,
		        CASE WHEN $3 = 'draft' THEN NULL ELSE current_date END,
		        CASE WHEN $3 = 'draft' THEN NULL ELSE now() END,
		        CASE WHEN $3 = 'void' THEN now() END,
		        $6, $6, $7)
		RETURNING id`, profile, client, status, strconv.Itoa(invoiceSeq), currency, total, paid).Scan(&id)
	if err != nil {
		ts.t.Fatal(err)
	}
	return id
}

func TestClientBalances(t *testing.T) {
	ts := newTestServer(t)
	a := ts.createClient(map[string]any{"name": "A"})
	b := ts.createClient(map[string]any{"name": "B"})
	p := seedProfile(ts)

	// A owes 950 + (600 − 50) USD and 1000 JPY; drafts, voids, archived and fully paid invoices don't count.
	inv1 := seedInvoice(ts, p, a.ID, "issued", "USD", "950", "950")
	inv2 := seedInvoice(ts, p, a.ID, "issued", "USD", "600", "50")
	seedInvoice(ts, p, a.ID, "issued", "USD", "950", "0")
	seedInvoice(ts, p, a.ID, "issued", "JPY", "1000", "0")
	seedInvoice(ts, p, a.ID, "draft", "USD", "5000", "0")
	seedInvoice(ts, p, a.ID, "void", "USD", "7000", "0")
	archived := seedInvoice(ts, p, a.ID, "issued", "EUR", "300", "0")
	ts.exec(`UPDATE invoices SET archived_at = now() WHERE id = $1`, archived)

	// A paid 1000 USD: 950 to INV-1 and 50 to INV-2, leaving no credit… then 75.5 EUR unallocated.
	var pay string
	if err := ts.d.DB.QueryRow(context.Background(),
		`INSERT INTO payments (client_id, currency, amount, received_on) VALUES ($1, 'USD', 1000, current_date) RETURNING id`, a.ID).Scan(&pay); err != nil {
		t.Fatal(err)
	}
	ts.exec(`INSERT INTO payment_allocations (payment_id, invoice_id, amount) VALUES ($1, $2, 950), ($1, $3, 50)`, pay, inv1, inv2)
	ts.exec(`INSERT INTO payments (client_id, currency, amount, received_on) VALUES ($1, 'EUR', 75.5, current_date)`, a.ID)
	// A voided payment is not credit.
	ts.exec(`INSERT INTO payments (client_id, currency, amount, received_on, voided_at) VALUES ($1, 'EUR', 999, current_date, now())`, a.ID)
	// B overpaid by 50 USD.
	invB := seedInvoice(ts, p, b.ID, "issued", "USD", "950", "950")
	var payB string
	if err := ts.d.DB.QueryRow(context.Background(),
		`INSERT INTO payments (client_id, currency, amount, received_on) VALUES ($1, 'USD', 1000, current_date) RETURNING id`, b.ID).Scan(&payB); err != nil {
		t.Fatal(err)
	}
	ts.exec(`INSERT INTO payment_allocations (payment_id, invoice_id, amount) VALUES ($1, $2, 950)`, payB, invB)

	list := ts.listClients("")
	got := map[string]clientBody{}
	for _, c := range list.Items {
		got[c.Name] = c
	}
	fmtAmounts := func(c clientBody) (string, string) {
		var o, cr []string
		for _, x := range c.Outstanding {
			o = append(o, x.Currency+" "+x.Amount)
		}
		for _, x := range c.Credit {
			cr = append(cr, x.Currency+" "+x.Amount)
		}
		return strings.Join(o, ", "), strings.Join(cr, ", ")
	}
	if o, cr := fmtAmounts(got["A"]); o != "JPY 1000, USD 1500.00" || cr != "EUR 75.50" {
		t.Fatalf("A: outstanding %q credit %q", o, cr)
	}
	if o, cr := fmtAmounts(got["B"]); o != "" || cr != "USD 50.00" {
		t.Fatalf("B: outstanding %q credit %q", o, cr)
	}

	rec := ts.do(http.MethodGet, "/api/v1/clients/"+a.ID, nil)
	d := decode[clientBody](t, rec)
	if o, _ := fmtAmounts(d); o != "JPY 1000, USD 1500.00" {
		t.Fatalf("detail outstanding: %q", o)
	}
	if d.InvoiceCounts.Draft != 1 || d.InvoiceCounts.Issued != 5 || d.InvoiceCounts.Void != 1 || d.CanDelete {
		t.Fatalf("counts: %+v canDelete=%v", d.InvoiceCounts, d.CanDelete)
	}
}

// importReq posts a CSV (and optional mapping JSON) as multipart form data.
func (ts *testServer) importReq(path, csv, mapping string) *httptest.ResponseRecorder {
	ts.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", "clients.csv")
	if err != nil {
		ts.t.Fatal(err)
	}
	_, _ = fw.Write([]byte(csv))
	if mapping != "" {
		_ = w.WriteField("mapping", mapping)
	}
	_ = w.Close()
	return ts.send(http.MethodPost, path, &buf, ts.cookie, http.Header{"Content-Type": {w.FormDataContentType()}})
}

type importRow struct {
	Row    int    `json:"row"`
	Status string `json:"status"`
	Client struct {
		Name       string `json:"name"`
		Country    string `json:"country"`
		TaxIDLabel string `json:"taxIdLabel"`
	} `json:"client"`
	Errors []struct {
		Field   string `json:"field"`
		Message string `json:"message"`
	} `json:"errors"`
}

type previewBody struct {
	Headers          []string       `json:"headers"`
	Delimiter        string         `json:"delimiter"`
	SuggestedMapping map[string]int `json:"suggestedMapping"`
	Mapping          map[string]int `json:"mapping"`
	SampleRows       [][]string     `json:"sampleRows"`
	Summary          struct {
		Total, Valid, Invalid, Duplicates int
	} `json:"summary"`
	Rows          []importRow `json:"rows"`
	MappingErrors []struct {
		Field string `json:"field"`
	} `json:"mappingErrors"`
}

type commitBody struct {
	Imported   int         `json:"imported"`
	Duplicates int         `json:"duplicates"`
	Invalid    int         `json:"invalid"`
	Skipped    []importRow `json:"skipped"`
}

const importCSV = "\ufeffCompany;Contact person;E-mail;Country;VAT;Notes\r\n" +
	"Müller GmbH;Anna Müller;anna@mueller.example;Deutschland;DE123456789;\"Prefers invoices\nin German\"\r\n" +
	"Dupont, SA;Jean Dupont;jean@dupont.example;FR;FR999;\r\n" +
	";Nobody;nobody@x.example;;;\r\n" +
	"Existing;;ap@existing.example;US;;\r\n" +
	"müller gmbh;;ANNA@mueller.example;DE;;dup in file\r\n" +
	"Bad Mail;;bad@;Narnia;;\r\n"

func TestClientImport(t *testing.T) {
	ts := newTestServer(t)
	ts.createClient(map[string]any{"name": "EXISTING", "email": "AP@existing.example"})

	rec := ts.importReq("/api/v1/clients/import/preview", importCSV, "")
	if rec.Code != 200 {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	p := decode[previewBody](t, rec)
	if p.Delimiter != ";" || len(p.Headers) != 6 || p.Headers[0] != "Company" || len(p.SampleRows) != 5 {
		t.Fatalf("preview file: %+v", p)
	}
	if p.SuggestedMapping["name"] != 0 || p.SuggestedMapping["contactName"] != 1 || p.SuggestedMapping["email"] != 2 ||
		p.SuggestedMapping["country"] != 3 || p.SuggestedMapping["taxId"] != 4 || p.SuggestedMapping["notes"] != 5 {
		t.Fatalf("suggested mapping: %v", p.SuggestedMapping)
	}
	if p.Summary.Total != 6 || p.Summary.Valid != 2 || p.Summary.Invalid != 2 || p.Summary.Duplicates != 2 {
		t.Fatalf("summary: %+v", p.Summary)
	}
	if len(p.Rows) != 6 || p.Rows[0].Client.Country != "DE" || p.Rows[0].Client.TaxIDLabel != "VAT" || p.Rows[3].Status != "duplicate" {
		t.Fatalf("rows: %+v", p.Rows)
	}
	if p.SampleRows[0][5] != "Prefers invoices\nin German" {
		t.Fatalf("quoted newline: %q", p.SampleRows[0][5])
	}

	// A mapping without a name column is reported, not applied.
	rec = ts.importReq("/api/v1/clients/import/preview", importCSV, `{"email":2}`)
	if p := decode[previewBody](t, rec); rec.Code != 200 || len(p.MappingErrors) != 1 || p.MappingErrors[0].Field != "name" || len(p.Rows) != 0 {
		t.Fatalf("mapping errors: %d %s", rec.Code, rec.Body)
	}
	// Commit needs a mapping, and a valid one.
	if rec := ts.importReq("/api/v1/clients/import/commit", importCSV, ""); rec.Code != 422 {
		t.Fatalf("commit without mapping: %d", rec.Code)
	}
	if rec := ts.importReq("/api/v1/clients/import/commit", importCSV, `{"name":9}`); rec.Code != 422 || !strings.Contains(rec.Body.String(), "body.mapping.name") {
		t.Fatalf("commit bad mapping: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.importReq("/api/v1/clients/import/commit", importCSV, `{"name":0,"bogus":1}`); rec.Code != 422 {
		t.Fatalf("commit unknown field: %d", rec.Code)
	}

	// Map only name and email: country and VAT are left out, so "Bad Mail" fails only on its email.
	rec = ts.importReq("/api/v1/clients/import/commit", importCSV, `{"name":0,"email":2,"country":3}`)
	if rec.Code != 200 {
		t.Fatalf("commit: %d %s", rec.Code, rec.Body)
	}
	c := decode[commitBody](t, rec)
	if c.Imported != 2 || c.Duplicates != 2 || c.Invalid != 2 || len(c.Skipped) != 4 {
		t.Fatalf("commit result: %+v", c)
	}
	if got := names(ts.listClients("")); got != "Dupont, SA,EXISTING,Müller GmbH" {
		t.Fatalf("after import: %q", got)
	}
	m := ts.listClients("q=Müller").Items[0]
	if m.Country != "DE" || m.Email != "anna@mueller.example" || m.Notes != "" {
		t.Fatalf("imported client: %+v", m)
	}

	// Importing the same file again adds nothing.
	rec = ts.importReq("/api/v1/clients/import/commit", importCSV, `{"name":0,"email":2}`)
	if c := decode[commitBody](t, rec); rec.Code != 200 || c.Imported != 0 || c.Duplicates != 4 {
		t.Fatalf("second import: %d %s", rec.Code, rec.Body)
	}
}

func TestClientImportFileErrors(t *testing.T) {
	ts := newTestServer(t)
	cases := map[string]string{
		"empty":       "",
		"header only": "Name,Email\n",
		"not utf8":    "Name\n\xe9t\xe9\n",
	}
	for name, csv := range cases {
		rec := ts.importReq("/api/v1/clients/import/preview", csv, "")
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "body.file") {
			t.Errorf("%s: want 422 at body.file, got %d %s", name, rec.Code, rec.Body)
		}
	}
	big := "Name\n" + strings.Repeat("a very long client name that fills the file\n", 60000)
	if rec := ts.importReq("/api/v1/clients/import/preview", big, ""); rec.Code != 413 {
		t.Errorf("too large: want 413, got %d", rec.Code)
	}
	var many strings.Builder
	many.WriteString("Name\n")
	for i := range 5001 {
		fmt.Fprintf(&many, "c%d\n", i)
	}
	if rec := ts.importReq("/api/v1/clients/import/preview", many.String(), ""); rec.Code != 422 || !strings.Contains(rec.Body.String(), "5000") {
		t.Errorf("too many rows: %d %s", rec.Code, rec.Body)
	}
	// Missing file.
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("mapping", `{"name":0}`)
	_ = w.Close()
	rec := ts.send(http.MethodPost, "/api/v1/clients/import/preview", &buf, ts.cookie, http.Header{"Content-Type": {w.FormDataContentType()}})
	if rec.Code != 422 {
		t.Errorf("no file: %d %s", rec.Code, rec.Body)
	}
}

func TestClientImportMappingAsFilePart(t *testing.T) {
	ts := newTestServer(t)
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("file", "c.csv")
	_, _ = fw.Write([]byte("Who,Mail\nAcme,a@acme.example\n"))
	mw, _ := w.CreateFormFile("mapping", "blob")
	_, _ = mw.Write([]byte(`{"name":0,"email":1}`))
	_ = w.Close()
	rec := ts.send(http.MethodPost, "/api/v1/clients/import/commit", &buf, ts.cookie, http.Header{"Content-Type": {w.FormDataContentType()}})
	if c := decode[commitBody](t, rec); rec.Code != 200 || c.Imported != 1 {
		t.Fatalf("commit: %d %s", rec.Code, rec.Body)
	}
}
