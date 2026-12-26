package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"invoice-studio/api/internal/work"
)

// ── helpers ─────────────────────────────────────────────────────────────────

type workFixture struct {
	ts      *testServer
	profile string
	client  string
}

func newWorkFixture(t *testing.T) workFixture {
	t.Helper()
	ts := newTestServer(t)
	profile := invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Northwind Labs", invPtr("USD"), nil)
	return workFixture{ts: ts, profile: profile, client: client}
}

func workPost[T any](t *testing.T, ts *testServer, path string, body any, code int) T {
	t.Helper()
	rec := ts.do(http.MethodPost, path, body)
	if rec.Code != code {
		t.Fatalf("POST %s: want %d, got %d %s", path, code, rec.Code, rec.Body)
	}
	return decode[T](t, rec)
}

func workGet[T any](t *testing.T, ts *testServer, path string) T {
	t.Helper()
	rec := ts.do(http.MethodGet, path, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
	}
	return decode[T](t, rec)
}

func (f workFixture) project(t *testing.T, name, rate string) work.Project {
	t.Helper()
	body := map[string]any{"clientId": f.client, "name": name, "currency": "USD"}
	if rate != "" {
		body["hourlyRate"] = rate
	}
	return workPost[work.Project](t, f.ts, "/api/v1/projects", body, http.StatusCreated)
}

func (f workFixture) log(t *testing.T, project, date, qty string, extra map[string]any) work.WorkLog {
	t.Helper()
	body := map[string]any{"projectId": project, "date": date, "quantity": qty, "description": "Work on " + date}
	for k, v := range extra {
		body[k] = v
	}
	return workPost[work.WorkLog](t, f.ts, "/api/v1/work-logs", body, http.StatusCreated)
}

func (ts *testServer) workUpload(path, filename string, data []byte) *httptest.ResponseRecorder {
	ts.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		ts.t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = mw.Close()
	return ts.send(http.MethodPost, path, &buf, ts.cookie, http.Header{"Content-Type": {mw.FormDataContentType()}})
}

var (
	samplePDF  = []byte("%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF\n")
	sampleSVG  = []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	sampleHTML = []byte(`<!DOCTYPE html><html><body><script>alert(1)</script></body></html>`)
)

func workDate(days int) string { return invToday().AddDate(0, 0, days).Format("2006-01-02") }

// ── projects ────────────────────────────────────────────────────────────────

