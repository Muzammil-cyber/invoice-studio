package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/payments"
)

// payFixture seeds a business profile and helps create clients and invoices
// directly in the database (their APIs live in other files).
type payFixture struct {
	*testServer
	profileID uuid.UUID
	seq       int
}

func newPayFixture(t *testing.T) *payFixture {
	t.Helper()
	ts := newTestServer(t)
	f := &payFixture{testServer: ts}
	f.exec(`INSERT INTO business_profiles (name, is_default) VALUES ('Studio', true) RETURNING id`, &f.profileID)
	return f
}

func (f *payFixture) exec(sql string, dest any, args ...any) {
	f.t.Helper()
	row := f.d.DB.QueryRow(context.Background(), sql, args...)
	if dest == nil {
		var ignore any
		dest = &ignore
	}
	if err := row.Scan(dest); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *payFixture) client(name string) uuid.UUID {
	var id uuid.UUID
	f.exec(`INSERT INTO clients (name) VALUES ($1) RETURNING id`, &id, name)
	return id
}

// invoice creates an invoice in the given status. Issued and void invoices get a number.
func (f *payFixture) invoice(clientID uuid.UUID, status, currency, total string) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if status == "draft" {
		f.exec(`INSERT INTO invoices (business_profile_id, client_id, currency, total) VALUES ($1, $2, $3, $4) RETURNING id`,
			&id, f.profileID, clientID, currency, total)
		return id
	}
	f.seq++
	f.exec(`INSERT INTO invoices (business_profile_id, client_id, status, number, currency, issue_date, due_date, issued_at, total)
		VALUES ($1, $2, $3, $4, $5, current_date, current_date + 14, now(), $6) RETURNING id`,
		&id, f.profileID, clientID, status, fmt.Sprintf("INV-%03d", f.seq), currency, total)
	return id
}

func (f *payFixture) amountPaid(invoiceID uuid.UUID) string {
	f.t.Helper()
	var paid decimal.Decimal
	f.exec(`SELECT amount_paid FROM invoices WHERE id = $1`, &paid, invoiceID)
	return paid.StringFixed(2)
}

func (f *payFixture) record(body map[string]any) payments.PaymentDetail {
	f.t.Helper()
	rec := f.do(http.MethodPost, "/api/v1/payments", body)
	if rec.Code != http.StatusCreated {
		f.t.Fatalf("record payment: %d %s", rec.Code, rec.Body)
	}
	return decode[payments.PaymentDetail](f.t, rec)
}

func expectProblem(t *testing.T, rec *httptest.ResponseRecorder, code int, contains string) {
	t.Helper()
	if rec.Code != code || !strings.Contains(rec.Body.String(), contains) {
		t.Fatalf("expected %d containing %q, got %d %s", code, contains, rec.Code, rec.Body)
	}
}

