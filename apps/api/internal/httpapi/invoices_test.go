package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"invoice-studio/api/internal/invoicing"
)

// ── seeding (the business and clients APIs are built elsewhere) ─────────────

type invProfileSeed struct {
	name, currency, notes, footer, template, prefix, format string
	terms                                                   int
	isDefault                                               bool
	paymentDetails                                          string
}

func invSeedProfile(t *testing.T, ts *testServer, p invProfileSeed) string {
	t.Helper()
	if p.name == "" {
		p.name = "Northwind Studio"
	}
	if p.currency == "" {
		p.currency = "USD"
	}
	if p.template == "" {
		p.template = "grid"
	}
	if p.prefix == "" {
		p.prefix = "INV"
	}
	if p.format == "" {
		p.format = "{prefix}-{year}-{seq:3}"
	}
	if p.terms == 0 {
		p.terms = 14
	}
	if p.paymentDetails == "" {
		p.paymentDetails = `[{"label":"Bank","value":"Example Bank (USD)"},{"label":"Account no.","value":"8310 0000 1234"}]`
	}
	var id string
	err := ts.d.DB.QueryRow(context.Background(), `
		INSERT INTO business_profiles (name, default_currency, default_payment_terms, default_notes, default_footer,
			default_template_id, invoice_prefix, invoice_number_format, is_default, payment_details, address, country)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, E'100 Example Street\nSampletown', 'DE') RETURNING id::text`,
		p.name, p.currency, p.terms, p.notes, p.footer, p.template, p.prefix, p.format, p.isDefault, p.paymentDetails).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func invSeedClient(t *testing.T, ts *testServer, name string, currency *string, terms *int) string {
	t.Helper()
	var id string
	err := ts.d.DB.QueryRow(context.Background(), `
		INSERT INTO clients (name, contact_name, email, default_currency, payment_terms, country)
		VALUES ($1, 'Lena Fischer', 'ap@example.com', $2, $3, 'DE') RETURNING id::text`, name, currency, terms).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func invPtr[T any](v T) *T { return &v }

func invLine(desc, qty, price string) map[string]any {
	return map[string]any{"description": desc, "quantity": qty, "unitPrice": price}
}

func invCreate(t *testing.T, ts *testServer, body map[string]any) invoicing.Invoice {
	t.Helper()
	rec := ts.do(http.MethodPost, "/api/v1/invoices", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invoice: %d %s", rec.Code, rec.Body)
	}
	return decode[invoicing.Invoice](t, rec)
}

func invIssue(t *testing.T, ts *testServer, id string, body any) invoicing.Invoice {
	t.Helper()
	rec := ts.do(http.MethodPost, "/api/v1/invoices/"+id+"/issue", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue: %d %s", rec.Code, rec.Body)
	}
	return decode[invoicing.Invoice](t, rec)
}

func invExpect(t *testing.T, rec *httptest.ResponseRecorder, code int, contains string) {
	t.Helper()
	if rec.Code != code || !strings.Contains(rec.Body.String(), contains) {
		t.Fatalf("expected %d containing %q, got %d %s", code, contains, rec.Code, rec.Body)
	}
}

func invToday() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ── tests ───────────────────────────────────────────────────────────────────

func TestInvoiceCalculationIsStored(t *testing.T) {
	ts := newTestServer(t)
	profile := invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Northwind Labs", nil, nil)

	base := map[string]any{
		"businessProfileId": profile, "clientId": client, "currency": "USD",
		"lines": []any{invLine("Development", "20", "47.50"), invLine("Review", "1.5", "33.333")},
	}

	// 950.00 + round(49.9995)=50.00 → 1000.00; 10% off → 100.00; GST 17% of 900 → 153.00; courier 25.
	after := invCreate(t, ts, invMerge(base, map[string]any{
		"discount": map[string]any{"kind": "percent", "value": "10"},
		"taxes":    []any{map[string]any{"name": "GST", "rate": "17"}},
		"charges":  []any{map[string]any{"name": "Courier", "amount": "25"}},
	}))
	want := map[string]string{"subtotal": "1000.00", "discountTotal": "100.00", "taxable": "900.00", "taxTotal": "153.00", "chargeTotal": "25.00", "total": "1078.00", "balance": "1078.00", "amountPaid": "0.00"}
	got := map[string]string{"subtotal": after.Subtotal, "discountTotal": after.DiscountTotal, "taxable": after.Taxable, "taxTotal": after.TaxTotal, "chargeTotal": after.ChargeTotal, "total": after.Total, "balance": after.Balance, "amountPaid": after.AmountPaid}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("after discount: %s = %s, want %s", k, got[k], v)
		}
	}
	if after.Lines[1].Amount != "50.00" || after.Lines[1].Quantity != "1.5" || after.Lines[1].UnitPrice != "33.333" || after.Lines[0].UnitPrice != "47.50" {
		t.Errorf("lines: %+v", after.Lines)
	}
	if after.Taxes[0].Amount != "153.00" || after.TaxBase != "after_discount" || after.Discount == nil || after.Discount.Value != "10" {
		t.Errorf("taxes/discount: %+v %s %+v", after.Taxes, after.TaxBase, after.Discount)
	}
	// Stored in the database too.
	var stored string
	if err := ts.d.DB.QueryRow(context.Background(), `SELECT total::text FROM invoices WHERE id = $1`, after.ID).Scan(&stored); err != nil || stored != "1078.0000" {
		t.Errorf("stored total %q (%v)", stored, err)
	}
	if err := ts.d.DB.QueryRow(context.Background(), `SELECT amount::text FROM invoice_line_items WHERE invoice_id = $1 AND position = 1`, after.ID).Scan(&stored); err != nil || stored != "50.0000" {
		t.Errorf("stored line amount %q (%v)", stored, err)
	}

	// Tax before discount: 17% of 1000 → 170.00; total 1000 − 100 + 170 = 1070.00.
	before := invCreate(t, ts, invMerge(base, map[string]any{
		"discount": map[string]any{"kind": "percent", "value": "10"},
		"taxBase":  "before_discount",
		"taxes":    []any{map[string]any{"name": "GST", "rate": "17"}},
	}))
	if before.TaxTotal != "170.00" || before.Total != "1070.00" || before.Taxable != "1000.00" {
		t.Errorf("before discount: tax %s total %s taxable %s", before.TaxTotal, before.Total, before.Taxable)
	}

	// No tax at all, fixed discount.
	none := invCreate(t, ts, invMerge(base, map[string]any{"discount": map[string]any{"kind": "fixed", "value": "0.50"}}))
	if none.TaxTotal != "0.00" || len(none.Taxes) != 0 || none.Total != "999.50" || none.Discount.Value != "0.50" {
		t.Errorf("no tax: %+v", none)
	}

	// JPY has no minor units.
	yen := invCreate(t, ts, map[string]any{"clientId": client, "currency": "JPY", "lines": []any{invLine("Design", "3", "3333.5")}})
	if yen.Total != "10001" || yen.Lines[0].UnitPrice != "3333.5" {
		t.Errorf("JPY: total %s price %s", yen.Total, yen.Lines[0].UnitPrice)
	}
}