func TestProjectsCreateListAndValidate(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts

	rec := ts.do(http.MethodPost, "/api/v1/projects", map[string]any{"clientId": f.client, "name": " ", "hourlyRate": "-1", "budget": "0"})
	invExpect(t, rec, http.StatusUnprocessableEntity, "body.name")
	for _, want := range []string{"body.hourlyRate", "body.budget"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing %s in %s", want, rec.Body)
		}
	}
	invExpect(t, ts.do(http.MethodPost, "/api/v1/projects", map[string]any{"clientId": "00000000-0000-0000-0000-000000000001", "name": "X"}),
		http.StatusUnprocessableEntity, "no client has this id")

	p := f.project(t, "Website rebuild", "60")
	if p.Currency != "USD" || p.HourlyRate == nil || *p.HourlyRate != "60.00" || p.Status != "active" || p.ClientName != "Northwind Labs" {
		t.Fatalf("unexpected project: %+v", p)
	}
	// Currency defaults to the client's.
	p2 := workPost[work.Project](t, ts, "/api/v1/projects", map[string]any{"clientId": f.client, "name": "Audit"}, http.StatusCreated)
	if p2.Currency != "USD" || p2.HourlyRate != nil {
		t.Fatalf("defaults: %+v", p2)
	}

	// Archive by status; archived projects drop out of the default list.
	rec = ts.do(http.MethodPut, "/api/v1/projects/"+p2.ID, map[string]any{"clientId": f.client, "name": "Audit", "status": "archived"})
	if rec.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body)
	}
	list := workGet[work.ProjectListResult](t, ts, "/api/v1/projects")
	if len(list.Items) != 1 || list.Items[0].ID != p.ID {
		t.Fatalf("default list: %+v", list.Items)
	}
	all := workGet[work.ProjectListResult](t, ts, "/api/v1/projects?status=all")
	if len(all.Items) != 2 {
		t.Fatalf("all: %d", len(all.Items))
	}

	// Cursor pagination walks every project once.
	for i := range 5 {
		f.project(t, fmt.Sprintf("P%02d", i), "")
	}
	seen := map[string]bool{}
	cursor := ""
	for range 10 {
		path := "/api/v1/projects?limit=2"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		page := workGet[work.ProjectListResult](t, ts, path)
		for _, it := range page.Items {
			if seen[it.ID] {
				t.Fatalf("project %s listed twice", it.Name)
			}
			seen[it.ID] = true
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if len(seen) != 6 {
		t.Fatalf("paged through %d projects, want 6", len(seen))
	}
	invExpect(t, ts.do(http.MethodGet, "/api/v1/projects/00000000-0000-0000-0000-000000000009", nil), http.StatusNotFound, "project not found")
}

// ── work logs ───────────────────────────────────────────────────────────────

func TestWorkLogRatesAmountsAndWeeklyTotals(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	p := f.project(t, "Website rebuild", "47.50")

	// Rate defaults to the project's; h:mm is accepted; amount = round(qty × rate).
	w := f.log(t, p.ID, workDate(0), "1:20", nil)
	if w.Quantity != "1.3333" || w.Rate != "47.50" || w.Amount != "63.33" || !w.Billable || w.Unit != "hrs" {
		t.Fatalf("work log: %+v", w)
	}
	// An explicit rate and a non-billable entry.
	f.log(t, p.ID, workDate(-1), "2", map[string]any{"rate": "100"})
	f.log(t, p.ID, workDate(-2), "3", map[string]any{"billable": false})
	// Outside the week.
	f.log(t, p.ID, workDate(-30), "5", nil)

	invExpect(t, ts.do(http.MethodPost, "/api/v1/work-logs", map[string]any{"projectId": p.ID, "date": workDate(0), "quantity": "0"}),
		http.StatusUnprocessableEntity, "more than 0")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/work-logs", map[string]any{"projectId": p.ID, "date": workDate(0), "quantity": "1:75"}),
		http.StatusUnprocessableEntity, "1:30")
	noRate := f.project(t, "No rate", "")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/work-logs", map[string]any{"projectId": noRate.ID, "date": workDate(0), "quantity": "1"}),
		http.StatusUnprocessableEntity, "set a default hourly rate")

	week := workGet[work.WorkLogListResult](t, ts, "/api/v1/work-logs?from="+workDate(-6)+"&to="+workDate(0))
	if len(week.Items) != 3 || len(week.Totals) != 1 {
		t.Fatalf("week: %d items, %+v", len(week.Items), week.Totals)
	}
	tot := week.Totals[0]
	// 1.3333 + 2 + 3 hours; billable 63.33 + 200.00.
	if tot.Quantity != "6.3333" || tot.BillableQuantity != "3.3333" || tot.BillableAmount != "263.33" || tot.UnbilledAmount != "263.33" {
		t.Fatalf("totals: %+v", tot)
	}
	// Newest first.
	if week.Items[0].Date != workDate(0) || week.Items[2].Date != workDate(-2) {
		t.Fatalf("order: %s … %s", week.Items[0].Date, week.Items[2].Date)
	}

	// Remove (archive) an entry.
	if rec := ts.do(http.MethodDelete, "/api/v1/work-logs/"+w.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	invExpect(t, ts.do(http.MethodPut, "/api/v1/work-logs/"+w.ID, map[string]any{"projectId": p.ID, "date": workDate(0), "quantity": "1"}),
		http.StatusNotFound, "work log not found")
}

