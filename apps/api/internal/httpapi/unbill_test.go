package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/work"
)

func TestUnbillRemovesOrRecalculatesTheLine(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	web := f.project(t, "Website rebuild", "50")
	a := f.log(t, web.ID, workDate(-3), "2", nil)
	b := f.log(t, web.ID, workDate(-2), "1.5", nil)
	c := f.log(t, web.ID, workDate(-1), "1", map[string]any{"rate": "60"})

	res := workPost[work.WorkBillResult](t, ts, "/api/v1/work-logs/bill", map[string]any{"projectId": web.ID}, http.StatusCreated)
	inv := res.Invoice
	if len(inv.Lines) != 2 || !strings.HasPrefix(inv.Lines[0].Source, "work_group:") {
		t.Fatalf("lines: %+v", inv.Lines)
	}
	// The owner edits the grouped line's description and adds a line by hand;
	// the editor sends the sources back.
	edit := map[string]any{"clientId": f.client, "lines": []any{
		map[string]any{"description": "Website rebuild (phase 1)", "quantity": inv.Lines[0].Quantity, "unitPrice": "50", "unit": "hrs", "source": inv.Lines[0].Source},
		map[string]any{"description": inv.Lines[1].Description, "quantity": "1", "unitPrice": "60", "unit": "hrs", "source": inv.Lines[1].Source},
		invLine("Typed by hand", "1", "10"),
	}}
	if rec := ts.do(http.MethodPut, "/api/v1/invoices/"+inv.ID, edit); rec.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body)
	}

	// Unbilling one entry of the grouped line recalculates it (quantity and
	// summary), keeping the owner's description and price.
	r := workPost[work.WorkLogUnbillResult](t, ts, "/api/v1/work-logs/"+a.ID+"/unbill", nil, http.StatusOK)
	if r.Line != "updated" || r.WorkLog.Billed {
		t.Fatalf("unbill a: %+v", r)
	}
	got := workGet[invoicing.Invoice](t, ts, "/api/v1/invoices/"+inv.ID)
	if len(got.Lines) != 3 || got.Lines[0].Quantity != "1.5" || got.Lines[0].Description != "Website rebuild (phase 1)" ||
		!strings.HasPrefix(got.Lines[0].Details, "1 entry, ") || got.Total != "145.00" {
		t.Fatalf("after unbilling a: %+v total %s", got.Lines, got.Total)
	}
	// Unbilling the last entry of the group removes the line.
	if r := workPost[work.WorkLogUnbillResult](t, ts, "/api/v1/work-logs/"+b.ID+"/unbill", map[string]any{"removeLine": true}, http.StatusOK); r.Line != "removed" {
		t.Fatalf("unbill b: %+v", r)
	}
	// Opting out leaves the draft alone.
	if r := workPost[work.WorkLogUnbillResult](t, ts, "/api/v1/work-logs/"+c.ID+"/unbill", map[string]any{"removeLine": false}, http.StatusOK); r.Line != "kept" {
		t.Fatalf("unbill c: %+v", r)
	}
	got = workGet[invoicing.Invoice](t, ts, "/api/v1/invoices/"+inv.ID)
	if len(got.Lines) != 2 || got.Lines[0].Unit != "hrs" || got.Lines[1].Description != "Typed by hand" || got.Total != "70.00" {
		t.Fatalf("after unbilling b and c: %+v total %s", got.Lines, got.Total)
	}

	// Per-entry lines are removed with their entry.
	res2 := workPost[work.WorkBillResult](t, ts, "/api/v1/work-logs/bill", map[string]any{"projectId": web.ID, "groupBy": "entry"}, http.StatusCreated)
	if len(res2.Invoice.Lines) != 3 {
		t.Fatalf("per entry: %+v", res2.Invoice.Lines)
	}
	if r := workPost[work.WorkLogUnbillResult](t, ts, "/api/v1/work-logs/"+b.ID+"/unbill", nil, http.StatusOK); r.Line != "removed" {
		t.Fatalf("per-entry unbill: %+v", r)
	}
	got = workGet[invoicing.Invoice](t, ts, "/api/v1/invoices/"+res2.Invoice.ID)
	for _, l := range got.Lines {
		if l.Source == "work_log:"+b.ID {
			t.Fatalf("line still there: %+v", got.Lines)
		}
	}
	if len(got.Lines) != 2 {
		t.Fatalf("per-entry lines: %+v", got.Lines)
	}

	// Duplicating an invoice never copies sources.
	dup := workPost[invoicing.Invoice](t, ts, "/api/v1/invoices/"+res2.Invoice.ID+"/duplicate", nil, http.StatusCreated)
	for _, l := range dup.Lines {
		if l.Source != "" {
			t.Fatalf("duplicate kept a source: %+v", l)
		}
	}

	// Audit says what happened to the line.
	var n int
	if err := ts.d.DB.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action = 'work_log.unbilled' AND data->>'line' = 'updated'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit: %d %v", n, err)
	}
}