func TestPaymentsWorkedExample(t *testing.T) {
	f := newPayFixture(t)
	acme := f.client("Acme")
	inv1 := f.invoice(acme, "issued", "USD", "950.00")
	inv2 := f.invoice(acme, "issued", "USD", "600.00")

	// The client pays $1,000 against INV-001 ($950): $950 applied, $50 credit.
	p := f.record(map[string]any{"clientId": acme, "currency": "USD", "amount": "1000", "receivedOn": "2027-01-15", "method": "Bank transfer", "invoiceId": inv1})
	if p.Amount != "1000.00" || p.Allocated != "950.00" || p.Unallocated != "50.00" || p.Status != "partial" || len(p.Allocations) != 1 || p.Allocations[0].InvoiceNumber != "INV-001" {
		t.Fatalf("payment: %+v", p)
	}
	if got := f.amountPaid(inv1); got != "950.00" {
		t.Fatalf("INV-001 paid %s", got)
	}

	rec := f.do(http.MethodGet, "/api/v1/clients/"+acme.String()+"/credit", nil)
	credit := decode[payments.ClientCredit](t, rec)
	if rec.Code != 200 || len(credit.Credits) != 1 || credit.Credits[0].Amount != "50.00" || credit.Credits[0].Payments[0].PaymentID != p.ID {
		t.Fatalf("credit: %d %s", rec.Code, rec.Body)
	}

	// INV-002 shows the $50 available, then takes it: $550 due.
	ip := decode[payments.InvoicePayments](t, f.do(http.MethodGet, "/api/v1/invoices/"+inv2.String()+"/payments", nil))
	if ip.AvailableCredit != "50.00" || ip.Balance != "600.00" || len(ip.Payments) != 0 {
		t.Fatalf("invoice payments before: %+v", ip)
	}
	rec = f.do(http.MethodPost, "/api/v1/clients/"+acme.String()+"/apply-credit", map[string]any{"invoiceId": inv2})
	applied := decode[payments.ApplyCreditResult](t, rec)
	if rec.Code != 200 || applied.Applied != "50.00" || applied.Balance != "550.00" || applied.RemainingCredit != "0.00" || len(applied.Allocations) != 1 {
		t.Fatalf("apply credit: %d %s", rec.Code, rec.Body)
	}
	if got := f.amountPaid(inv2); got != "50.00" {
		t.Fatalf("INV-002 paid %s", got)
	}
	ip = decode[payments.InvoicePayments](t, f.do(http.MethodGet, "/api/v1/invoices/"+inv2.String()+"/payments", nil))
	if ip.AvailableCredit != "0.00" || ip.Balance != "550.00" || len(ip.Payments) != 1 || ip.Payments[0].Amount != "50.00" || ip.Payments[0].Method != "Bank transfer" {
		t.Fatalf("invoice payments after: %+v", ip)
	}
	got := decode[payments.PaymentDetail](t, f.do(http.MethodGet, "/api/v1/payments/"+p.ID.String(), nil))
	if got.Status != "allocated" || got.Unallocated != "0.00" || len(got.Allocations) != 2 {
		t.Fatalf("payment after credit: %+v", got)
	}
	// No credit left: applying again says so.
	rec = f.do(http.MethodPost, "/api/v1/clients/"+acme.String()+"/apply-credit", map[string]any{"invoiceId": inv2})
	expectProblem(t, rec, 422, "no USD credit")

	var audits int
	f.exec(`SELECT count(*) FROM audit_log WHERE entity_type = 'payment'`, &audits)
	if audits != 2 {
		t.Fatalf("audit entries: %d", audits)
	}
}

func TestPartialPaymentsAndExplicitAllocations(t *testing.T) {
	f := newPayFixture(t)
	c := f.client("Globex")
	a := f.invoice(c, "issued", "EUR", "500.00")
	b := f.invoice(c, "issued", "EUR", "300.00")

	p := f.record(map[string]any{"clientId": c, "currency": "EUR", "amount": "200.00", "receivedOn": "2027-02-01", "invoiceId": a})
	if p.Allocated != "200.00" || p.Status != "allocated" || f.amountPaid(a) != "200.00" {
		t.Fatalf("partial: %+v paid %s", p, f.amountPaid(a))
	}
	// Spread one payment across two invoices, keep 50 as credit.
	p = f.record(map[string]any{"clientId": c, "currency": "EUR", "amount": "650.00", "receivedOn": "2027-02-10", "allocations": []map[string]any{
		{"invoiceId": a, "amount": "300.00"}, {"invoiceId": b, "amount": "300"},
	}})
	if p.Allocated != "600.00" || p.Unallocated != "50.00" || f.amountPaid(a) != "500.00" || f.amountPaid(b) != "300.00" {
		t.Fatalf("split: %+v", p)
	}
	// A payment with no invoice is all credit.
	p = f.record(map[string]any{"clientId": c, "currency": "EUR", "amount": "75", "receivedOn": "2027-02-11"})
	if p.Status != "unallocated" || p.Unallocated != "75.00" {
		t.Fatalf("credit only: %+v", p)
	}
	// invoiceId on a paid invoice: nothing to apply, all credit.
	p = f.record(map[string]any{"clientId": c, "currency": "EUR", "amount": "10", "receivedOn": "2027-02-12", "invoiceId": a})
	if p.Unallocated != "10.00" || len(p.Allocations) != 0 {
		t.Fatalf("paid invoice: %+v", p)
	}
}