func TestBillWorkCreatesGroupedDraftAndBillsOnce(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	web := f.project(t, "Website rebuild", "50")
	app := f.project(t, "Mobile app", "80")
	f.log(t, web.ID, workDate(-3), "2", nil)
	f.log(t, web.ID, workDate(-2), "1.5", nil)
	f.log(t, web.ID, workDate(-1), "1", map[string]any{"rate": "60"}) // another rate: its own line
	f.log(t, web.ID, workDate(-1), "4", map[string]any{"billable": false})
	other := f.log(t, app.ID, workDate(-1), "3", nil)

	res := workPost[work.WorkBillResult](t, ts, "/api/v1/work-logs/bill", map[string]any{"projectId": web.ID}, http.StatusCreated)
	inv := res.Invoice
	if inv.Status != "draft" || inv.ClientID != f.client || inv.Currency != "USD" || len(res.WorkLogIDs) != 3 {
		t.Fatalf("bill result: %+v", res)
	}
	if len(inv.Lines) != 2 {
		t.Fatalf("lines: %+v", inv.Lines)
	}
	l0, l1 := inv.Lines[0], inv.Lines[1]
	if l0.Description != "Website rebuild" || l0.Quantity != "3.5" || l0.UnitPrice != "50.00" || l0.Amount != "175.00" || l0.Unit != "hrs" {
		t.Fatalf("line 0: %+v", l0)
	}
	if !strings.HasPrefix(l0.Details, "2 entries, ") {
		t.Fatalf("line 0 details: %q", l0.Details)
	}
	if l1.Quantity != "1" || l1.UnitPrice != "60.00" || l1.Amount != "60.00" || inv.Total != "235.00" {
		t.Fatalf("line 1 / total: %+v %s", l1, inv.Total)
	}

	// The work is now billed and linked to the invoice; the other project's isn't.
	billed := workGet[work.WorkLogListResult](t, ts, "/api/v1/work-logs?invoice="+inv.ID)
	if len(billed.Items) != 3 {
		t.Fatalf("billed entries: %d", len(billed.Items))
	}
	for _, w := range billed.Items {
		if !w.Billed || w.InvoiceID == nil || *w.InvoiceID != inv.ID || w.InvoiceStatus == nil || *w.InvoiceStatus != "draft" {
			t.Fatalf("entry not linked: %+v", w)
		}
	}
	if appLogs := workGet[work.WorkLogListResult](t, ts, "/api/v1/work-logs?project="+app.ID); len(appLogs.Items) != 1 || appLogs.Items[0].Billed {
		t.Fatalf("other project's work was billed: %+v", appLogs.Items)
	}
	// Billing the same project again finds nothing.
	invExpect(t, ts.do(http.MethodPost, "/api/v1/work-logs/bill", map[string]any{"projectId": web.ID}), http.StatusConflict, "no unbilled")
	// Naming an already billed entry explicitly is refused.
	invExpect(t, ts.do(http.MethodPost, "/api/v1/work-logs/bill", map[string]any{"workLogIds": []string{res.WorkLogIDs[0], other.ID}}),
		http.StatusConflict, "already billed")
	// Billed work can't be edited or removed.
	invExpect(t, ts.do(http.MethodPut, "/api/v1/work-logs/"+res.WorkLogIDs[0], map[string]any{"projectId": web.ID, "date": workDate(0), "quantity": "9"}),
		http.StatusConflict, "on an invoice")
	invExpect(t, ts.do(http.MethodDelete, "/api/v1/work-logs/"+res.WorkLogIDs[0], nil), http.StatusConflict, "on an invoice")

	// The invoice knows where its lines came from.
	src := workGet[work.InvoiceSources](t, ts, "/api/v1/invoices/"+inv.ID+"/sources")
	if len(src.WorkLogs) != 3 || src.Estimate != nil {
		t.Fatalf("sources: %+v", src)
	}

	// Project summary: billed and unbilled amounts.
	sum := workGet[work.ProjectSummary](t, ts, "/api/v1/projects/"+web.ID+"/summary")
	if len(sum.Work) != 1 || sum.Work[0].BilledAmount != "235.00" || sum.Work[0].UnbilledAmount != "0.00" || sum.Work[0].NonBillableQuantity != "4" {
		t.Fatalf("summary work: %+v", sum.Work)
	}
	if len(sum.Invoices) != 1 || sum.Invoices[0].ID != inv.ID {
		t.Fatalf("summary invoices: %+v", sum.Invoices)
	}

	// Deleting the draft unbills the work.
	if rec := ts.do(http.MethodDelete, "/api/v1/invoices/"+inv.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete draft: %d %s", rec.Code, rec.Body)
	}
	unbilled := workGet[work.WorkLogListResult](t, ts, "/api/v1/work-logs?project="+web.ID+"&billed=unbilled")
	if len(unbilled.Items) != 3 {
		t.Fatalf("after deleting the draft, %d entries are unbilled, want 3", len(unbilled.Items))
	}

	// Bill again, per entry, by client; issue it; then unbilling is refused.
	res2 := workPost[work.WorkBillResult](t, ts, "/api/v1/work-logs/bill", map[string]any{"clientId": f.client, "groupBy": "entry"}, http.StatusCreated)
	if len(res2.Invoice.Lines) != 4 || len(res2.WorkLogIDs) != 4 {
		t.Fatalf("per-entry bill: %d lines", len(res2.Invoice.Lines))
	}
	invIssue(t, ts, res2.Invoice.ID, nil)
	invExpect(t, ts.do(http.MethodPost, "/api/v1/work-logs/"+res2.WorkLogIDs[0]+"/unbill", nil), http.StatusConflict, "is issued")
}

func TestBillWorkConcurrentRequestsBillOnce(t *testing.T) {
	f := newWorkFixture(t)
	p := f.project(t, "Website rebuild", "50")
	for i := range 5 {
		f.log(t, p.ID, workDate(-i), "1", nil)
	}
	const n = 6
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			codes[i] = f.ts.do(http.MethodPost, "/api/v1/work-logs/bill", map[string]any{"projectId": p.ID}).Code
		})
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
		default:
			t.Fatalf("unexpected status %d", c)
		}
	}
	if created != 1 {
		t.Fatalf("%d bills created, want exactly 1 (%v)", created, codes)
	}
	var drafts int
	if err := f.ts.d.DB.QueryRow(context.Background(), `SELECT count(*) FROM invoices`).Scan(&drafts); err != nil {
		t.Fatal(err)
	}
	if drafts != 1 {
		t.Fatalf("%d invoices exist, want 1", drafts)
	}
}