func TestUnbillExpenseRemovesLineAndCharge(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	p := f.project(t, "Website rebuild", "50")
	mk := func(amount, vendor string) work.Expense {
		return workPost[work.Expense](t, ts, "/api/v1/expenses", map[string]any{
			"date": workDate(-1), "amount": amount, "currency": "USD", "vendor": vendor, "projectId": p.ID, "billable": true,
		}, http.StatusCreated)
	}
	hosting, courier := mk("42.00", "Example Hosting"), mk("15.50", "Example Couriers")
	res := workPost[work.ExpenseBillResult](t, ts, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{hosting.ID}}, http.StatusOK)
	workPost[work.ExpenseBillResult](t, ts, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{courier.ID}, "invoiceId": res.Invoice.ID, "as": "charge"}, http.StatusOK)

	if r := workPost[work.ExpenseUnbillResult](t, ts, "/api/v1/expenses/"+courier.ID+"/unbill", nil, http.StatusOK); r.Line != "removed" || r.Expense.Billed {
		t.Fatalf("unbill courier: %+v", r)
	}
	if r := workPost[work.ExpenseUnbillResult](t, ts, "/api/v1/expenses/"+hosting.ID+"/unbill", nil, http.StatusOK); r.Line != "removed" {
		t.Fatalf("unbill hosting: %+v", r)
	}
	got := workGet[invoicing.Invoice](t, ts, "/api/v1/invoices/"+res.Invoice.ID)
	if len(got.Lines) != 0 || len(got.Charges) != 0 || got.Total != "0.00" || got.Status != "draft" {
		t.Fatalf("draft after unbilling everything: %+v", got)
	}
}