func TestPaymentValidation(t *testing.T) {
	f := newPayFixture(t)
	c := f.client("Initech")
	other := f.client("Hooli")
	usd := f.invoice(c, "issued", "USD", "100.00")
	eur := f.invoice(c, "issued", "EUR", "100.00")
	draft := f.invoice(c, "draft", "USD", "100.00")
	void := f.invoice(c, "void", "USD", "100.00")
	theirs := f.invoice(other, "issued", "USD", "100.00")

	base := func(extra map[string]any) map[string]any {
		b := map[string]any{"clientId": c, "currency": "USD", "amount": "100.00", "receivedOn": "2027-03-01"}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	cases := []struct {
		name     string
		body     map[string]any
		contains string
	}{
		{"currency mismatch", base(map[string]any{"invoiceId": eur}), "is in EUR but the payment is in USD"},
		{"draft invoice", base(map[string]any{"invoiceId": draft}), "still a draft"},
		{"void invoice", base(map[string]any{"invoiceId": void}), "is void"},
		{"other client's invoice", base(map[string]any{"invoiceId": theirs}), "belongs to a different client"},
		{"over-allocation", base(map[string]any{"amount": "500", "allocations": []map[string]any{{"invoiceId": usd, "amount": "150.00"}}}), "has $100.00 left to pay"},
		{"allocations exceed payment", base(map[string]any{"amount": "50", "allocations": []map[string]any{{"invoiceId": usd, "amount": "60.00"}}}), "more than the payment of $50.00"},
		{"unknown currency", base(map[string]any{"currency": "XYZ"}), "not a supported currency"},
		{"too many decimals", base(map[string]any{"amount": "10.005"}), "at most 2 decimal places"},
		{"zero amount", base(map[string]any{"amount": "0"}), "more than zero"},
		{"unknown client", base(map[string]any{"clientId": uuid.New()}), "Client not found"},
		{"missing invoice", base(map[string]any{"invoiceId": uuid.New()}), "Invoice not found"},
		{"both forms", base(map[string]any{"invoiceId": usd, "allocations": []map[string]any{{"invoiceId": usd, "amount": "1"}}}), "not both"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectProblem(t, f.do(http.MethodPost, "/api/v1/payments", tc.body), 422, tc.contains)
		})
	}
	var n int
	f.exec(`SELECT count(*) FROM payments`, &n)
	if n != 0 || f.amountPaid(usd) != "0.00" {
		t.Fatalf("rejected requests left %d payments, paid %s", n, f.amountPaid(usd))
	}

	// Allocating an existing payment's credit follows the same rules.
	p := f.record(map[string]any{"clientId": c, "currency": "USD", "amount": "500", "receivedOn": "2027-03-02"})
	path := "/api/v1/payments/" + p.ID.String() + "/allocations"
	expectProblem(t, f.do(http.MethodPost, path, map[string]any{"invoiceId": eur}), 422, "is in EUR")
	expectProblem(t, f.do(http.MethodPost, path, map[string]any{"invoiceId": draft}), 422, "still a draft")
	expectProblem(t, f.do(http.MethodPost, path, map[string]any{"invoiceId": theirs}), 422, "different client")
	expectProblem(t, f.do(http.MethodPost, path, map[string]any{"invoiceId": usd, "amount": "101"}), 422, "$100.00 left to pay")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/payments/"+uuid.NewString()+"/allocations", map[string]any{"invoiceId": usd}), 404, "Payment not found")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/clients/"+other.String()+"/apply-credit", map[string]any{"invoiceId": usd}), 422, "different client")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/clients/"+c.String()+"/apply-credit", map[string]any{"invoiceId": usd, "amount": "600"}), 422, "$500.00 of credit available")
}