func TestBillWorkMixedCurrenciesAsksForOne(t *testing.T) {
	f := newWorkFixture(t)
	usd := f.project(t, "USD work", "50")
	eur := workPost[work.Project](t, f.ts, "/api/v1/projects", map[string]any{"clientId": f.client, "name": "EUR work", "currency": "EUR", "hourlyRate": "40"}, http.StatusCreated)
	f.log(t, usd.ID, workDate(0), "1", nil)
	f.log(t, eur.ID, workDate(0), "2", nil)
	invExpect(t, f.ts.do(http.MethodPost, "/api/v1/work-logs/bill", map[string]any{"clientId": f.client}), http.StatusUnprocessableEntity, "EUR and USD")
	res := workPost[work.WorkBillResult](t, f.ts, "/api/v1/work-logs/bill", map[string]any{"clientId": f.client, "currency": "EUR"}, http.StatusCreated)
	if res.Invoice.Currency != "EUR" || res.Invoice.Total != "80.00" {
		t.Fatalf("EUR bill: %s %s", res.Invoice.Currency, res.Invoice.Total)
	}
}

// ── expenses ────────────────────────────────────────────────────────────────

func TestExpenseReceiptsAcceptOnlyPDFPNGJPEG(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	e := workPost[work.Expense](t, ts, "/api/v1/expenses", map[string]any{
		"date": workDate(0), "amount": "42.00", "currency": "USD", "vendor": "Example Hosting", "category": "Software",
	}, http.StatusCreated)
	path := "/api/v1/expenses/" + e.ID + "/receipts"

	rec := ts.workUpload(path, "receipt.pdf", samplePDF)
	if rec.Code != http.StatusOK {
		t.Fatalf("pdf: %d %s", rec.Code, rec.Body)
	}
	got := decode[work.Expense](t, rec)
	if len(got.Receipts) != 1 || got.Receipts[0].ContentType != "application/pdf" || got.Receipts[0].Filename != "receipt.pdf" {
		t.Fatalf("receipt: %+v", got.Receipts)
	}
	// The name doesn't decide the type: a PNG called .pdf is stored as a PNG.
	rec = ts.workUpload(path, "scan.pdf", logoPNG(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("png: %d %s", rec.Code, rec.Body)
	}
	got = decode[work.Expense](t, rec)
	if got.Receipts[1].ContentType != "image/png" || got.Receipts[1].Filename != "scan.png" {
		t.Fatalf("png receipt: %+v", got.Receipts[1])
	}
	for name, data := range map[string][]byte{"evil.svg": sampleSVG, "evil.pdf": sampleHTML, "empty.png": {}, "note.txt": []byte("hello")} {
		rec := ts.workUpload(path, name, data)
		invExpect(t, rec, http.StatusUnprocessableEntity, "body.file")
	}
	big := append(append([]byte{}, samplePDF...), bytes.Repeat([]byte{' '}, work.MaxAttachmentBytes)...)
	if rec := ts.workUpload(path, "big.pdf", big); rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized: %d %s", rec.Code, rec.Body)
	}

	// Stored receipts download with safe headers.
	dl := ts.do(http.MethodGet, got.Receipts[0].URL, nil)
	if dl.Code != http.StatusOK || dl.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(dl.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download: %d %v", dl.Code, dl.Header())
	}
	// Removing a receipt detaches it.
	rec = ts.do(http.MethodDelete, path+"/"+got.Receipts[0].ID, nil)
	if rec.Code != http.StatusOK || len(decode[work.Expense](t, rec).Receipts) != 1 {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
}

func TestBillExpensesAsLinesAndChargesOnce(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	p := f.project(t, "Website rebuild", "50")
	mk := func(amount, vendor string, billable bool, extra map[string]any) work.Expense {
		body := map[string]any{"date": workDate(0), "amount": amount, "currency": "USD", "vendor": vendor, "billable": billable, "projectId": p.ID}
		for k, v := range extra {
			body[k] = v
		}
		return workPost[work.Expense](t, ts, "/api/v1/expenses", body, http.StatusCreated)
	}
	hosting := mk("42.00", "Example Hosting", true, map[string]any{"category": "Software"})
	courier := mk("15.50", "Example Couriers", true, nil)
	private := mk("9.99", "Lunch", false, nil)
	if hosting.ClientID == nil || *hosting.ClientID != f.client {
		t.Fatalf("client from project: %+v", hosting)
	}
	invExpect(t, ts.do(http.MethodPost, "/api/v1/expenses", map[string]any{"date": workDate(0), "amount": "1", "currency": "USD", "vendor": "X", "billable": true}),
		http.StatusUnprocessableEntity, "choose the client")

	// As a line on a new draft.
	res := workPost[work.ExpenseBillResult](t, ts, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{hosting.ID}}, http.StatusOK)
	inv := res.Invoice
	if len(inv.Lines) != 1 || inv.Lines[0].Description != "Example Hosting" || inv.Lines[0].Amount != "42.00" || inv.Total != "42.00" {
		t.Fatalf("expense line: %+v", inv)
	}
	if !strings.HasPrefix(inv.Lines[0].Details, "Software · ") {
		t.Fatalf("details: %q", inv.Lines[0].Details)
	}
	// As a charge on the same draft.
	res = workPost[work.ExpenseBillResult](t, ts, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{courier.ID}, "invoiceId": inv.ID, "as": "charge"}, http.StatusOK)
	if len(res.Invoice.Charges) != 1 || res.Invoice.Charges[0].Amount != "15.50" || res.Invoice.Total != "57.50" || len(res.Invoice.Lines) != 1 {
		t.Fatalf("charge: %+v", res.Invoice)
	}
	got := workGet[work.Expense](t, ts, "/api/v1/expenses/"+courier.ID)
	if !got.Billed || got.BilledAs == nil || *got.BilledAs != "charge" || got.InvoiceID == nil || *got.InvoiceID != inv.ID {
		t.Fatalf("courier billed: %+v", got)
	}

	// Each expense is billed once; non-billable ones never.
	invExpect(t, ts.do(http.MethodPost, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{hosting.ID}}), http.StatusConflict, "already on an invoice")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{private.ID}}), http.StatusConflict, "isn't billable")
	invExpect(t, ts.do(http.MethodPut, "/api/v1/expenses/"+hosting.ID, map[string]any{"date": workDate(0), "amount": "1", "currency": "USD", "vendor": "X"}),
		http.StatusConflict, "on an invoice")

	// Currency must match the target invoice.
	eur := mk("10.00", "Example Tickets", true, map[string]any{"currency": "EUR"})
	invExpect(t, ts.do(http.MethodPost, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{eur.ID}, "invoiceId": inv.ID}), http.StatusConflict, "is in USD")

	// The invoice lists its expenses.
	src := workGet[work.InvoiceSources](t, ts, "/api/v1/invoices/"+inv.ID+"/sources")
	if len(src.Expenses) != 2 {
		t.Fatalf("sources: %+v", src.Expenses)
	}

	// Deleting the draft unbills both.
	if rec := ts.do(http.MethodDelete, "/api/v1/invoices/"+inv.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	list := workGet[work.ExpenseListResult](t, ts, "/api/v1/expenses?billed=unbilled")
	ids := []string{}
	for _, e := range list.Items {
		ids = append(ids, e.Vendor)
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "Example Couriers,Example Hosting,Example Tickets" {
		t.Fatalf("unbilled after delete: %v", ids)
	}

	// Concurrent billing of the same expense: exactly one succeeds.
	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Go(func() {
			codes[i] = ts.do(http.MethodPost, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{hosting.ID}}).Code
		})
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == http.StatusOK {
			ok++
		} else if c != http.StatusConflict {
			t.Fatalf("unexpected %d", c)
		}
	}
	if ok != 1 {
		t.Fatalf("%d of %d concurrent bills succeeded, want 1", ok, len(codes))
	}
}

