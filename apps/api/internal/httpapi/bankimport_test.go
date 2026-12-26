package httpapi

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"invoice-studio/api/internal/finance"
	"invoice-studio/api/internal/work"
)

// statement posts a CSV statement (and optional mapping JSON) to an account's import endpoint.
func (f *finFixture) statement(accountID uuid.UUID, step, csv, mapping string) *httptest.ResponseRecorder {
	f.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", "statement.csv")
	if err != nil {
		f.t.Fatal(err)
	}
	_, _ = fw.Write([]byte(csv))
	if mapping != "" {
		_ = w.WriteField("mapping", mapping)
	}
	_ = w.Close()
	return f.send(http.MethodPost, "/api/v1/accounts/"+accountID.String()+"/statement-import/"+step, &buf, f.cookie, http.Header{"Content-Type": {w.FormDataContentType()}})
}

func (f *finFixture) commitStatement(accountID uuid.UUID, csv, mapping string) finance.BankImportResult {
	f.t.Helper()
	rec := f.statement(accountID, "commit", csv, mapping)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("commit: %d %s", rec.Code, rec.Body)
	}
	return decode[finance.BankImportResult](f.t, rec)
}

func (f *finFixture) transactions(accountID uuid.UUID, voided bool) []finance.FinanceTransaction {
	f.t.Helper()
	q := "?limit=200"
	if voided {
		q += "&includeVoided=true"
	}
	return decode[finance.FinanceTransactionPage](f.t, f.do(http.MethodGet, "/api/v1/accounts/"+accountID.String()+"/transactions"+q, nil)).Items
}

func (f *finFixture) auditCount(action string) int {
	f.t.Helper()
	var n int
	f.exec(`SELECT count(*) FROM audit_log WHERE action = $1`, &n, action)
	return n
}

const statementCSV = `Date,Details,Amount,Balance,Reference
05/01/2026,Coffee shop,-3.50,96.50,
05/01/2026,Coffee shop,-3.50,93.00,
06/01/2026,=HYPERLINK("http://example.com"),-10.00,83.00,R-77
07/01/2026,Client payment Acme,"1,000.00",1083.00,INV-001
not a date,Opening balance,,100.00,
`