func TestApplyCreditFIFO(t *testing.T) {
	f := newPayFixture(t)
	c := f.client("Umbrella")
	// Three credit-only payments, recorded out of date order.
	p2 := f.record(map[string]any{"clientId": c, "currency": "GBP", "amount": "30", "receivedOn": "2027-01-10"})
	p1 := f.record(map[string]any{"clientId": c, "currency": "GBP", "amount": "20", "receivedOn": "2027-01-05"})
	p3 := f.record(map[string]any{"clientId": c, "currency": "GBP", "amount": "40", "receivedOn": "2027-01-20"})
	f.record(map[string]any{"clientId": c, "currency": "USD", "amount": "99", "receivedOn": "2027-01-01"}) // other currency, untouched
	inv := f.invoice(c, "issued", "GBP", "60.00")

	rec := f.do(http.MethodPost, "/api/v1/clients/"+c.String()+"/apply-credit", map[string]any{"invoiceId": inv})
	res := decode[payments.ApplyCreditResult](t, rec)
	if rec.Code != 200 || res.Applied != "60.00" || res.RemainingCredit != "30.00" || res.Balance != "0.00" || len(res.Allocations) != 3 {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	want := []struct {
		id     uuid.UUID
		amount string
	}{{p1.ID, "20.00"}, {p2.ID, "30.00"}, {p3.ID, "10.00"}}
	for i, w := range want {
		if res.Allocations[i].PaymentID != w.id || res.Allocations[i].Amount != w.amount {
			t.Fatalf("allocation %d: %+v, want %v", i, res.Allocations[i], w)
		}
	}
	if f.amountPaid(inv) != "60.00" {
		t.Fatalf("paid %s", f.amountPaid(inv))
	}
	credit := decode[payments.ClientCredit](t, f.do(http.MethodGet, "/api/v1/clients/"+c.String()+"/credit", nil))
	if len(credit.Credits) != 2 || credit.Credits[0].Currency != "GBP" || credit.Credits[0].Amount != "30.00" || credit.Credits[1].Amount != "99.00" {
		t.Fatalf("credit: %+v", credit)
	}

	// A smaller explicit amount draws from the oldest remaining credit.
	inv2 := f.invoice(c, "issued", "GBP", "100.00")
	res = decode[payments.ApplyCreditResult](t, f.do(http.MethodPost, "/api/v1/clients/"+c.String()+"/apply-credit", map[string]any{"invoiceId": inv2, "amount": "5"}))
	if res.Applied != "5.00" || res.Allocations[0].PaymentID != p3.ID || res.RemainingCredit != "25.00" {
		t.Fatalf("partial apply: %+v", res)
	}
}

func TestVoidPaymentAndRemoveAllocation(t *testing.T) {
	f := newPayFixture(t)
	c := f.client("Stark")
	a := f.invoice(c, "issued", "USD", "400.00")
	b := f.invoice(c, "issued", "USD", "400.00")
	p := f.record(map[string]any{"clientId": c, "currency": "USD", "amount": "500", "receivedOn": "2027-04-01", "allocations": []map[string]any{
		{"invoiceId": a, "amount": "400"}, {"invoiceId": b, "amount": "100"},
	}})
	other := f.record(map[string]any{"clientId": c, "currency": "USD", "amount": "50", "receivedOn": "2027-04-02", "invoiceId": b})
	if f.amountPaid(b) != "150.00" {
		t.Fatalf("b paid %s", f.amountPaid(b))
	}

	// Removing an allocation returns it to credit.
	var allocB uuid.UUID
	for _, al := range p.Allocations {
		if al.InvoiceID == b {
			allocB = al.ID
		}
	}
	rec := f.do(http.MethodDelete, "/api/v1/payments/"+p.ID.String()+"/allocations/"+allocB.String(), nil)
	got := decode[payments.PaymentDetail](t, rec)
	if rec.Code != 200 || got.Unallocated != "100.00" || len(got.Allocations) != 1 || f.amountPaid(b) != "50.00" {
		t.Fatalf("remove allocation: %d %s (b paid %s)", rec.Code, rec.Body, f.amountPaid(b))
	}
	expectProblem(t, f.do(http.MethodDelete, "/api/v1/payments/"+p.ID.String()+"/allocations/"+allocB.String(), nil), 404, "Allocation not found")

	// Amount can't change while allocated; method etc. can.
	rec = f.do(http.MethodPut, "/api/v1/payments/"+p.ID.String(), map[string]any{"receivedOn": "2027-04-03", "method": "Wise", "reference": "TX-9", "notes": "", "amount": "450"})
	expectProblem(t, rec, 409, "can't change")
	rec = f.do(http.MethodPut, "/api/v1/payments/"+p.ID.String(), map[string]any{"receivedOn": "2027-04-03", "method": "Wise", "reference": "TX-9", "notes": ""})
	got = decode[payments.PaymentDetail](t, rec)
	if rec.Code != 200 || got.Method != "Wise" || got.ReceivedOn != "2027-04-03" || got.Amount != "500.00" {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}

	// Voiding needs a reason, then releases every allocation.
	expectProblem(t, f.do(http.MethodPost, "/api/v1/payments/"+p.ID.String()+"/void", map[string]any{"reason": " "}), 422, "Say why")
	rec = f.do(http.MethodPost, "/api/v1/payments/"+p.ID.String()+"/void", map[string]any{"reason": "Bounced"})
	got = decode[payments.PaymentDetail](t, rec)
	if rec.Code != 200 || got.Status != "voided" || got.VoidReason != "Bounced" || got.Unallocated != "0.00" || !got.Allocations[0].Released {
		t.Fatalf("void: %d %s", rec.Code, rec.Body)
	}
	if f.amountPaid(a) != "0.00" || f.amountPaid(b) != "50.00" {
		t.Fatalf("after void: a %s b %s", f.amountPaid(a), f.amountPaid(b))
	}
	// A voided payment adds no credit and can't be changed.
	credit := decode[payments.ClientCredit](t, f.do(http.MethodGet, "/api/v1/clients/"+c.String()+"/credit", nil))
	if len(credit.Credits) != 0 {
		t.Fatalf("credit after void: %+v", credit)
	}
	expectProblem(t, f.do(http.MethodPost, "/api/v1/payments/"+p.ID.String()+"/void", map[string]any{"reason": "again"}), 409, "voided")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/payments/"+p.ID.String()+"/allocations", map[string]any{"invoiceId": a}), 409, "voided")

	// Voided payments are hidden from the list unless asked for.
	page := decode[payments.PaymentPage](t, f.do(http.MethodGet, "/api/v1/payments", nil))
	if len(page.Items) != 1 || page.Items[0].ID != other.ID {
		t.Fatalf("list: %+v", page)
	}
	page = decode[payments.PaymentPage](t, f.do(http.MethodGet, "/api/v1/payments?includeVoided=true", nil))
	if len(page.Items) != 2 {
		t.Fatalf("list with voided: %+v", page)
	}

	// A payment with nothing allocated can change amount and currency.
	free := f.record(map[string]any{"clientId": c, "currency": "USD", "amount": "10", "receivedOn": "2027-04-05"})
	rec = f.do(http.MethodPut, "/api/v1/payments/"+free.ID.String(), map[string]any{"receivedOn": "2027-04-05", "method": "", "reference": "", "notes": "", "amount": "1500", "currency": "JPY"})
	got = decode[payments.PaymentDetail](t, rec)
	if rec.Code != 200 || got.Amount != "1500" || got.Currency != "JPY" {
		t.Fatalf("change amount: %d %s", rec.Code, rec.Body)
	}
}

func TestPaymentListFiltersAndCursor(t *testing.T) {
	f := newPayFixture(t)
	c := f.client("Wayne")
	d := f.client("Kent")
	for i := 1; i <= 5; i++ {
		f.record(map[string]any{"clientId": c, "currency": "USD", "amount": "1", "receivedOn": fmt.Sprintf("2027-05-%02d", i)})
	}
	f.record(map[string]any{"clientId": d, "currency": "EUR", "amount": "1", "receivedOn": "2027-05-03"})

	var seen []string
	cursor := ""
	for range 10 {
		page := decode[payments.PaymentPage](t, f.do(http.MethodGet, "/api/v1/payments?limit=2&clientId="+c.String()+"&cursor="+cursor, nil))
		for _, p := range page.Items {
			seen = append(seen, p.ReceivedOn)
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if strings.Join(seen, ",") != "2027-05-05,2027-05-04,2027-05-03,2027-05-02,2027-05-01" {
		t.Fatalf("pages: %v", seen)
	}
	page := decode[payments.PaymentPage](t, f.do(http.MethodGet, "/api/v1/payments?currency=EUR", nil))
	if len(page.Items) != 1 || page.Items[0].ClientName != "Kent" {
		t.Fatalf("currency filter: %+v", page)
	}
	page = decode[payments.PaymentPage](t, f.do(http.MethodGet, "/api/v1/payments?from=2027-05-02&to=2027-05-03", nil))
	if len(page.Items) != 3 {
		t.Fatalf("date filter: %+v", page)
	}
	expectProblem(t, f.do(http.MethodGet, "/api/v1/payments?cursor=nope", nil), 422, "expired")

	open := f.invoice(c, "issued", "USD", "10.00")
	f.invoice(c, "draft", "USD", "10.00")
	rec := f.do(http.MethodGet, "/api/v1/payments/open-invoices?clientId="+c.String(), nil)
	list := decode[[]payments.OpenInvoice](t, rec)
	if rec.Code != 200 || len(list) != 1 || list[0].ID != open || list[0].Balance != "10.00" {
		t.Fatalf("open invoices: %d %s", rec.Code, rec.Body)
	}
}

func TestRecordPaymentIdempotency(t *testing.T) {
	f := newPayFixture(t)
	c := f.client("Tyrell")
	inv := f.invoice(c, "issued", "USD", "100.00")
	body := map[string]any{"clientId": c, "currency": "USD", "amount": "100", "receivedOn": "2027-06-01", "invoiceId": inv}
	h := http.Header{"Idempotency-Key": {"pay-1"}}

	first := f.send(http.MethodPost, "/api/v1/payments", body, f.cookie, h)
	second := f.send(http.MethodPost, "/api/v1/payments", body, f.cookie, h)
	if first.Code != 201 || second.Code != 201 || second.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay: %d %d %v", first.Code, second.Code, second.Header())
	}
	if decode[payments.PaymentDetail](t, first).ID != decode[payments.PaymentDetail](t, second).ID {
		t.Fatal("replay returned a different payment")
	}
	body["amount"] = "90"
	expectProblem(t, f.send(http.MethodPost, "/api/v1/payments", body, f.cookie, h), 422, "already used")

	// Concurrent retries with one key record one payment.
	body["amount"] = "1"
	body["invoiceId"] = nil
	h = http.Header{"Idempotency-Key": {"pay-2"}}
	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Go(func() { codes[i] = f.send(http.MethodPost, "/api/v1/payments", body, f.cookie, h).Code })
	}
	wg.Wait()
	for _, code := range codes {
		if code != 201 {
			t.Fatalf("concurrent codes: %v", codes)
		}
	}
	var n int
	f.exec(`SELECT count(*) FROM payments`, &n)
	if n != 2 || f.amountPaid(inv) != "100.00" {
		t.Fatalf("payments %d, paid %s", n, f.amountPaid(inv))
	}

	// A dry run saves nothing but shows what would happen.
	inv2 := f.invoice(c, "issued", "USD", "40.00")
	rec := f.do(http.MethodPost, "/api/v1/payments", map[string]any{"clientId": c, "currency": "USD", "amount": "55", "receivedOn": "2027-06-02", "invoiceId": inv2, "dryRun": true})
	dry := decode[payments.PaymentDetail](t, rec)
	if rec.Code != 201 || dry.Unallocated != "15.00" || dry.Allocated != "40.00" {
		t.Fatalf("dry run: %d %s", rec.Code, rec.Body)
	}
	f.exec(`SELECT count(*) FROM payments`, &n)
	if n != 2 || f.amountPaid(inv2) != "0.00" {
		t.Fatalf("dry run saved: payments %d paid %s", n, f.amountPaid(inv2))
	}
}

func TestConcurrentAllocationsNeverExceedTotal(t *testing.T) {
	f := newPayFixture(t)
	c := f.client("Cyberdyne")
	inv := f.invoice(c, "issued", "USD", "1000.00")
	var pays []uuid.UUID
	for range 10 {
		pays = append(pays, f.record(map[string]any{"clientId": c, "currency": "USD", "amount": "300", "receivedOn": "2027-07-01"}).ID)
	}

	var wg sync.WaitGroup
	codes := make([]int, len(pays))
	for i, id := range pays {
		wg.Go(func() {
			codes[i] = f.do(http.MethodPost, "/api/v1/payments/"+id.String()+"/allocations", map[string]any{"invoiceId": inv, "amount": "300"}).Code
		})
	}
	wg.Wait()
	ok := 0
	for _, code := range codes {
		switch code {
		case 201:
			ok++
		case 422:
		default:
			t.Fatalf("unexpected status in %v", codes)
		}
	}
	if ok != 3 || f.amountPaid(inv) != "900.00" {
		t.Fatalf("%d allocations succeeded, paid %s", ok, f.amountPaid(inv))
	}

	// Parallel "record and apply" requests also stop at the total.
	inv2 := f.invoice(c, "issued", "USD", "250.00")
	for range 10 {
		wg.Go(func() {
			f.do(http.MethodPost, "/api/v1/payments", map[string]any{"clientId": c, "currency": "USD", "amount": "100", "receivedOn": "2027-07-02", "invoiceId": inv2})
		})
	}
	// …and parallel credit applications on the first invoice.
	for range 5 {
		wg.Go(func() {
			f.do(http.MethodPost, "/api/v1/clients/"+c.String()+"/apply-credit", map[string]any{"invoiceId": inv})
		})
	}
	wg.Wait()
	if f.amountPaid(inv2) != "250.00" || f.amountPaid(inv) != "1000.00" {
		t.Fatalf("paid: inv %s inv2 %s", f.amountPaid(inv), f.amountPaid(inv2))
	}
	var sum decimal.Decimal
	f.exec(`SELECT coalesce(sum(amount), 0) FROM payment_allocations WHERE invoice_id = $1`, &sum, inv2)
	if sum.StringFixed(2) != "250.00" {
		t.Fatalf("allocations to inv2: %s", sum)
	}
}