// ── estimates ───────────────────────────────────────────────────────────────

func estimateBody(client string) map[string]any {
	return map[string]any{
		"clientId": client, "currency": "USD",
		"lines":    []any{invLine("Development", "20", "47.50"), invLine("Review", "1.5", "33.333")},
		"discount": map[string]any{"kind": "percent", "value": "10"},
		"taxes":    []any{map[string]any{"name": "GST", "rate": "17"}},
		"charges":  []any{map[string]any{"name": "Courier", "amount": "25.00"}},
	}
}

func TestEstimateTotalsMatchInvoiceRules(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	est := workPost[work.Estimate](t, ts, "/api/v1/estimates", estimateBody(f.client), http.StatusCreated)
	inv := invCreate(t, ts, estimateBody(f.client))
	if est.Total != inv.Total || est.Subtotal != inv.Subtotal || est.TaxTotal != inv.TaxTotal || est.DiscountTotal != inv.DiscountTotal || est.Taxable != inv.Taxable {
		t.Fatalf("estimate %s/%s/%s/%s differs from invoice %s/%s/%s/%s", est.Subtotal, est.DiscountTotal, est.TaxTotal, est.Total, inv.Subtotal, inv.DiscountTotal, inv.TaxTotal, inv.Total)
	}
	if est.Lines[1].Amount != "50.00" || est.Status != "draft" || est.Title != "Estimate" || !est.Editable {
		t.Fatalf("estimate: %+v", est)
	}
	if est.ValidUntil != invToday().AddDate(0, 0, work.DefaultValidDays).Format("2006-01-02") {
		t.Fatalf("valid until %s", est.ValidUntil)
	}
	// The same validation, with estimate wording.
	bad := estimateBody(f.client)
	bad["validUntil"] = workDate(-40)
	bad["lines"] = []any{invLine("", "0", "x")}
	rec := ts.do(http.MethodPost, "/api/v1/estimates", bad)
	for _, want := range []string{"body.validUntil", "body.lines[0].description", "body.lines[0].quantity", "body.lines[0].unitPrice"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("422 is missing %s: %s", want, rec.Body)
		}
	}
}