func TestBankImportFlow(t *testing.T) {
	f := newFinFixture(t)
	a := f.account("Main bank", "bank", "USD", "100.00")

	// Preview: the mapping is suggested from the headers, formats from the cells.
	rec := f.statement(a.ID, "preview", statementCSV, "")
	if rec.Code != 200 {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	p := decode[finance.BankImportPreview](t, rec)
	m := p.Mapping
	if *m.Date != 0 || *m.Description != 1 || *m.Amount != 2 || *m.Balance != 3 || *m.Reference != 4 || m.DateFormat != "DD/MM/YYYY" || m.DecimalSeparator != "dot" || p.SavedMapping != nil {
		t.Fatalf("mapping %+v", m)
	}
	if p.Summary != (finance.BankImportSummary{Total: 5, Ok: 4, Invalid: 1}) || p.Currency != "USD" || len(p.SampleRows) != 5 {
		t.Fatalf("summary %+v", p.Summary)
	}
	if bal := f.balance(a.ID); bal != "100.00" {
		t.Fatalf("preview saved something: %s", bal)
	}
	// Choosing MM/DD/YYYY makes the dates read differently (5 Jan → 1 May).
	rec = f.statement(a.ID, "preview", statementCSV, `{"date":0,"description":1,"amount":2,"dateFormat":"MM/DD/YYYY"}`)
	p2 := decode[finance.BankImportPreview](t, rec)
	if p2.Rows[0].Date != "2026-05-01" {
		t.Fatalf("chosen format: %+v", p2.Rows[0])
	}
	// A broken mapping is reported, not imported.
	p3 := decode[finance.BankImportPreview](t, f.statement(a.ID, "preview", statementCSV, `{"date":0,"amount":2}`))
	if len(p3.MappingErrors) != 1 || p3.MappingErrors[0].Field != "description" {
		t.Fatalf("mapping errors %+v", p3.MappingErrors)
	}
	expectProblem(t, f.statement(a.ID, "commit", statementCSV, ""), http.StatusUnprocessableEntity, "body.mapping")
	expectProblem(t, f.statement(a.ID, "preview", statementCSV, `{"date":0,"bogus":1}`), http.StatusUnprocessableEntity, "not valid JSON")

	// Import: four rows (both coffees: identical rows in one file are both real).
	mapping := `{"date":0,"description":1,"amount":2,"balance":3,"reference":4,"dateFormat":"DD/MM/YYYY","decimalSeparator":"dot"}`
	res := f.commitStatement(a.ID, statementCSV, mapping)
	if res.Imported != 4 || res.Duplicates != 0 || res.Invalid != 1 || res.ImportID == nil || len(res.Skipped) != 1 {
		t.Fatalf("import %+v", res)
	}
	if bal := f.balance(a.ID); bal != "1083.00" {
		t.Fatalf("balance %s", bal)
	}
	txs := f.transactions(a.ID, false)
	if len(txs) != 4 || txs[0].Source != "import" || txs[0].Reference != "INV-001" || txs[0].StatementBalance != "1083.00" || txs[0].Kind != "deposit" || !txs[0].Editable {
		t.Fatalf("transactions %+v", txs[0])
	}
	// The raw row is kept exactly.
	detail := decode[finance.FinanceTransactionDetail](t, f.do(http.MethodGet, "/api/v1/transactions/"+txs[0].ID.String(), nil))
	if detail.RawRow == nil || detail.RawRow.Row != 4 || detail.RawRow.Values[2] != "1,000.00" || detail.RawRow.Headers[1] != "Details" {
		t.Fatalf("raw row %+v", detail.RawRow)
	}

	// Re-import: every row is a duplicate. The saved mapping is offered.
	p = decode[finance.BankImportPreview](t, f.statement(a.ID, "preview", statementCSV, ""))
	if p.SavedMapping == nil || p.Summary.Duplicates != 4 || p.Summary.Ok != 0 {
		t.Fatalf("re-preview %+v", p.Summary)
	}
	res = f.commitStatement(a.ID, statementCSV, mapping)
	if res.Imported != 0 || res.Duplicates != 4 || res.ImportID != nil {
		t.Fatalf("re-import %+v", res)
	}
	// A longer statement: only the new row is imported; one more coffee is new too.
	more := statementCSV + "05/01/2026,Coffee shop,-3.50,,\n08/01/2026,Hosting,-20.00,,\n"
	res = f.commitStatement(a.ID, more, mapping)
	if res.Imported != 2 || res.Duplicates != 4 {
		t.Fatalf("overlap import %+v", res)
	}
	hist := decode[BankImportHistory](t, f.do(http.MethodGet, "/api/v1/accounts/"+a.ID.String()+"/statement-imports", nil))
	if len(hist.Imports) != 2 || hist.Mapping == nil || hist.Mapping.DateFormat != "DD/MM/YYYY" {
		t.Fatalf("history %+v", hist)
	}

	// Export back: the formula is neutralised, numbers are left alone.
	rec = f.do(http.MethodGet, "/api/v1/accounts/"+a.ID.String()+"/export", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(rec.Header().Get("Content-Disposition"), "Main-bank-transactions.csv") {
		t.Fatalf("export: %d %v", rec.Code, rec.Header())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"'=HYPERLINK(""http://example.com"")"`) || !strings.Contains(body, ",-10.00,") || strings.Contains(body, ",=HYPERLINK") {
		t.Fatalf("export body:\n%s", body)
	}
	if f.auditCount("bank_import.committed") != 2 {
		t.Fatal("imports are audited")
	}
}

func TestBankImportFormatsAndLimits(t *testing.T) {
	f := newFinFixture(t)
	eur := f.account("EUR account", "bank", "EUR", "0")
	csv := "Buchungstag;Text;Soll;Haben\n31.01.2026;Miete;1.250,00;\n01.02.2026;Kunde;;3.000,50\n02.02.2026;Gebühr;0,005;\n"
	p := decode[finance.BankImportPreview](t, f.statement(eur.ID, "preview", csv, `{"date":0,"description":1,"debit":2,"credit":3}`))
	if p.Mapping.DateFormat != "DD.MM.YYYY" || p.Mapping.DecimalSeparator != "comma" || p.Delimiter != ";" {
		t.Fatalf("formats %+v", p.Mapping)
	}
	if p.Summary.Ok != 2 || p.Summary.Invalid != 1 || p.Rows[0].Amount != "-1250.00" || p.Rows[1].Amount != "3000.50" {
		t.Fatalf("rows %+v %+v", p.Summary, p.Rows)
	}
	if !strings.Contains(strings.Join(p.Rows[2].Problems, " "), "at most 2 decimal places") {
		t.Fatalf("precision problem %+v", p.Rows[2])
	}
	// Card statements show money out as positive: flip the sign.
	card := f.account("Card", "card", "USD", "0")
	res := f.commitStatement(card.ID, "Date,Merchant,Amount\n2026-03-01,Example Hosting,20.00\n2026-03-02,Refund,-5.00\n", `{"date":0,"description":1,"amount":2,"flipSign":true}`)
	if res.Imported != 2 || f.balance(card.ID) != "-15.00" {
		t.Fatalf("flip sign %+v %s", res, f.balance(card.ID))
	}

	big := "Date,Description,Amount\n" + strings.Repeat("2026-01-01,x,1\n", finance.MaxStatementRows+1)
	expectProblem(t, f.statement(eur.ID, "preview", big, ""), http.StatusUnprocessableEntity, "more than 20000 rows")
	huge := "Date,Description,Amount\n" + strings.Repeat("2026-01-01,"+strings.Repeat("x", 1000)+",1\n", 5300)
	rec := f.statement(eur.ID, "preview", huge, "")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("size limit: %d %s", rec.Code, rec.Body.String()[:min(200, rec.Body.Len())])
	}
	expectProblem(t, f.statement(eur.ID, "preview", "\xff\xfeD,A\n", ""), http.StatusUnprocessableEntity, "UTF-8")
	expectProblem(t, f.statement(uuid.New(), "preview", csv, ""), http.StatusNotFound, "Account not found")
	f.post("/api/v1/accounts/"+eur.ID.String()+"/archive", nil, 200)
	expectProblem(t, f.statement(eur.ID, "commit", csv, `{"date":0,"description":1,"debit":2,"credit":3}`), http.StatusConflict, "archived")
}

func TestBankImportConcurrentCommits(t *testing.T) {
	f := newFinFixture(t)
	a := f.account("Main bank", "bank", "USD", "0")
	var rows strings.Builder
	rows.WriteString("Date,Description,Amount\n")
	for i := range 50 {
		fmt.Fprintf(&rows, "2026-02-%02d,Item %d,-%d.00\n", i%28+1, i, i+1)
	}
	mapping := `{"date":0,"description":1,"amount":2}`
	var wg sync.WaitGroup
	results := make([]finance.BankImportResult, 4)
	for i := range results {
		wg.Go(func() {
			rec := f.statement(a.ID, "commit", rows.String(), mapping)
			if rec.Code != 200 {
				t.Errorf("commit %d: %d %s", i, rec.Code, rec.Body)
				return
			}
			results[i] = decode[finance.BankImportResult](t, rec)
		})
	}
	wg.Wait()
	imported, dups := 0, 0
	for _, r := range results {
		imported += r.Imported
		dups += r.Duplicates
	}
	if imported != 50 || dups != 150 || len(f.transactions(a.ID, false)) != 50 {
		t.Fatalf("concurrent imports: imported %d duplicates %d", imported, dups)
	}
}

func TestReconciliation(t *testing.T) {
	f := newFinFixture(t)
	eur := f.account("EUR wallet", "wallet", "EUR", "0")
	acme := f.client("Acme")
	inv := f.invoice(acme, "issued", "USD", "1000.00")
	p := f.record(map[string]any{"clientId": acme, "currency": "USD", "amount": "1000", "receivedOn": "2026-04-10", "invoiceId": inv, "reference": "INV-001"})
	f.rate("USD", "EUR", "0.92", "2026-04-10")
	// The book: €925 deposited, €10 fee → €915 net.
	st := decode[finance.FinanceSettlement](t, f.do(http.MethodPost, "/api/v1/payments/"+p.ID.String()+"/settlements",
		map[string]any{"accountId": eur.ID, "settledOn": "2026-04-12", "amountCredited": "915.00", "fee": "10.00"}))
	// A hand-entered withdrawal and an expense paid by card.
	rent := f.tx(eur.ID, "withdrawal", "-500.00", "2026-04-15")
	exp := decode[work.Expense](t, f.do(http.MethodPost, "/api/v1/expenses", map[string]any{"date": "2026-04-20", "amount": "42.00", "currency": "EUR", "vendor": "Example Hosting"}))

	// The statement: the payment arrives net of the fee two days later, rent, hosting, and bank interest.
	res := f.commitStatement(eur.ID, `Date,Description,Amount,Balance,Reference
2026-04-14,ACME CORP PAYMENT,915.00,915.00,INV-001
2026-04-15,Rent April,-500.00,415.00,
2026-04-21,EXAMPLE HOSTING,-42.00,373.00,
2026-04-30,Interest,0.25,373.25,
`, `{"date":0,"description":1,"amount":2,"balance":3,"reference":4}`)
	if res.Imported != 4 {
		t.Fatalf("import %+v", res)
	}
	// Until reconciled, the money counts twice: book 415.00 + 373.25.
	if bal := f.balance(eur.ID); bal != "788.25" {
		t.Fatalf("before reconciling %s", bal)
	}
	path := "/api/v1/accounts/" + eur.ID.String() + "/reconciliation?asOf=2026-04-30"
	ov := decode[finance.ReconOverview](t, f.do(http.MethodGet, path, nil))
	if ov.StatementBalanceSource != "statement" || ov.StatementBalance != "373.25" || ov.BookBalance != "788.25" || ov.Difference != "-415.00" || ov.Balanced || ov.ImportedToReview != 4 {
		t.Fatalf("overview %+v", ov)
	}
	find := func(ov finance.ReconOverview, desc string) finance.ReconItem {
		for _, it := range ov.Unreconciled {
			if it.Description == desc {
				return it
			}
		}
		t.Fatalf("no item %q in %+v", desc, ov.Unreconciled)
		return finance.ReconItem{}
	}
	pay := find(ov, "ACME CORP PAYMENT")
	if len(pay.Suggestions) == 0 {
		t.Fatalf("no suggestions for the payment")
	}
	sg := pay.Suggestions[0]
	if sg.TargetID != st.DepositTransactionID || sg.Kind != "settlement" || !sg.IncludesFees || sg.Amount != "915.00" || sg.Difference != "0.00" || sg.DaysApart != 2 || !sg.ReferenceMatch {
		t.Fatalf("payment suggestion %+v", sg)
	}
	host := find(ov, "EXAMPLE HOSTING")
	if len(host.Suggestions) != 1 || host.Suggestions[0].TargetType != "expense" || host.Suggestions[0].TargetID.String() != exp.ID {
		t.Fatalf("hosting suggestion %+v", host.Suggestions)
	}
	rentRow := find(ov, "Rent April")
	if len(rentRow.Suggestions) != 1 || rentRow.Suggestions[0].TargetID != rent.ID || rentRow.Suggestions[0].Score != 85 {
		t.Fatalf("rent suggestion %+v", rentRow.Suggestions)
	}
	if len(find(ov, "Interest").Suggestions) != 0 {
		t.Fatal("interest has nothing in the books")
	}
	// A suggestion is never applied on its own.
	if f.balance(eur.ID) != "788.25" {
		t.Fatal("suggestions must not change anything")
	}

	// Confirm the matches.
	match := func(imp uuid.UUID, typ string, target string, fees bool) finance.FinanceTransaction {
		t.Helper()
		rec := f.do(http.MethodPost, "/api/v1/reconciliation/match", map[string]any{"importedTransactionId": imp, "targetType": typ, "targetId": target, "includeFees": fees})
		if rec.Code != 200 {
			t.Fatalf("match: %d %s", rec.Code, rec.Body)
		}
		return decode[finance.FinanceTransaction](t, rec)
	}
	m := match(pay.ID, "transaction", st.DepositTransactionID.String(), true)
	if !m.Voided || m.MatchedTransactionID == nil || *m.MatchedTransactionID != st.DepositTransactionID {
		t.Fatalf("matched %+v", m)
	}
	expectProblem(t, f.do(http.MethodPost, "/api/v1/reconciliation/match", map[string]any{"importedTransactionId": rentRow.ID, "targetType": "transaction", "targetId": st.DepositTransactionID}),
		http.StatusConflict, "already reconciled")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/reconciliation/match", map[string]any{"importedTransactionId": rent.ID, "targetType": "transaction", "targetId": st.DepositTransactionID}),
		http.StatusUnprocessableEntity, "Only imported statement rows")
	match(rentRow.ID, "transaction", rent.ID.String(), false)
	match(host.ID, "expense", exp.ID, false)
	f.post("/api/v1/transactions/"+find(ov, "Interest").ID.String()+"/reconcile", nil, 200)

	ov = decode[finance.ReconOverview](t, f.do(http.MethodGet, path, nil))
	if ov.BookBalance != "373.25" || ov.Difference != "0.00" || !ov.Balanced || ov.UnreconciledCount != 0 || ov.ReconciledBalance != "373.25" {
		t.Fatalf("after reconciling %+v", ov)
	}
	// The deposit, its fee and the rent are reconciled; the expense is linked to the statement row.
	dep := decode[finance.FinanceTransactionDetail](t, f.do(http.MethodGet, "/api/v1/transactions/"+st.DepositTransactionID.String(), nil))
	if !dep.Reconciled || !dep.Fees[0].Reconciled || len(dep.MatchedBy) != 1 || dep.MatchedBy[0].ID != pay.ID {
		t.Fatalf("deposit %+v", dep)
	}
	e := decode[work.Expense](t, f.do(http.MethodGet, "/api/v1/expenses/"+exp.ID, nil))
	if e.Transaction == nil || e.Transaction.TransactionID != host.ID.String() || e.Transaction.Amount != "-42.00" || e.Transaction.AccountName != "EUR wallet" {
		t.Fatalf("expense link %+v", e.Transaction)
	}

	// Entered statement balance that disagrees.
	ov = decode[finance.ReconOverview](t, f.do(http.MethodGet, path+"&statementBalance=1,000.00", nil))
	if ov.StatementBalanceSource != "entered" || ov.Difference != "626.75" || ov.Balanced {
		t.Fatalf("entered balance %+v", ov)
	}

	// Undo the rent match from the record's side: the statement row counts again.
	f.post("/api/v1/transactions/"+rent.ID.String()+"/unreconcile", nil, 200)
	if f.balance(eur.ID) != "-126.75" {
		t.Fatalf("after undo %s", f.balance(eur.ID))
	}
	match(rentRow.ID, "transaction", rent.ID.String(), false)

	// Voiding the payment voids its settlement; the statement row it was matched
	// with is restored, since the bank did receive the money.
	f.post("/api/v1/payments/"+p.ID.String()+"/void", map[string]any{"reason": "Recorded on the wrong client"}, 200)
	if bal := f.balance(eur.ID); bal != "373.25" {
		t.Fatalf("after voiding the payment %s", bal)
	}
	restored := decode[finance.FinanceTransactionDetail](t, f.do(http.MethodGet, "/api/v1/transactions/"+pay.ID.String(), nil))
	if restored.Voided || restored.Reconciled || restored.MatchedTransactionID != nil {
		t.Fatalf("restored %+v", restored)
	}
	if f.auditCount("reconciliation.matched") != 4 || f.auditCount("reconciliation.unmatched") != 2 || f.auditCount("reconciliation.confirmed") != 1 {
		t.Fatalf("audit %d %d %d", f.auditCount("reconciliation.matched"), f.auditCount("reconciliation.unmatched"), f.auditCount("reconciliation.confirmed"))
	}
}

func TestExpenseTransactionLinks(t *testing.T) {
	f := newFinFixture(t)
	a := f.account("Card", "card", "USD", "0")
	out := f.tx(a.ID, "withdrawal", "-30.00", "2026-05-02")
	in := f.tx(a.ID, "deposit", "30.00", "2026-05-03")
	exp := decode[work.Expense](t, f.do(http.MethodPost, "/api/v1/expenses", map[string]any{"date": "2026-05-02", "amount": "25.00", "currency": "EUR", "vendor": "Example Books"}))
	link := "/api/v1/expenses/" + exp.ID + "/transaction"

	expectProblem(t, f.do(http.MethodPut, link, map[string]any{"transactionId": in.ID}), http.StatusUnprocessableEntity, "only money out")
	rec := f.do(http.MethodPut, link, map[string]any{"transactionId": out.ID})
	if rec.Code != 200 || decode[work.Expense](t, rec).Transaction.Currency != "USD" {
		t.Fatalf("link: %d %s", rec.Code, rec.Body)
	}
	// The expense keeps its own amount and currency (EUR 25 paid with USD 30).
	if e := decode[work.Expense](t, f.do(http.MethodGet, "/api/v1/expenses/"+exp.ID, nil)); e.Amount != "25.00" || e.Currency != "EUR" {
		t.Fatalf("expense %+v", e)
	}
	exp2 := decode[work.Expense](t, f.do(http.MethodPost, "/api/v1/expenses", map[string]any{"date": "2026-05-02", "amount": "30.00", "currency": "USD", "vendor": "Other"}))
	expectProblem(t, f.do(http.MethodPut, "/api/v1/expenses/"+exp2.ID+"/transaction", map[string]any{"transactionId": out.ID}), http.StatusConflict, "already paid another expense")

	// Make an expense from an unmatched outgoing transaction.
	fee := f.tx(a.ID, "withdrawal", "-12.34", "2026-05-04")
	rec = f.do(http.MethodPost, "/api/v1/transactions/"+fee.ID.String()+"/expense", map[string]any{"category": "Software", "vendor": "Example Tools"})
	if rec.Code != 201 {
		t.Fatalf("create from transaction: %d %s", rec.Code, rec.Body)
	}
	made := decode[work.Expense](t, rec)
	if made.Amount != "12.34" || made.Currency != "USD" || made.Date != "2026-05-04" || made.Transaction == nil || made.Transaction.TransactionID != fee.ID.String() {
		t.Fatalf("made %+v", made)
	}
	expectProblem(t, f.do(http.MethodPost, "/api/v1/transactions/"+fee.ID.String()+"/expense", map[string]any{}), http.StatusConflict, "already paid another expense")

	// Voiding the transaction unlinks the expense (the expense stays).
	f.post("/api/v1/transactions/"+out.ID.String()+"/void", map[string]any{"reason": "Duplicate"}, 200)
	if e := decode[work.Expense](t, f.do(http.MethodGet, "/api/v1/expenses/"+exp.ID, nil)); e.Transaction != nil {
		t.Fatalf("still linked %+v", e.Transaction)
	}
	expectProblem(t, f.do(http.MethodDelete, link, nil), http.StatusConflict, "isn't linked")
	rec = f.do(http.MethodDelete, "/api/v1/expenses/"+made.ID+"/transaction", nil)
	if rec.Code != 200 || decode[work.Expense](t, rec).Transaction != nil {
		t.Fatalf("unlink: %d %s", rec.Code, rec.Body)
	}
	if f.auditCount("expense.transaction_unlinked") != 2 || f.auditCount("expense.transaction_linked") != 1 {
		t.Fatal("links are audited")
	}
}

func TestVoidPaymentVoidsSettlements(t *testing.T) {
	f := newFinFixture(t)
	eur := f.account("EUR wallet", "wallet", "EUR", "0")
	usd := f.account("USD bank", "bank", "USD", "0")
	acme := f.client("Acme")
	inv := f.invoice(acme, "issued", "USD", "1000.00")
	p := f.record(map[string]any{"clientId": acme, "currency": "USD", "amount": "1000", "receivedOn": "2026-04-10", "invoiceId": inv})
	f.rate("USD", "EUR", "0.92", "2026-04-10")
	path := "/api/v1/payments/" + p.ID.String() + "/settlements"
	s1 := decode[finance.FinanceSettlement](t, f.do(http.MethodPost, path, map[string]any{"accountId": eur.ID, "settledOn": "2026-04-12", "amountCredited": "550.00", "fee": "4.00", "paymentAmount": "600"}))
	s2 := decode[finance.FinanceSettlement](t, f.do(http.MethodPost, path, map[string]any{"accountId": usd.ID, "settledOn": "2026-04-12", "amountCredited": "400.00"}))
	if s1.FxDifference != "2.00" || f.balance(eur.ID) != "550.00" || f.balance(usd.ID) != "400.00" {
		t.Fatalf("settlements %+v", s1)
	}
	ov := decode[finance.FinanceOverview](t, f.do(http.MethodGet, "/api/v1/finance/overview?from=2026-04-01&to=2026-04-30", nil))
	if len(ov.FxGainLoss.ByCurrency) != 1 {
		t.Fatalf("fx before %+v", ov.FxGainLoss)
	}

	f.post("/api/v1/payments/"+p.ID.String()+"/void", map[string]any{"reason": "Bounced"}, 200)
	list := decode[finance.FinancePaymentSettlements](t, f.do(http.MethodGet, path, nil))
	if len(list.Settlements) != 2 || !list.Settlements[0].Voided || !list.Settlements[1].Voided || list.Settled != "0.00" {
		t.Fatalf("settlements after void %+v", list)
	}
	if f.balance(eur.ID) != "0.00" || f.balance(usd.ID) != "0.00" {
		t.Fatalf("balances %s %s", f.balance(eur.ID), f.balance(usd.ID))
	}
	for _, id := range []uuid.UUID{s1.DepositTransactionID, *s1.FeeTransactionID, s2.DepositTransactionID} {
		tx := decode[finance.FinanceTransactionDetail](t, f.do(http.MethodGet, "/api/v1/transactions/"+id.String(), nil))
		if !tx.Voided || !strings.Contains(tx.VoidReason, "Bounced") {
			t.Fatalf("transaction not voided %+v", tx)
		}
	}
	var voidedDiffs int
	f.exec(`SELECT count(*) FROM fx_differences WHERE voided_at IS NOT NULL`, &voidedDiffs)
	ov = decode[finance.FinanceOverview](t, f.do(http.MethodGet, "/api/v1/finance/overview?from=2026-04-01&to=2026-04-30", nil))
	if voidedDiffs != 1 || len(ov.FxGainLoss.ByCurrency) != 0 || len(ov.Fees.ByCurrency) != 0 {
		t.Fatalf("fx after: voided %d %+v %+v", voidedDiffs, ov.FxGainLoss, ov.Fees)
	}
	var cause string
	f.exec(`SELECT data->>'cause' FROM audit_log WHERE action = 'payment.settlement_voided' AND entity_id = $1`, &cause, s1.ID)
	if cause != "payment.voided" || f.auditCount("payment.settlement_voided") != 2 {
		t.Fatalf("audit cause %q", cause)
	}
	var n int
	f.exec(`SELECT (data->>'voidedSettlements')::int FROM audit_log WHERE action = 'payment.voided' AND entity_id = $1`, &n, p.ID)
	if n != 2 {
		t.Fatalf("payment audit %d", n)
	}
}

// Two voids of the same payment at once: one wins, the settlement is voided once.
func TestVoidPaymentConcurrent(t *testing.T) {
	f := newFinFixture(t)
	usd := f.account("USD bank", "bank", "USD", "0")
	acme := f.client("Acme")
	p := f.record(map[string]any{"clientId": acme, "currency": "USD", "amount": "100", "receivedOn": "2026-04-10"})
	f.post("/api/v1/payments/"+p.ID.String()+"/settlements", map[string]any{"accountId": usd.ID, "settledOn": "2026-04-12", "amountCredited": "100.00"}, 201)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Go(func() {
			codes[i] = f.do(http.MethodPost, "/api/v1/payments/"+p.ID.String()+"/void", map[string]any{"reason": "Bounced"}).Code
		})
	}
	wg.Wait()
	if codes[0]+codes[1] != 200+409 || codes[0] == codes[1] {
		t.Fatalf("codes %v", codes)
	}
	if f.balance(usd.ID) != "0.00" || f.auditCount("payment.settlement_voided") != 1 {
		t.Fatalf("balance %s", f.balance(usd.ID))
	}
}