func invMerge(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func TestInvoiceDefaults(t *testing.T) {
	ts := newTestServer(t)
	profile := invSeedProfile(t, ts, invProfileSeed{isDefault: true, currency: "EUR", terms: 30, notes: "Thanks!", footer: "Northwind Studio", template: "margin"})
	plain := invSeedClient(t, ts, "Plain Client", nil, nil)
	custom := invSeedClient(t, ts, "Custom Client", invPtr("GBP"), invPtr(7))

	inv := invCreate(t, ts, map[string]any{"clientId": plain, "lines": []any{invLine("Work", "1", "100")}})
	td := invToday()
	if inv.BusinessProfileID != profile || inv.Currency != "EUR" || inv.Notes != "Thanks!" || inv.Footer != "Northwind Studio" || inv.TemplateID != "margin" || inv.Title != "Invoice" {
		t.Errorf("profile defaults: %+v", inv)
	}
	if *inv.IssueDate != td.Format("2006-01-02") || *inv.DueDate != td.AddDate(0, 0, 30).Format("2006-01-02") {
		t.Errorf("dates: %s %s", *inv.IssueDate, *inv.DueDate)
	}
	if inv.Status != "draft" || inv.DisplayStatus != "draft" || inv.Number != nil || inv.ClientName != "Plain Client" || inv.BusinessName != "Northwind Studio" {
		t.Errorf("draft fields: %+v", inv)
	}

	inv = invCreate(t, ts, map[string]any{"clientId": custom, "issueDate": "2027-01-05", "notes": "", "lines": []any{invLine("Work", "1", "100")}})
	if inv.Currency != "GBP" || *inv.DueDate != "2027-01-12" || inv.Notes != "" {
		t.Errorf("client overrides: %s %s %q", inv.Currency, *inv.DueDate, inv.Notes)
	}

	// A draft can start without lines; totals are zero until lines are added.
	empty := invCreate(t, ts, map[string]any{"clientId": plain, "lines": []any{}})
	if empty.Total != "0.00" || len(empty.Lines) != 0 {
		t.Errorf("empty draft: %+v", empty)
	}
	rec := ts.do(http.MethodPost, "/api/v1/invoices/"+empty.ID+"/issue", nil)
	invExpect(t, rec, 422, "body.lines")
}

func TestInvoiceValidation(t *testing.T) {
	ts := newTestServer(t)
	invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Northwind", nil, nil)

	rec := ts.do(http.MethodPost, "/api/v1/invoices", map[string]any{
		"clientId": client,
		"lines": []any{
			invLine("Fine", "1", "10"),
			invLine("", "1", "10"),
			invLine("Bad qty", "0", "10"),
			invLine("Bad price", "1", "abc"),
			invLine("Too precise", "1.00001", "10"),
		},
		"taxes":    []any{map[string]any{"name": "", "rate": "120"}},
		"charges":  []any{map[string]any{"name": "Fee", "amount": "1.005"}},
		"discount": map[string]any{"kind": "percent", "value": "150"},
		"dueDate":  "2000-01-01",
	})
	for _, loc := range []string{"body.lines[1].description", "body.lines[2].quantity", "body.lines[3].unitPrice", "body.lines[4].quantity",
		"body.taxes[0].name", "body.taxes[0].rate", "body.charges[0].amount", "body.discount.value", "body.dueDate"} {
		if !strings.Contains(rec.Body.String(), `"location":"`+loc+`"`) {
			t.Errorf("missing %s in %d %s", loc, rec.Code, rec.Body)
		}
	}
	if rec.Code != 422 {
		t.Fatalf("status %d", rec.Code)
	}

	// Negative quantities and unit prices.
	rec = ts.do(http.MethodPost, "/api/v1/invoices", map[string]any{"clientId": client, "lines": []any{invLine("A", "-1", "-5")}})
	invExpect(t, rec, 422, "body.lines[0].unitPrice")

	// A fixed discount larger than the subtotal.
	rec = ts.do(http.MethodPost, "/api/v1/invoices", map[string]any{"clientId": client, "lines": []any{invLine("A", "1", "5")}, "discount": map[string]any{"kind": "fixed", "value": "6"}})
	invExpect(t, rec, 422, `"location":"body.discount.value"`)

	// Unknown references.
	rec = ts.do(http.MethodPost, "/api/v1/invoices", map[string]any{"clientId": "00000000-0000-0000-0000-000000000000", "lines": []any{}})
	invExpect(t, rec, 422, "body.clientId")
	rec = ts.do(http.MethodPost, "/api/v1/invoices", map[string]any{"clientId": client, "currency": "XXX", "templateId": "nope", "lines": []any{}})
	invExpect(t, rec, 422, "body.templateId")
	if !strings.Contains(rec.Body.String(), "body.currency") {
		t.Errorf("currency: %s", rec.Body)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/invoices/not-a-uuid", nil); rec.Code != 404 && rec.Code != 422 {
		t.Errorf("bad id: %d", rec.Code)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/invoices/00000000-0000-0000-0000-000000000000", nil); rec.Code != 404 {
		t.Errorf("missing invoice: %d", rec.Code)
	}
}

func TestInvoiceNeedsAProfile(t *testing.T) {
	ts := newTestServer(t)
	client := invSeedClient(t, ts, "Northwind", nil, nil)
	rec := ts.do(http.MethodPost, "/api/v1/invoices", map[string]any{"clientId": client, "lines": []any{}})
	invExpect(t, rec, 422, "add a business profile")
}

func TestInvoiceDraftEditingAndImmutability(t *testing.T) {
	ts := newTestServer(t)
	profile := invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Northwind", nil, nil)
	inv := invCreate(t, ts, map[string]any{"clientId": client, "lines": []any{invLine("A", "1", "10"), invLine("B", "2", "10")}, "taxes": []any{map[string]any{"name": "VAT", "rate": "20"}}})

	// PUT replaces lines, taxes and charges wholesale.
	rec := ts.do(http.MethodPut, "/api/v1/invoices/"+inv.ID, map[string]any{
		"businessProfileId": profile, "clientId": client, "title": "Retainer", "reference": "PO-7",
		"lines": []any{invLine("C", "3", "100")}, "charges": []any{map[string]any{"name": "Fee", "amount": "5"}},
	})
	if rec.Code != 200 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	upd := decode[invoicing.Invoice](t, rec)
	if len(upd.Lines) != 1 || upd.Lines[0].Description != "C" || len(upd.Taxes) != 0 || upd.Total != "305.00" || upd.Title != "Retainer" || upd.Reference != "PO-7" {
		t.Fatalf("updated: %+v", upd)
	}

	// Duplicate a draft.
	rec = ts.do(http.MethodPost, "/api/v1/invoices/"+inv.ID+"/duplicate", nil)
	invExpect(t, rec, 201, `"status":"draft"`)
	dup := decode[invoicing.Invoice](t, rec)
	if dup.ID == inv.ID || dup.Total != "305.00" || dup.Lines[0].Description != "C" || dup.Charges[0].Amount != "5.00" {
		t.Errorf("duplicate: %+v", dup)
	}

	issued := invIssue(t, ts, inv.ID, nil)
	if issued.Status != "issued" || issued.Number == nil || issued.IssuedAt == nil || issued.DisplayStatus != "unpaid" {
		t.Fatalf("issued: %+v", issued)
	}

	// Issued invoices can't be edited, deleted or issued again.
	rec = ts.do(http.MethodPut, "/api/v1/invoices/"+inv.ID, map[string]any{"clientId": client, "lines": []any{invLine("D", "1", "1")}})
	invExpect(t, rec, 409, "can't be edited")
	invExpect(t, ts.do(http.MethodDelete, "/api/v1/invoices/"+inv.ID, nil), 409, "void")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/invoices/"+inv.ID+"/issue", nil), 409, "already issued")

	// Snapshots freeze the client: renaming it doesn't change the issued invoice.
	if _, err := ts.d.DB.Exec(context.Background(), `UPDATE clients SET name = 'Renamed' WHERE id = $1`, client); err != nil {
		t.Fatal(err)
	}
	got := decode[invoicing.Invoice](t, ts.do(http.MethodGet, "/api/v1/invoices/"+inv.ID, nil))
	if got.ClientName != "Northwind" || got.Total != "305.00" {
		t.Errorf("issued invoice changed: %s %s", got.ClientName, got.Total)
	}
	if d := decode[invoicing.Invoice](t, ts.do(http.MethodGet, "/api/v1/invoices/"+dup.ID, nil)); d.ClientName != "Renamed" {
		t.Errorf("draft should follow the live client: %s", d.ClientName)
	}

	// Drafts can be deleted.
	if rec := ts.do(http.MethodDelete, "/api/v1/invoices/"+dup.ID, nil); rec.Code != 204 {
		t.Fatalf("delete draft: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/invoices/"+dup.ID, nil); rec.Code != 404 {
		t.Errorf("deleted draft still there: %d", rec.Code)
	}

	// Snapshots and audit entry.
	var hasSnapshots bool
	var audits int
	_ = ts.d.DB.QueryRow(context.Background(), `SELECT business_snapshot IS NOT NULL AND client_snapshot IS NOT NULL AND design_snapshot ->> 'id' = 'grid' FROM invoices WHERE id = $1`, inv.ID).Scan(&hasSnapshots)
	_ = ts.d.DB.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'invoice.issued' AND entity_id = $1`, inv.ID).Scan(&audits)
	if !hasSnapshots || audits != 1 {
		t.Errorf("snapshots %v audits %d", hasSnapshots, audits)
	}
}

func TestInvoiceNumbering(t *testing.T) {
	ts := newTestServer(t)
	yearly := invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	plain := invSeedProfile(t, ts, invProfileSeed{name: "Side Gig", prefix: "SG", format: "{prefix}{seq}"})
	client := invSeedClient(t, ts, "Northwind", nil, nil)

	num := func(profile, issueDate string) string {
		inv := invCreate(t, ts, map[string]any{"businessProfileId": profile, "clientId": client, "issueDate": issueDate, "lines": []any{invLine("A", "1", "1")}})
		return *invIssue(t, ts, inv.ID, map[string]any{"issueDate": issueDate}).Number
	}
	got := []string{
		num(yearly, "2026-12-30"), num(yearly, "2026-12-31"), num(yearly, "2027-01-02"), num(yearly, "2027-01-03"),
		num(plain, "2026-12-30"), num(plain, "2027-01-02"),
	}
	want := []string{"INV-2026-001", "INV-2026-002", "INV-2027-001", "INV-2027-002", "SG1", "SG2"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("number %d = %s, want %s", i, got[i], want[i])
		}
	}

	// The due date moves with the issue date, keeping the terms.
	inv := invCreate(t, ts, map[string]any{"clientId": client, "issueDate": "2027-02-01", "dueDate": "2027-02-11", "lines": []any{invLine("A", "1", "1")}})
	issued := invIssue(t, ts, inv.ID, map[string]any{"issueDate": "2027-02-05"})
	if *issued.IssueDate != "2027-02-05" || *issued.DueDate != "2027-02-15" {
		t.Errorf("dates after issue: %s %s", *issued.IssueDate, *issued.DueDate)
	}
	// Issuing without a date uses today.
	inv = invCreate(t, ts, map[string]any{"clientId": client, "issueDate": "2027-03-01", "lines": []any{invLine("A", "1", "1")}})
	if issued := invIssue(t, ts, inv.ID, nil); *issued.IssueDate != invToday().Format("2006-01-02") {
		t.Errorf("default issue date: %s", *issued.IssueDate)
	}
}

func TestInvoiceNumberingIsGapFreeUnderConcurrency(t *testing.T) {
	ts := newTestServer(t)
	invSeedProfile(t, ts, invProfileSeed{isDefault: true, format: "{prefix}-{seq:4}"})
	client := invSeedClient(t, ts, "Northwind", nil, nil)

	const n = 20
	ids := make([]string, n)
	for i := range ids {
		ids[i] = invCreate(t, ts, map[string]any{"clientId": client, "lines": []any{invLine("A", "1", "1")}}).ID
	}
	numbers := make([]string, n)
	var wg sync.WaitGroup
	errs := make(chan string, n)
	for i := range ids {
		wg.Go(func() {
			rec := ts.do(http.MethodPost, "/api/v1/invoices/"+ids[i]+"/issue", nil)
			if rec.Code != 200 {
				errs <- fmt.Sprintf("%d %s", rec.Code, rec.Body)
				return
			}
			numbers[i] = *decode[invoicing.Invoice](t, rec).Number
		})
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	sort.Strings(numbers)
	for i, got := range numbers {
		if want := fmt.Sprintf("INV-%04d", i+1); got != want {
			t.Fatalf("numbers not gap-free: %v", numbers)
		}
	}
}

func TestInvoiceIssueIsIdempotent(t *testing.T) {
	ts := newTestServer(t)
	invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Northwind", nil, nil)
	inv := invCreate(t, ts, map[string]any{"clientId": client, "lines": []any{invLine("A", "1", "1")}})
	other := invCreate(t, ts, map[string]any{"clientId": client, "lines": []any{invLine("A", "1", "1")}})

	h := http.Header{"Idempotency-Key": {"issue-123"}}
	path := "/api/v1/invoices/" + inv.ID + "/issue"
	first := ts.send(http.MethodPost, path, map[string]any{}, ts.cookie, h)
	second := ts.send(http.MethodPost, path, map[string]any{}, ts.cookie, h)
	if first.Code != 200 || second.Code != 200 {
		t.Fatalf("idempotent issue: %d %d %s", first.Code, second.Code, second.Body)
	}
	a, b := decode[invoicing.Invoice](t, first), decode[invoicing.Invoice](t, second)
	if *a.Number != *b.Number || *a.Number != "INV-"+fmt.Sprint(invToday().Year())+"-001" {
		t.Errorf("numbers %s %s", *a.Number, *b.Number)
	}
	// The same key with a different request is refused; no key means a plain conflict.
	invExpect(t, ts.send(http.MethodPost, path, map[string]any{"issueDate": "2027-01-01"}, ts.cookie, h), 422, "Idempotency-Key")
	invExpect(t, ts.do(http.MethodPost, path, nil), 409, "already issued")
	// Keys are scoped to the invoice: the same key issues another invoice normally.
	rec := ts.send(http.MethodPost, "/api/v1/invoices/"+other.ID+"/issue", map[string]any{}, ts.cookie, h)
	if rec.Code != 200 || *decode[invoicing.Invoice](t, rec).Number != "INV-"+fmt.Sprint(invToday().Year())+"-002" {
		t.Errorf("other invoice: %d %s", rec.Code, rec.Body)
	}
}

func TestInvoiceVoid(t *testing.T) {
	ts := newTestServer(t)
	invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Northwind", nil, nil)
	draft := invCreate(t, ts, map[string]any{"clientId": client, "lines": []any{invLine("A", "2", "50")}})

	invExpect(t, ts.do(http.MethodPost, "/api/v1/invoices/"+draft.ID+"/void", map[string]any{"reason": "Mistake"}), 409, "delete the draft")
	issued := invIssue(t, ts, draft.ID, nil)
	invExpect(t, ts.do(http.MethodPost, "/api/v1/invoices/"+issued.ID+"/void", map[string]any{"reason": "   "}), 422, "body.reason")

	// Payments applied block voiding.
	if _, err := ts.d.DB.Exec(context.Background(), `UPDATE invoices SET amount_paid = 40 WHERE id = $1`, issued.ID); err != nil {
		t.Fatal(err)
	}
	got := decode[invoicing.Invoice](t, ts.do(http.MethodGet, "/api/v1/invoices/"+issued.ID, nil))
	if got.Balance != "60.00" || got.AmountPaid != "40.00" || got.DisplayStatus != "partial" {
		t.Errorf("partial: %+v", got)
	}
	invExpect(t, ts.do(http.MethodPost, "/api/v1/invoices/"+issued.ID+"/void", map[string]any{"reason": "Wrong rate"}), 409, "payments applied")
	if _, err := ts.d.DB.Exec(context.Background(), `UPDATE invoices SET amount_paid = 0 WHERE id = $1`, issued.ID); err != nil {
		t.Fatal(err)
	}

	rec := ts.do(http.MethodPost, "/api/v1/invoices/"+issued.ID+"/void", map[string]any{"reason": "Wrong rate", "replace": true})
	if rec.Code != 200 {
		t.Fatalf("void: %d %s", rec.Code, rec.Body)
	}
	out := decode[struct {
		Invoice     invoicing.Invoice  `json:"invoice"`
		Replacement *invoicing.Invoice `json:"replacement"`
	}](t, rec)
	if out.Invoice.Status != "void" || out.Invoice.VoidReason != "Wrong rate" || out.Invoice.VoidedAt == nil || out.Invoice.Number == nil {
		t.Errorf("voided: %+v", out.Invoice)
	}
	if out.Replacement == nil || out.Replacement.Status != "draft" || out.Replacement.ReplacesInvoiceID == nil || *out.Replacement.ReplacesInvoiceID != issued.ID || out.Replacement.Total != "100.00" {
		t.Errorf("replacement: %+v", out.Replacement)
	}
	invExpect(t, ts.do(http.MethodPost, "/api/v1/invoices/"+issued.ID+"/void", map[string]any{"reason": "Again"}), 409, "already void")

	// Without replace there is no replacement.
	other := invIssue(t, ts, invCreate(t, ts, map[string]any{"clientId": client, "lines": []any{invLine("A", "1", "1")}}).ID, nil)
	rec = ts.do(http.MethodPost, "/api/v1/invoices/"+other.ID+"/void", map[string]any{"reason": "Duplicate"})
	if rec.Code != 200 || strings.Contains(rec.Body.String(), `"replacement"`) {
		t.Errorf("void without replace: %d %s", rec.Code, rec.Body)
	}
}

func TestInvoiceListFiltersAndTotals(t *testing.T) {
	ts := newTestServer(t)
	profile := invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	acme := invSeedClient(t, ts, "Acme Corp", nil, nil)
	globex := invSeedClient(t, ts, "Globex", invPtr("EUR"), nil)
	td := invToday()
	past := td.AddDate(0, 0, -30).Format("2006-01-02")

	mk := func(client, issueDate, price string) invoicing.Invoice {
		return invCreate(t, ts, map[string]any{"clientId": client, "issueDate": issueDate, "title": "Invoice", "lines": []any{invLine("Work", "1", price)}})
	}
	draft := mk(acme, td.Format("2006-01-02"), "10")
	overdue := invIssue(t, ts, mk(acme, past, "100").ID, map[string]any{"issueDate": past}) // due 16 days ago
	unpaid := invIssue(t, ts, mk(globex, td.Format("2006-01-02"), "200").ID, nil)
	paid := invIssue(t, ts, mk(acme, td.Format("2006-01-02"), "300").ID, nil)
	voided := invIssue(t, ts, mk(globex, td.Format("2006-01-02"), "400").ID, nil)
	if _, err := ts.d.DB.Exec(context.Background(), `UPDATE invoices SET amount_paid = total WHERE id = $1`, paid.ID); err != nil {
		t.Fatal(err)
	}
	ts.do(http.MethodPost, "/api/v1/invoices/"+voided.ID+"/void", map[string]any{"reason": "x"})

	list := func(query string) invoicing.InvoiceListResult {
		t.Helper()
		rec := ts.do(http.MethodGet, "/api/v1/invoices"+query, nil)
		if rec.Code != 200 {
			t.Fatalf("list %s: %d %s", query, rec.Code, rec.Body)
		}
		return decode[invoicing.InvoiceListResult](t, rec)
	}
	ids := func(r invoicing.InvoiceListResult) []string {
		out := []string{}
		for _, it := range r.Items {
			out = append(out, it.ID)
		}
		sort.Strings(out)
		return out
	}
	sorted := func(s ...string) []string { sort.Strings(s); return s }
	cases := map[string][]string{
		"":                   sorted(draft.ID, overdue.ID, unpaid.ID, paid.ID, voided.ID),
		"?status=draft":      {draft.ID},
		"?status=void":       {voided.ID},
		"?status=overdue":    {overdue.ID},
		"?status=paid":       {paid.ID},
		"?status=unpaid":     sorted(overdue.ID, unpaid.ID),
		"?status=issued":     sorted(overdue.ID, unpaid.ID, paid.ID),
		"?client=" + globex:  sorted(unpaid.ID, voided.ID),
		"?q=glob":            sorted(unpaid.ID, voided.ID),
		"?q=" + *paid.Number: {paid.ID},
		"?issuedFrom=" + past + "&issuedTo=" + past: {overdue.ID},
		"?businessProfile=" + profile:               sorted(draft.ID, overdue.ID, unpaid.ID, paid.ID, voided.ID),
	}
	for q, want := range cases {
		if got := ids(list(q)); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("list %q: got %d items, want %d", q, len(got), len(want))
		}
	}

	all := list("")
	statuses := map[string]string{}
	for _, it := range all.Items {
		statuses[it.ID] = it.DisplayStatus
	}
	if statuses[overdue.ID] != "overdue" || statuses[paid.ID] != "paid" || statuses[unpaid.ID] != "unpaid" || statuses[voided.ID] != "void" || statuses[draft.ID] != "draft" {
		t.Errorf("display statuses: %v", statuses)
	}
	totals := map[string]invoicing.InvoiceCurrencyTotals{}
	for _, tt := range all.Totals {
		totals[tt.Currency] = tt
	}
	if totals["USD"].Outstanding != "100.00" || totals["USD"].Overdue != "100.00" || totals["EUR"].Outstanding != "200.00" || totals["EUR"].Overdue != "0.00" {
		t.Errorf("totals: %+v", all.Totals)
	}
	for _, it := range all.Items {
		if it.ID == overdue.ID && (it.ClientName != "Acme Corp" || it.Balance != "100.00" || it.Total != "100.00") {
			t.Errorf("item: %+v", it)
		}
	}

	// Cursor pagination walks everything exactly once.
	seen := map[string]bool{}
	cursor := ""
	for pages := 0; ; pages++ {
		q := "?limit=2"
		if cursor != "" {
			q += "&cursor=" + cursor
		}
		page := list(q)
		for _, it := range page.Items {
			if seen[it.ID] {
				t.Fatalf("seen %s twice", it.ID)
			}
			seen[it.ID] = true
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
		if pages > 5 {
			t.Fatal("too many pages")
		}
	}
	if len(seen) != 5 {
		t.Errorf("paged through %d invoices", len(seen))
	}
	invExpect(t, ts.do(http.MethodGet, "/api/v1/invoices?cursor=garbage", nil), 422, "query.cursor")
	if rec := ts.do(http.MethodGet, "/api/v1/invoices?status=nope", nil); rec.Code != 422 {
		t.Errorf("bad status: %d", rec.Code)
	}

	// Dashboard summary.
	rec := ts.do(http.MethodGet, "/api/v1/invoices/summary", nil)
	if rec.Code != 200 {
		t.Fatalf("summary: %d %s", rec.Code, rec.Body)
	}
	sum := decode[invoicing.InvoiceSummary](t, rec)
	byCur := map[string]invoicing.InvoiceCurrencySummary{}
	for _, c := range sum.Currencies {
		byCur[c.Currency] = c
	}
	usd := byCur["USD"]
	if usd.Outstanding != "100.00" || usd.OverdueCount != 1 || usd.Overdue != "100.00" || sum.DraftCount != 1 || sum.Month != td.Format("2006-01") {
		t.Errorf("summary: %+v", sum)
	}
	if usd.IssuedThisMonth != "300.00" && usd.IssuedThisMonth != "400.00" {
		// 300 (paid) is always this month; the overdue one counts only if 30 days ago is still this month.
		t.Errorf("issued this month: %s", usd.IssuedThisMonth)
	}
	if byCur["EUR"].Outstanding != "200.00" || byCur["EUR"].IssuedThisMonth != "200.00" {
		t.Errorf("EUR summary: %+v", byCur["EUR"])
	}
}

func TestInvoiceSummaryCollected(t *testing.T) {
	ts := newTestServer(t)
	invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Acme", nil, nil)
	inv := invIssue(t, ts, invCreate(t, ts, map[string]any{"clientId": client, "lines": []any{invLine("A", "1", "500")}}).ID, nil)
	ctx := context.Background()
	var payment string
	if err := ts.d.DB.QueryRow(ctx, `INSERT INTO payments (client_id, currency, amount, received_on) VALUES ($1, 'USD', 600, $2) RETURNING id::text`, client, invToday()).Scan(&payment); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.d.DB.Exec(ctx, `INSERT INTO payment_allocations (payment_id, invoice_id, amount) VALUES ($1, $2, 450)`, payment, inv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.d.DB.Exec(ctx, `UPDATE invoices SET amount_paid = 450, updated_at = now() WHERE id = $1`, inv.ID); err != nil {
		t.Fatal(err)
	}
	sum := decode[invoicing.InvoiceSummary](t, ts.do(http.MethodGet, "/api/v1/invoices/summary", nil))
	if len(sum.Currencies) != 1 || sum.Currencies[0].CollectedThisMonth != "450.00" || sum.Currencies[0].Outstanding != "50.00" {
		t.Errorf("collected: %+v", sum.Currencies)
	}
}

func TestInvoicePreviewAndPDF(t *testing.T) {
	ts := newTestServer(t)
	ts.requireRenderer()
	invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Northwind", nil, nil)
	inv := invCreate(t, ts, map[string]any{
		"clientId": client, "reference": "PO-1",
		"lines":    []any{invLine("Development", "20", "47.50")},
		"discount": map[string]any{"kind": "percent", "value": "10"},
		"taxes":    []any{map[string]any{"name": "GST", "rate": "17"}},
	})

	rec := ts.do(http.MethodGet, "/api/v1/invoices/"+inv.ID+"/preview", nil)
	if rec.Code != 200 {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	pv := decode[struct {
		Pages    []string `json:"pages"`
		Elements []any    `json:"elements"`
	}](t, rec)
	if len(pv.Pages) != 1 || !strings.Contains(pv.Pages[0], "<svg") || len(pv.Elements) == 0 {
		t.Fatalf("preview pages=%d elements=%d", len(pv.Pages), len(pv.Elements))
	}

	rec = ts.do(http.MethodGet, "/api/v1/invoices/"+inv.ID+"/pdf", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "%PDF-") || !strings.Contains(rec.Header().Get("Content-Disposition"), `filename="draft-`+inv.ID[:8]+`.pdf"`) {
		t.Fatalf("draft pdf: %d %s", rec.Code, rec.Header().Get("Content-Disposition"))
	}

	issued := invIssue(t, ts, inv.ID, nil)
	rec = ts.do(http.MethodGet, "/api/v1/invoices/"+inv.ID+"/pdf?download=true", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Disposition") != `attachment; filename="`+*issued.Number+`.pdf"` {
		t.Fatalf("issued pdf: %d %s", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	first := rec.Body.String()
	second := ts.do(http.MethodGet, "/api/v1/invoices/"+inv.ID+"/pdf", nil).Body.String()
	var docs int
	_ = ts.d.DB.QueryRow(context.Background(), `SELECT count(*) FROM generated_documents WHERE invoice_id = $1`, inv.ID).Scan(&docs)
	if docs != 1 || first != second {
		t.Errorf("PDF should be cached: %d documents, same=%v", docs, first == second)
	}
	// A change to the invoice (payment, void) makes the cached PDF stale.
	if _, err := ts.d.DB.Exec(context.Background(), `UPDATE invoices SET amount_paid = 10, updated_at = now() WHERE id = $1`, inv.ID); err != nil {
		t.Fatal(err)
	}
	ts.do(http.MethodGet, "/api/v1/invoices/"+inv.ID+"/pdf", nil)
	_ = ts.d.DB.QueryRow(context.Background(), `SELECT count(*) FROM generated_documents WHERE invoice_id = $1`, inv.ID).Scan(&docs)
	if docs != 2 {
		t.Errorf("stale PDF reused: %d documents", docs)
	}
}