func TestEstimateNumberingIsSeparateAndConcurrent(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	year := invToday().Year()
	first := workPost[work.Estimate](t, ts, "/api/v1/estimates", estimateBody(f.client), http.StatusCreated)
	if first.Number != fmt.Sprintf("EST-%d-001", year) {
		t.Fatalf("first number %s", first.Number)
	}
	// Issuing an invoice doesn't touch the estimate sequence, and vice versa.
	inv := invCreate(t, ts, estimateBody(f.client))
	if issued := invIssue(t, ts, inv.ID, nil); *issued.Number != fmt.Sprintf("INV-%d-001", year) {
		t.Fatalf("invoice number %s", *issued.Number)
	}

	const n = 12
	numbers := make([]string, n)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := range n {
		wg.Go(func() {
			rec := ts.do(http.MethodPost, "/api/v1/estimates", estimateBody(f.client))
			if rec.Code != http.StatusCreated {
				t.Errorf("create %d: %d %s", i, rec.Code, rec.Body)
				return
			}
			e := decode[work.Estimate](t, rec)
			mu.Lock()
			numbers[i] = e.Number
			mu.Unlock()
		})
	}
	wg.Wait()
	sort.Strings(numbers)
	for i, got := range numbers {
		if want := fmt.Sprintf("EST-%d-%03d", year, i+2); got != want {
			t.Fatalf("numbers not contiguous: %v", numbers)
		}
	}
	// A second business profile has its own sequence.
	other := invSeedProfile(t, ts, invProfileSeed{name: "Side Studio"})
	body := estimateBody(f.client)
	body["businessProfileId"] = other
	if e := workPost[work.Estimate](t, ts, "/api/v1/estimates", body, http.StatusCreated); e.Number != fmt.Sprintf("EST-%d-001", year) {
		t.Fatalf("second profile number %s", e.Number)
	}
}

func TestEstimateLifecycleAndConversion(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	p := f.project(t, "Website rebuild", "50")
	body := estimateBody(f.client)
	body["projectId"] = p.ID
	body["notes"] = "Scope: two pages."
	est := workPost[work.Estimate](t, ts, "/api/v1/estimates", body, http.StatusCreated)
	base := "/api/v1/estimates/" + est.ID

	invExpect(t, ts.do(http.MethodPost, base+"/accept", nil), http.StatusConflict, "can't be marked accepted")
	invExpect(t, ts.do(http.MethodPost, base+"/convert", nil), http.StatusConflict, "only accepted")
	sent := workPost[work.Estimate](t, ts, base+"/send", nil, http.StatusOK)
	if sent.Status != "sent" || sent.SentAt == nil || !sent.Editable {
		t.Fatalf("sent: %+v", sent)
	}
	// Sent estimates can still be revised.
	body["reference"] = "PO-7"
	if rec := ts.do(http.MethodPut, base, body); rec.Code != http.StatusOK {
		t.Fatalf("revise sent: %d %s", rec.Code, rec.Body)
	}
	acc := workPost[work.Estimate](t, ts, base+"/accept", nil, http.StatusOK)
	if acc.Status != "accepted" || acc.DecidedAt == nil || acc.Editable {
		t.Fatalf("accepted: %+v", acc)
	}
	invExpect(t, ts.do(http.MethodPut, base, body), http.StatusConflict, "can't be edited")

	conv := workPost[work.EstimateConvertResult](t, ts, base+"/convert", nil, http.StatusCreated)
	inv := conv.Invoice
	if inv.Status != "draft" || inv.Total != est.Total || len(inv.Lines) != 2 || len(inv.Taxes) != 1 || len(inv.Charges) != 1 ||
		inv.Discount == nil || inv.Reference != "PO-7" || inv.ClientID != f.client || inv.Title != "Invoice" {
		t.Fatalf("converted invoice: %+v", inv)
	}
	if conv.Estimate.ConvertedInvoiceID == nil || *conv.Estimate.ConvertedInvoiceID != inv.ID {
		t.Fatalf("estimate link: %+v", conv.Estimate)
	}
	src := workGet[work.InvoiceSources](t, ts, "/api/v1/invoices/"+inv.ID+"/sources")
	if src.Estimate == nil || src.Estimate.ID != est.ID || src.Estimate.Number != est.Number {
		t.Fatalf("invoice → estimate link: %+v", src)
	}
	invExpect(t, ts.do(http.MethodPost, base+"/convert", nil), http.StatusConflict, "already on an invoice")
	// The project page lists the estimate and its invoice.
	sum := workGet[work.ProjectSummary](t, ts, "/api/v1/projects/"+p.ID+"/summary")
	if len(sum.Estimates) != 1 || len(sum.Invoices) != 1 || sum.Invoices[0].ID != inv.ID {
		t.Fatalf("summary: %+v / %+v", sum.Estimates, sum.Invoices)
	}

	// Deleting the invoice draft clears the link; it can convert again.
	if rec := ts.do(http.MethodDelete, "/api/v1/invoices/"+inv.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete draft: %d", rec.Code)
	}
	if got := workGet[work.Estimate](t, ts, base); got.ConvertedInvoiceID != nil {
		t.Fatalf("link survived deletion: %+v", got.ConvertedInvoiceID)
	}
	conv2 := workPost[work.EstimateConvertResult](t, ts, base+"/convert", nil, http.StatusCreated)
	issued := invIssue(t, ts, conv2.Invoice.ID, nil)
	if got := workGet[work.Estimate](t, ts, base); got.ConvertedInvoiceNumber == nil || *got.ConvertedInvoiceNumber != *issued.Number {
		t.Fatalf("converted number: %+v", got.ConvertedInvoiceNumber)
	}
}