// Removing a billed line or charge in the invoice editor (a plain save of the
// draft) releases what it billed, so it can be billed again.
func TestRemovingABilledLineReleasesIt(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	p := f.project(t, "Website rebuild", "50")
	mk := func(vendor string) work.Expense {
		return workPost[work.Expense](t, ts, "/api/v1/expenses", map[string]any{
			"date": workDate(-1), "amount": "42.00", "currency": "USD", "vendor": vendor, "projectId": p.ID, "billable": true,
		}, http.StatusCreated)
	}
	asLine, asCharge := mk("Example Hosting"), mk("Example Couriers")
	entry := f.log(t, p.ID, workDate(-3), "2", nil)
	f.log(t, p.ID, workDate(-2), "1", nil)
	id := workPost[work.WorkBillResult](t, ts, "/api/v1/work-logs/bill", map[string]any{"projectId": p.ID}, http.StatusCreated).Invoice.ID
	workPost[work.ExpenseBillResult](t, ts, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{asLine.ID}, "invoiceId": id}, http.StatusOK)
	workPost[work.ExpenseBillResult](t, ts, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{asCharge.ID}, "invoiceId": id, "as": "charge"}, http.StatusOK)

	billed := func() int {
		var n int
		if err := ts.d.DB.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM expenses WHERE invoice_id IS NOT NULL) +
			(SELECT count(*) FROM work_logs WHERE invoice_id IS NOT NULL)`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	save := func(lines []any, charges []any) {
		t.Helper()
		body := map[string]any{"clientId": f.client, "lines": lines, "charges": charges}
		if rec := ts.do(http.MethodPut, "/api/v1/invoices/"+id, body); rec.Code != http.StatusOK {
			t.Fatalf("save: %d %s", rec.Code, rec.Body)
		}
	}
	inv := workGet[invoicing.Invoice](t, ts, "/api/v1/invoices/"+id)
	if len(inv.Lines) != 2 || len(inv.Charges) != 1 || billed() != 4 {
		t.Fatalf("set up: %+v, billed %d", inv, billed())
	}
	line := func(l invoicing.InvoiceLine) map[string]any {
		return map[string]any{"description": l.Description, "quantity": l.Quantity, "unitPrice": l.UnitPrice, "unit": l.Unit, "source": l.Source}
	}
	work1, expense := line(inv.Lines[0]), line(inv.Lines[1])
	charge := []any{map[string]any{"name": inv.Charges[0].Name, "amount": inv.Charges[0].Amount, "source": inv.Charges[0].Source}}

	// Saving with everything still there changes nothing.
	save([]any{expense, work1}, charge)
	if billed() != 4 {
		t.Fatalf("unchanged save released something: %d", billed())
	}
	// Removing the expense's line releases only that expense.
	save([]any{work1}, charge)
	if got := workGet[work.Expense](t, ts, "/api/v1/expenses/"+asLine.ID); got.Billed || billed() != 3 {
		t.Fatalf("after removing the line: billed=%v, total %d", got.Billed, billed())
	}
	// Removing the grouped time line releases both entries; removing the charge, its expense.
	save([]any{invLine("Typed by hand", "1", "10")}, nil)
	if billed() != 0 {
		t.Fatalf("after removing everything: %d still billed (entry %s)", billed(), entry.ID)
	}
	// Released items can be billed again.
	workPost[work.ExpenseBillResult](t, ts, "/api/v1/expenses/bill", map[string]any{"expenseIds": []string{asLine.ID}, "invoiceId": id}, http.StatusOK)
}

func TestEstimateNumberingPerProfile(t *testing.T) {
	f := newWorkFixture(t)
	ts := f.ts
	year := invToday().Year()

	// Existing profiles keep the numbering used so far.
	p := workGet[business.BusinessProfile](t, ts, "/api/v1/business-profiles/"+f.profile)
	if p.EstimatePrefix != "EST" || p.EstimateNumberFormat != business.DefaultNumberFormat || p.EstimateNumberExample != fmt.Sprintf("EST-%d-001", year) || p.Locale != "en" {
		t.Fatalf("defaults: %+v", p)
	}
	first := workPost[work.Estimate](t, ts, "/api/v1/estimates", estimateBody(f.client), http.StatusCreated)
	if first.Number != fmt.Sprintf("EST-%d-001", year) {
		t.Fatalf("first: %s", first.Number)
	}

	// Change the estimate numbering in Settings.
	body := profileBody("Example Studio")
	body["estimatePrefix"] = "Q"
	body["estimateNumberFormat"] = "{prefix}{seq:4}"
	body["locale"] = "fr"
	rec := ts.do(http.MethodPut, "/api/v1/business-profiles/"+f.profile, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if p := decode[business.BusinessProfile](t, rec); p.EstimateNumberExample != "Q0001" || p.Locale != "fr" {
		t.Fatalf("after update: %+v", p)
	}
	type numberExample struct {
		Valid   bool   `json:"valid"`
		Example string `json:"example"`
	}
	ex := workGet[numberExample](t, ts, "/api/v1/business-profiles/number-example?kind=estimate&format=%7Bprefix%7D%7Bseq:4%7D&prefix=Q&profileId="+f.profile)
	if !ex.Valid || ex.Example != "Q0001" {
		t.Fatalf("estimate number example: %+v", ex)
	}

	// Concurrent creations get unique, gap-free numbers.
	const n = 10
	numbers := make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			rec := ts.do(http.MethodPost, "/api/v1/estimates", estimateBody(f.client))
			if rec.Code != http.StatusCreated {
				t.Errorf("create: %d %s", rec.Code, rec.Body)
				return
			}
			numbers[i] = decode[work.Estimate](t, rec).Number
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, num := range numbers {
		seen[num] = true
	}
	for i := 1; i <= n; i++ {
		if !seen[fmt.Sprintf("Q%04d", i)] {
			t.Fatalf("numbers not gap-free: %v", numbers)
		}
	}

	// Invalid formats are refused with the field named.
	body["estimateNumberFormat"] = "{prefix}-{year}"
	body["locale"] = "xx"
	rec = ts.do(http.MethodPut, "/api/v1/business-profiles/"+f.profile, body)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "estimateNumberFormat") || !strings.Contains(rec.Body.String(), "locale") {
		t.Fatalf("validation: %d %s", rec.Code, rec.Body)
	}
}