func TestEstimateExpiry(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	body := estimateBody(f.client)
	body["issueDate"] = workDate(-40)
	body["validUntil"] = workDate(-10)
	est := workPost[work.Estimate](t, ts, "/api/v1/estimates", body, http.StatusCreated)
	base := "/api/v1/estimates/" + est.ID
	sent := workPost[work.Estimate](t, ts, base+"/send", nil, http.StatusOK)
	if sent.DisplayStatus != "expired" || sent.Status != "sent" {
		t.Fatalf("display status: %s/%s", sent.Status, sent.DisplayStatus)
	}
	invExpect(t, ts.do(http.MethodPost, base+"/accept", nil), http.StatusConflict, "move its valid-until date forward")
	list := workGet[work.EstimateListResult](t, ts, "/api/v1/estimates?status=expired")
	if len(list.Items) != 1 || list.Items[0].ID != est.ID {
		t.Fatalf("expired filter: %+v", list.Items)
	}
	// Extend it, then it can be accepted.
	body["validUntil"] = workDate(10)
	if rec := ts.do(http.MethodPut, base, body); rec.Code != http.StatusOK {
		t.Fatalf("extend: %d %s", rec.Code, rec.Body)
	}
	workPost[work.Estimate](t, ts, base+"/accept", nil, http.StatusOK)

	other := workPost[work.Estimate](t, ts, "/api/v1/estimates", estimateBody(f.client), http.StatusCreated)
	workPost[work.Estimate](t, ts, "/api/v1/estimates/"+other.ID+"/send", nil, http.StatusOK)
	exp := workPost[work.Estimate](t, ts, "/api/v1/estimates/"+other.ID+"/expire", nil, http.StatusOK)
	if exp.Status != "expired" || exp.Editable {
		t.Fatalf("expire: %+v", exp)
	}
	invExpect(t, ts.do(http.MethodPost, "/api/v1/estimates/"+other.ID+"/convert", nil), http.StatusConflict, "only accepted")
}

func TestEstimatePreviewAndPDF(t *testing.T) {
	f := newWorkFixture(t)
	f.ts.requireRenderer()
	est := workPost[work.Estimate](t, f.ts, "/api/v1/estimates", estimateBody(f.client), http.StatusCreated)
	rec := f.ts.do(http.MethodGet, "/api/v1/estimates/"+est.ID+"/preview", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<svg") {
		t.Fatalf("preview: %d %.200s", rec.Code, rec.Body)
	}
	rec = f.ts.do(http.MethodGet, "/api/v1/estimates/"+est.ID+"/pdf?download=true", nil)
	if rec.Code != http.StatusOK || !bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF")) {
		t.Fatalf("pdf: %d", rec.Code)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, est.Number+".pdf") {
		t.Fatalf("disposition %q", cd)
	}
}

// ── contracts ───────────────────────────────────────────────────────────────

func TestContractsFilesAndExpiry(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	other := invSeedClient(t, ts, "Contoso", nil, nil)
	p := f.project(t, "Website rebuild", "50")

	invExpect(t, ts.do(http.MethodPost, "/api/v1/contracts", map[string]any{"clientId": f.client, "title": "MSA", "startDate": workDate(0), "endDate": workDate(-1)}),
		http.StatusUnprocessableEntity, "before the start date")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/contracts", map[string]any{"clientId": other, "projectId": p.ID, "title": "MSA"}),
		http.StatusUnprocessableEntity, "belongs to Northwind Labs")

	soon := workPost[work.Contract](t, ts, "/api/v1/contracts", map[string]any{
		"clientId": f.client, "projectId": p.ID, "title": "Statement of work", "startDate": workDate(-60), "endDate": workDate(10),
	}, http.StatusCreated)
	if soon.State != "expiring" || soon.DaysLeft == nil || *soon.DaysLeft != 10 || soon.ProjectName == nil {
		t.Fatalf("expiring contract: %+v", soon)
	}
	open := workPost[work.Contract](t, ts, "/api/v1/contracts", map[string]any{"clientId": f.client, "title": "Master services agreement"}, http.StatusCreated)
	if open.State != "active" || open.DaysLeft != nil {
		t.Fatalf("open-ended contract: %+v", open)
	}
	ended := workPost[work.Contract](t, ts, "/api/v1/contracts", map[string]any{"clientId": f.client, "title": "Old SOW", "endDate": workDate(-1)}, http.StatusCreated)
	if ended.State != "ended" {
		t.Fatalf("ended: %+v", ended)
	}

	rec := ts.workUpload("/api/v1/contracts/"+soon.ID+"/files", "signed.pdf", samplePDF)
	if rec.Code != http.StatusOK {
		t.Fatalf("attach: %d %s", rec.Code, rec.Body)
	}
	if c := decode[work.Contract](t, rec); len(c.Files) != 1 || c.Files[0].ContentType != "application/pdf" {
		t.Fatalf("files: %+v", c.Files)
	}
	invExpect(t, ts.workUpload("/api/v1/contracts/"+soon.ID+"/files", "evil.svg", sampleSVG), http.StatusUnprocessableEntity, "PDF, PNG and JPEG")

	expiring := workGet[work.ContractListResult](t, ts, "/api/v1/contracts?expiring=true")
	if len(expiring.Items) != 1 || expiring.Items[0].ID != soon.ID || len(expiring.Items[0].Files) != 1 {
		t.Fatalf("expiring list: %+v", expiring.Items)
	}
	arch := workPost[work.Contract](t, ts, "/api/v1/contracts/"+ended.ID+"/archive", nil, http.StatusOK)
	if arch.State != "archived" {
		t.Fatalf("archive: %+v", arch)
	}
	if all := workGet[work.ContractListResult](t, ts, "/api/v1/contracts"); len(all.Items) != 2 {
		t.Fatalf("active list: %d", len(all.Items))
	}
	if all := workGet[work.ContractListResult](t, ts, "/api/v1/contracts?archived=true"); len(all.Items) != 3 {
		t.Fatalf("with archived: %d", len(all.Items))
	}
}

func TestWorkEndpointsRequireSignIn(t *testing.T) {
	ts := newTestServer(t)
	for _, path := range []string{"/api/v1/projects", "/api/v1/work-logs", "/api/v1/expenses", "/api/v1/estimates", "/api/v1/contracts"} {
		if rec := ts.anon(http.MethodGet, path, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s signed out: %d", path, rec.Code)
		}
	}
}

func TestEstimateDeleteDraft(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts

	// A draft that was never sent can be deleted, lines and all, and is audited.
	draft := workPost[work.Estimate](t, ts, "/api/v1/estimates", estimateBody(f.client), http.StatusCreated)
	if rec := ts.do(http.MethodDelete, "/api/v1/estimates/"+draft.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete draft: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/estimates/"+draft.ID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted estimate still there: %d", rec.Code)
	}
	var audited int
	if err := ts.d.DB.QueryRow(context.Background(),
		`SELECT count(*) FROM audit_log WHERE action = 'estimate.deleted' AND entity_id = $1`, draft.ID).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("audit: %d %v", audited, err)
	}
	if rec := ts.do(http.MethodDelete, "/api/v1/estimates/"+draft.ID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("delete twice: %d", rec.Code)
	}

	// Once sent, a client may have seen it: it stays, and can be archived instead.
	sent := workPost[work.Estimate](t, ts, "/api/v1/estimates", estimateBody(f.client), http.StatusCreated)
	workPost[work.Estimate](t, ts, "/api/v1/estimates/"+sent.ID+"/send", nil, http.StatusOK)
	invExpect(t, ts.do(http.MethodDelete, "/api/v1/estimates/"+sent.ID, nil), http.StatusConflict, "archive this estimate instead")
}
