package httpapi

import (
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"invoice-studio/api/internal/finance"
	"invoice-studio/api/internal/fx"
)

type finFixture struct{ *payFixture }

func newFinFixture(t *testing.T) *finFixture {
	t.Helper()
	return &finFixture{newPayFixture(t)}
}

func (f *finFixture) post(path string, body any, want int) *[]byte {
	f.t.Helper()
	rec := f.do(http.MethodPost, path, body)
	if rec.Code != want {
		f.t.Fatalf("POST %s: got %d %s", path, rec.Code, rec.Body)
	}
	b := rec.Body.Bytes()
	return &b
}

func (f *finFixture) account(name, kind, currency, opening string) finance.FinanceAccount {
	f.t.Helper()
	rec := f.do(http.MethodPost, "/api/v1/accounts", map[string]any{"name": name, "kind": kind, "currency": currency, "openingBalance": opening, "openingDate": "2026-01-01"})
	if rec.Code != http.StatusCreated {
		f.t.Fatalf("create account: %d %s", rec.Code, rec.Body)
	}
	return decode[finance.FinanceAccount](f.t, rec)
}

func (f *finFixture) balance(id uuid.UUID) string {
	f.t.Helper()
	return decode[finance.FinanceAccount](f.t, f.do(http.MethodGet, "/api/v1/accounts/"+id.String(), nil)).Balance
}

func (f *finFixture) tx(accountID uuid.UUID, kind, amount, on string) finance.FinanceTransaction {
	f.t.Helper()
	rec := f.do(http.MethodPost, "/api/v1/transactions", map[string]any{"accountId": accountID, "kind": kind, "amount": amount, "occurredOn": on})
	if rec.Code != http.StatusCreated {
		f.t.Fatalf("record transaction: %d %s", rec.Code, rec.Body)
	}
	return decode[finance.FinanceTransaction](f.t, rec)
}

func (f *finFixture) rate(base, quote, rate, date string) {
	f.t.Helper()
	f.post("/api/v1/fx/rates", map[string]any{"base": base, "quote": quote, "rate": rate, "date": date}, http.StatusCreated)
}

func TestFinanceAccounts(t *testing.T) {
	f := newFinFixture(t)
	a := f.account("Main account", "bank", "USD", "100.00")
	if a.Balance != "100.00" || a.OpeningBalance != "100.00" || a.TransactionCount != 0 {
		t.Fatalf("account %+v", a)
	}

	for _, c := range []struct {
		body     map[string]any
		location string
	}{
		{map[string]any{"name": " ", "kind": "bank", "currency": "USD", "openingDate": "2026-01-01"}, "body.name"},
		{map[string]any{"name": "X", "kind": "crypto", "currency": "USD", "openingDate": "2026-01-01"}, "body.kind"},
		{map[string]any{"name": "X", "kind": "bank", "currency": "XYZ", "openingDate": "2026-01-01"}, "body.currency"},
		{map[string]any{"name": "X", "kind": "bank", "currency": "JPY", "openingBalance": "1.5", "openingDate": "2026-01-01"}, "body.openingBalance"},
		{map[string]any{"name": "X", "kind": "bank", "currency": "USD", "openingDate": "01/01/2026"}, "body.openingDate"},
	} {
		rec := f.do(http.MethodPost, "/api/v1/accounts", c.body)
		expectProblem(t, rec, http.StatusUnprocessableEntity, c.location)
	}

	f.tx(a.ID, "deposit", "50.00", "2026-02-01")
	rec := f.do(http.MethodPut, "/api/v1/accounts/"+a.ID.String(), map[string]any{"name": "Main", "kind": "bank", "currency": "EUR", "openingDate": "2026-01-01", "openingBalance": "100"})
	expectProblem(t, rec, http.StatusUnprocessableEntity, "currency can't change")
	rec = f.do(http.MethodPut, "/api/v1/accounts/"+a.ID.String(), map[string]any{"name": "Main", "kind": "bank", "currency": "USD", "openingDate": "2026-03-01", "openingBalance": "100"})
	expectProblem(t, rec, http.StatusUnprocessableEntity, "first transaction is on 1 Feb 2026")
	rec = f.do(http.MethodPut, "/api/v1/accounts/"+a.ID.String(), map[string]any{"name": "Main", "kind": "bank", "currency": "USD", "openingDate": "2026-01-01", "openingBalance": "0"})
	if rec.Code != 200 || decode[finance.FinanceAccount](t, rec).Balance != "50.00" {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body)
	}

	f.post("/api/v1/accounts/"+a.ID.String()+"/archive", nil, 200)
	rec = f.do(http.MethodPost, "/api/v1/transactions", map[string]any{"accountId": a.ID, "kind": "deposit", "amount": "1", "occurredOn": "2026-02-02"})
	expectProblem(t, rec, http.StatusConflict, "archived")
	page := decode[finance.FinanceAccountPage](t, f.do(http.MethodGet, "/api/v1/accounts", nil))
	if len(page.Items) != 0 {
		t.Fatalf("archived accounts are hidden by default: %+v", page)
	}
	page = decode[finance.FinanceAccountPage](t, f.do(http.MethodGet, "/api/v1/accounts?includeArchived=true", nil))
	if len(page.Items) != 1 || !page.Items[0].Archived {
		t.Fatalf("include archived: %+v", page)
	}
	f.post("/api/v1/accounts/"+a.ID.String()+"/unarchive", nil, 200)
	expectProblem(t, f.do(http.MethodGet, "/api/v1/accounts/"+uuid.NewString(), nil), http.StatusNotFound, "Account not found")

	// Pagination by name.
	for i := range 3 {
		f.account(fmt.Sprintf("Wallet %d", i), "wallet", "EUR", "0")
	}
	p1 := decode[finance.FinanceAccountPage](t, f.do(http.MethodGet, "/api/v1/accounts?limit=2", nil))
	p2 := decode[finance.FinanceAccountPage](t, f.do(http.MethodGet, "/api/v1/accounts?limit=2&cursor="+p1.NextCursor, nil))
	if len(p1.Items) != 2 || p1.NextCursor == "" || len(p2.Items) != 2 || p2.NextCursor != "" || p2.Items[1].Name != "Wallet 2" {
		t.Fatalf("pages: %+v %+v", p1, p2)
	}
}

func TestFinanceTransactions(t *testing.T) {
	f := newFinFixture(t)
	a := f.account("Card", "card", "USD", "0")

	for _, c := range []struct {
		kind, amount, on, msg string
	}{
		{"deposit", "-5", "2026-02-01", "money in"},
		{"withdrawal", "5", "2026-02-01", "money out"},
		{"fee", "5", "2026-02-01", "money out"},
		{"adjustment", "0", "2026-02-01", "can't be zero"},
		{"deposit", "1.005", "2026-02-01", "at most 2 decimal places"},
		{"deposit", "10", "2025-12-31", "opens on 1 Jan 2026"},
		{"transfer", "10", "2026-02-01", "body.kind"},
	} {
		rec := f.do(http.MethodPost, "/api/v1/transactions", map[string]any{"accountId": a.ID, "kind": c.kind, "amount": c.amount, "occurredOn": c.on})
		expectProblem(t, rec, http.StatusUnprocessableEntity, c.msg)
	}

	dep := f.tx(a.ID, "deposit", "1000.00", "2026-02-01")
	f.tx(a.ID, "withdrawal", "-250.50", "2026-02-03")
	f.tx(a.ID, "adjustment", "-0.50", "2026-02-02")
	fee := decode[finance.FinanceTransaction](t, f.do(http.MethodPost, "/api/v1/transactions", map[string]any{
		"accountId": a.ID, "kind": "fee", "amount": "-4.00", "occurredOn": "2026-02-01", "relatedTransactionId": dep.ID,
	}))
	if fee.RelatedTransactionID == nil || *fee.RelatedTransactionID != dep.ID {
		t.Fatalf("fee link %+v", fee)
	}
	if got := f.balance(a.ID); got != "745.00" {
		t.Fatalf("balance %s", got)
	}

	// Running balances, newest first, across pages.
	page := decode[finance.FinanceTransactionPage](t, f.do(http.MethodGet, "/api/v1/accounts/"+a.ID.String()+"/transactions?limit=2", nil))
	page2 := decode[finance.FinanceTransactionPage](t, f.do(http.MethodGet, "/api/v1/accounts/"+a.ID.String()+"/transactions?limit=2&cursor="+page.NextCursor, nil))
	var after []string
	for _, it := range append(page.Items, page2.Items...) {
		after = append(after, it.Amount+"→"+it.BalanceAfter)
	}
	if fmt.Sprint(after) != "[-250.50→745.00 -0.50→995.50 -4.00→996.00 1000.00→1000.00]" {
		t.Fatalf("running balances %v", after)
	}

	// Edit and void (voiding a deposit voids its fee).
	rec := f.do(http.MethodPut, "/api/v1/transactions/"+dep.ID.String(), map[string]any{"occurredOn": "2026-02-01", "amount": "1100.00", "description": "Invoice paid"})
	if rec.Code != 200 || f.balance(a.ID) != "845.00" {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body)
	}
	f.post("/api/v1/transactions/"+dep.ID.String()+"/void", map[string]any{"reason": "Entered twice"}, 200)
	if got := f.balance(a.ID); got != "-251.00" {
		t.Fatalf("after void %s", got)
	}
	expectProblem(t, f.do(http.MethodPost, "/api/v1/transactions/"+dep.ID.String()+"/void", map[string]any{}), http.StatusConflict, "voided")
	detail := decode[finance.FinanceTransactionDetail](t, f.do(http.MethodGet, "/api/v1/transactions/"+dep.ID.String(), nil))
	if !detail.Voided || len(detail.Fees) != 1 || !detail.Fees[0].Voided {
		t.Fatalf("detail %+v", detail)
	}

	// Idempotency.
	body := map[string]any{"accountId": a.ID, "kind": "deposit", "amount": "10.00", "occurredOn": "2026-02-05"}
	h := http.Header{"Idempotency-Key": {"tx-1"}}
	r1 := f.send(http.MethodPost, "/api/v1/transactions", body, f.cookie, h)
	r2 := f.send(http.MethodPost, "/api/v1/transactions", body, f.cookie, h)
	if r1.Code != 201 || r2.Code != 201 || r2.Header().Get("Idempotent-Replayed") != "true" ||
		decode[finance.FinanceTransaction](t, r1).ID != decode[finance.FinanceTransaction](t, r2).ID {
		t.Fatalf("idempotency: %d %d %s", r1.Code, r2.Code, r2.Body)
	}
	body["amount"] = "11.00"
	expectProblem(t, f.send(http.MethodPost, "/api/v1/transactions", body, f.cookie, h), http.StatusUnprocessableEntity, "already used")
	if got := f.balance(a.ID); got != "-241.00" {
		t.Fatalf("after replay %s", got)
	}
}

func TestFinanceTransfersAndConversions(t *testing.T) {
	f := newFinFixture(t)
	usd := f.account("USD wallet", "wallet", "USD", "1000.00")
	usd2 := f.account("USD bank", "bank", "USD", "0")
	eur := f.account("EUR bank", "bank", "EUR", "0")
	jpy := f.account("JPY cash", "cash", "JPY", "0")

	tr := decode[finance.FinanceTransfer](t, f.do(http.MethodPost, "/api/v1/transfers", map[string]any{
		"fromAccountId": usd.ID, "toAccountId": usd2.ID, "amountOut": "200.00", "fee": "1.50", "occurredOn": "2026-03-01",
	}))
	if tr.AmountIn != "200.00" || len(tr.Transactions) != 3 || tr.Rate != "" {
		t.Fatalf("transfer %+v", tr)
	}
	if f.balance(usd.ID) != "798.50" || f.balance(usd2.ID) != "200.00" {
		t.Fatalf("balances %s %s", f.balance(usd.ID), f.balance(usd2.ID))
	}
	expectProblem(t, f.do(http.MethodPost, "/api/v1/transfers", map[string]any{"fromAccountId": usd.ID, "toAccountId": usd2.ID, "amountOut": "10", "amountIn": "9", "occurredOn": "2026-03-01"}),
		http.StatusUnprocessableEntity, "must equal the amount out")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/transfers", map[string]any{"fromAccountId": usd.ID, "toAccountId": eur.ID, "amountOut": "10", "occurredOn": "2026-03-01"}),
		http.StatusUnprocessableEntity, "Enter how much arrived in EUR")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/transfers", map[string]any{"fromAccountId": usd.ID, "toAccountId": usd.ID, "amountOut": "10", "occurredOn": "2026-03-01"}),
		http.StatusUnprocessableEntity, "two different accounts")

	// A transfer's transactions can only be voided with it.
	expectProblem(t, f.do(http.MethodPost, "/api/v1/transactions/"+tr.Transactions[0].ID.String()+"/void", map[string]any{}), http.StatusConflict, "Void the transfer instead")
	f.post("/api/v1/transfers/"+tr.ID.String()+"/void", map[string]any{"reason": "Wrong account"}, 200)
	if f.balance(usd.ID) != "1000.00" || f.balance(usd2.ID) != "0.00" {
		t.Fatal("voiding a transfer voids all its transactions")
	}

	// Conversion by rate: 400 USD at 0.9215 → 368.60 EUR, fee 2 USD.
	cv := decode[finance.FinanceConversion](t, f.do(http.MethodPost, "/api/v1/conversions", map[string]any{
		"fromAccountId": usd.ID, "toAccountId": eur.ID, "sourceAmount": "400.00", "rate": "0.9215", "fee": "2.00", "occurredOn": "2026-03-02",
	}))
	if cv.DestinationAmount != "368.60" || cv.Rate != "0.9215" || cv.Fee != "2.00" || len(cv.Transactions) != 3 {
		t.Fatalf("conversion %+v", cv)
	}
	if f.balance(usd.ID) != "598.00" || f.balance(eur.ID) != "368.60" {
		t.Fatalf("balances %s %s", f.balance(usd.ID), f.balance(eur.ID))
	}
	// By amount received into JPY (no decimals): the actual rate is derived.
	cv2 := decode[finance.FinanceConversion](t, f.do(http.MethodPost, "/api/v1/conversions", map[string]any{
		"fromAccountId": usd.ID, "toAccountId": jpy.ID, "sourceAmount": "100.00", "destinationAmount": "15523", "occurredOn": "2026-03-02",
	}))
	if cv2.Rate != "155.23" || f.balance(jpy.ID) != "15523" {
		t.Fatalf("conversion 2 %+v", cv2)
	}
	expectProblem(t, f.do(http.MethodPost, "/api/v1/conversions", map[string]any{"fromAccountId": usd.ID, "toAccountId": jpy.ID, "sourceAmount": "100", "destinationAmount": "155.5", "occurredOn": "2026-03-02"}),
		http.StatusUnprocessableEntity, "whole numbers")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/conversions", map[string]any{"fromAccountId": usd.ID, "toAccountId": eur.ID, "sourceAmount": "100", "destinationAmount": "90", "rate": "0.95", "occurredOn": "2026-03-02"}),
		http.StatusUnprocessableEntity, "would be")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/conversions", map[string]any{"fromAccountId": usd.ID, "toAccountId": usd2.ID, "sourceAmount": "100", "rate": "1", "occurredOn": "2026-03-02"}),
		http.StatusUnprocessableEntity, "Use a transfer")
	// Dry run saves nothing.
	dry := decode[finance.FinanceConversion](t, f.do(http.MethodPost, "/api/v1/conversions", map[string]any{
		"fromAccountId": usd.ID, "toAccountId": eur.ID, "sourceAmount": "10.00", "rate": "0.9", "occurredOn": "2026-03-02", "dryRun": true,
	}))
	if dry.DestinationAmount != "9.00" || f.balance(usd.ID) != "498.00" {
		t.Fatalf("dry run %+v balance %s", dry, f.balance(usd.ID))
	}
	f.post("/api/v1/conversions/"+cv.ID.String()+"/void", map[string]any{}, 200)
	if f.balance(usd.ID) != "900.00" || f.balance(eur.ID) != "0.00" {
		t.Fatal("voiding a conversion restores both accounts")
	}
}

func TestFinanceSettlement(t *testing.T) {
	f := newFinFixture(t)
	eur := f.account("EUR wallet", "wallet", "EUR", "0")
	usdAcct := f.account("USD bank", "bank", "USD", "0")
	acme := f.client("Acme")
	inv := f.invoice(acme, "issued", "USD", "1000.00")
	p := f.record(map[string]any{"clientId": acme, "currency": "USD", "amount": "1000", "receivedOn": "2026-04-10", "invoiceId": inv})
	path := "/api/v1/payments/" + p.ID.String() + "/settlements"

	// No market rate stored: refused, with a way forward. Never treated as 1.0.
	rec := f.do(http.MethodPost, path, map[string]any{"accountId": eur.ID, "settledOn": "2026-04-12", "amountCredited": "915.00", "fee": "10.00"})
	expectProblem(t, rec, http.StatusUnprocessableEntity, "body.marketRate")
	expectProblem(t, rec, http.StatusUnprocessableEntity, "Enter the market rate")

	// With a stored rate: gross 925, expected 920, gain 5; the fee is its own record.
	f.rate("USD", "EUR", "0.92", "2026-04-10")
	dry := decode[finance.FinanceSettlement](t, f.do(http.MethodPost, path, map[string]any{"accountId": eur.ID, "settledOn": "2026-04-12", "amountCredited": "915.00", "fee": "10.00", "dryRun": true}))
	if dry.FxDifference != "5.00" || f.balance(eur.ID) != "0.00" {
		t.Fatalf("dry run %+v", dry)
	}
	h := http.Header{"Idempotency-Key": {"settle-1"}}
	body := map[string]any{"accountId": eur.ID, "settledOn": "2026-04-12", "amountCredited": "915.00", "fee": "10.00", "paymentAmount": "600.00", "marketRate": "0.93"}
	rec = f.send(http.MethodPost, path, body, f.cookie, h)
	if rec.Code != 201 {
		t.Fatalf("settle: %d %s", rec.Code, rec.Body)
	}
	s := decode[finance.FinanceSettlement](t, rec)
	// 600 USD at the entered 0.93 = 558.00 expected; gross 925 → gain 367.
	if s.GrossAmount != "925.00" || s.ExpectedAmount != "558.00" || s.FxDifference != "367.00" || s.MarketRateSource != "manual" ||
		s.ActualRate != "1.541666666667" || s.FeeTransactionID == nil || s.PaymentAmount != "600.00" {
		t.Fatalf("settlement %+v", s)
	}
	if r := f.send(http.MethodPost, path, body, f.cookie, h); r.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay: %d %s", r.Code, r.Body)
	}
	if got := f.balance(eur.ID); got != "915.00" {
		t.Fatalf("balance %s", got)
	}
	// The entered market rate was also saved as a manual snapshot.
	rates := decode[fx.FxRatePage](t, f.do(http.MethodGet, "/api/v1/fx/rates?source=manual", nil))
	if len(rates.Items) != 2 || rates.Items[0].Rate != "0.93" {
		t.Fatalf("manual rates %+v", rates)
	}

	// Only 400 USD is left to settle.
	expectProblem(t, f.do(http.MethodPost, path, map[string]any{"accountId": eur.ID, "settledOn": "2026-04-12", "amountCredited": "500", "paymentAmount": "500"}),
		http.StatusUnprocessableEntity, "Only $400.00")
	// Same currency: credited + fee must equal the part settled.
	expectProblem(t, f.do(http.MethodPost, path, map[string]any{"accountId": usdAcct.ID, "settledOn": "2026-04-12", "amountCredited": "395.00"}),
		http.StatusUnprocessableEntity, "enter $5.00 as the fee")
	s2 := decode[finance.FinanceSettlement](t, f.do(http.MethodPost, path, map[string]any{"accountId": usdAcct.ID, "settledOn": "2026-04-12", "amountCredited": "395.00", "fee": "5.00"}))
	if s2.FxDifference != "0.00" || s2.ActualRate != "1" || f.balance(usdAcct.ID) != "395.00" {
		t.Fatalf("same currency %+v", s2)
	}
	expectProblem(t, f.do(http.MethodPost, path, map[string]any{"accountId": usdAcct.ID, "settledOn": "2026-04-12", "amountCredited": "1"}), http.StatusConflict, "already recorded")

	list := decode[finance.FinancePaymentSettlements](t, f.do(http.MethodGet, path, nil))
	if list.Settled != "1000.00" || list.Unsettled != "0.00" || len(list.Settlements) != 2 {
		t.Fatalf("list %+v", list)
	}
	unsettled := decode[[]finance.FinanceUnsettledPayment](t, f.do(http.MethodGet, "/api/v1/finance/unsettled-payments", nil))
	if len(unsettled) != 0 {
		t.Fatalf("unsettled %+v", unsettled)
	}

	// The deposit belongs to the settlement: void that instead.
	expectProblem(t, f.do(http.MethodPost, "/api/v1/transactions/"+s.DepositTransactionID.String()+"/void", map[string]any{}), http.StatusConflict, "settlement")
	detail := decode[finance.FinanceTransactionDetail](t, f.do(http.MethodGet, "/api/v1/transactions/"+s.DepositTransactionID.String(), nil))
	if detail.Settlement == nil || detail.Settlement.ID != s.ID || len(detail.Fees) != 1 {
		t.Fatalf("deposit detail %+v", detail)
	}
	f.post("/api/v1/settlements/"+s.ID.String()+"/void", map[string]any{"reason": "Wrong account"}, 200)
	if got := f.balance(eur.ID); got != "0.00" {
		t.Fatalf("after void %s", got)
	}
	unsettled = decode[[]finance.FinanceUnsettledPayment](t, f.do(http.MethodGet, "/api/v1/finance/unsettled-payments", nil))
	if len(unsettled) != 1 || unsettled[0].Unsettled != "600.00" {
		t.Fatalf("unsettled after void %+v", unsettled)
	}

	// Voided payments can't be settled.
	f.post("/api/v1/payments/"+p.ID.String()+"/void", map[string]any{"reason": "Bounced"}, 200)
	expectProblem(t, f.do(http.MethodPost, path, map[string]any{"accountId": eur.ID, "settledOn": "2026-04-12", "amountCredited": "1", "marketRate": "0.9"}), http.StatusConflict, "voided")
}

func TestFinanceConcurrency(t *testing.T) {
	f := newFinFixture(t)
	a := f.account("Busy", "bank", "USD", "0")
	other := f.account("Other", "bank", "USD", "0")

	// 20 deposits and 20 transfers out at once: the balance is exactly their sum.
	var wg sync.WaitGroup
	codes := make(chan int, 40)
	for i := range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			codes <- f.do(http.MethodPost, "/api/v1/transactions", map[string]any{"accountId": a.ID, "kind": "deposit", "amount": "10.01", "occurredOn": "2026-05-01"}).Code
		}()
		go func() {
			defer wg.Done()
			from, to := a.ID, other.ID
			if i%2 == 0 {
				from, to = other.ID, a.ID
			}
			codes <- f.do(http.MethodPost, "/api/v1/transfers", map[string]any{"fromAccountId": from, "toAccountId": to, "amountOut": "1.00", "occurredOn": "2026-05-01"}).Code
		}()
	}
	wg.Wait()
	close(codes)
	for c := range codes {
		if c != http.StatusCreated {
			t.Fatalf("status %d", c)
		}
	}
	if got := f.balance(a.ID); got != "200.20" {
		t.Fatalf("balance %s", got)
	}
	if got := f.balance(other.ID); got != "0.00" {
		t.Fatalf("other balance %s", got)
	}

	// Ten settlements of the whole payment at once: exactly one wins.
	acme := f.client("Acme")
	p := f.record(map[string]any{"clientId": acme, "currency": "USD", "amount": "500", "receivedOn": "2026-05-01"})
	results := make(chan int, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- f.do(http.MethodPost, "/api/v1/payments/"+p.ID.String()+"/settlements", map[string]any{"accountId": a.ID, "settledOn": "2026-05-02", "amountCredited": "500.00"}).Code
		}()
	}
	wg.Wait()
	close(results)
	won := 0
	for c := range results {
		switch c {
		case http.StatusCreated:
			won++
		case http.StatusConflict:
		default:
			t.Fatalf("unexpected status %d", c)
		}
	}
	if won != 1 || f.balance(a.ID) != "700.20" {
		t.Fatalf("won %d, balance %s", won, f.balance(a.ID))
	}
}

func TestFinanceOverview(t *testing.T) {
	f := newFinFixture(t)
	usd := f.account("USD wallet", "wallet", "USD", "1000.00")
	eur := f.account("EUR bank", "bank", "EUR", "500.00")
	jpy := f.account("JPY cash", "cash", "JPY", "10000")
	acme := f.client("Acme")
	globex := f.client("Globex")
	f.exec(`INSERT INTO invoices (business_profile_id, client_id, status, number, currency, issue_date, due_date, issued_at, total)
		VALUES ($1, $2, 'issued', 'A-1', 'USD', '2026-06-05', '2026-06-20', now(), 1000), ($1, $3, 'issued', 'A-2', 'EUR', '2026-06-10', '2099-01-01', now(), 300) RETURNING id`, nil, f.profileID, acme, globex)
	p := f.record(map[string]any{"clientId": acme, "currency": "USD", "amount": "400", "receivedOn": "2026-06-15"})
	f.post("/api/v1/payments/"+p.ID.String()+"/settlements", map[string]any{"accountId": eur.ID, "settledOn": "2026-06-16", "amountCredited": "360.00", "fee": "4.00", "marketRate": "0.9"}, http.StatusCreated)
	f.tx(usd.ID, "withdrawal", "-100.00", "2026-06-20")
	f.post("/api/v1/conversions", map[string]any{"fromAccountId": usd.ID, "toAccountId": jpy.ID, "sourceAmount": "100.00", "destinationAmount": "15000", "fee": "1.00", "occurredOn": "2026-06-21"}, http.StatusCreated)
	if err := f.do(http.MethodPut, "/api/v1/finance/settings", map[string]any{"reportingCurrency": "USD"}); err.Code != 200 {
		t.Fatalf("settings %d %s", err.Code, err.Body)
	}

	const q = "/api/v1/finance/overview?from=2026-06-01&to=2026-06-30"
	ov := decode[finance.FinanceOverview](t, f.do(http.MethodGet, q, nil))
	if ov.Basis != "none" || ov.Balances.Converted != nil || len(ov.RatesUsed) != 0 {
		t.Fatalf("no basis means nothing converted: %+v", ov)
	}
	got := map[string]string{}
	for _, a := range ov.Balances.ByCurrency {
		got[a.Currency] = a.Amount
		if a.Converted != "" || a.Share != "" {
			t.Fatalf("converted without a basis: %+v", a)
		}
	}
	// USD 1000 −100 −100 −1; EUR 500 +364 −4; JPY 10000 + 15000.
	if got["USD"] != "799.00" || got["EUR"] != "860.00" || got["JPY"] != "25000" {
		t.Fatalf("balances %v", got)
	}
	amounts := func(a finance.FinanceAmounts) string {
		s := ""
		for _, c := range a.ByCurrency {
			s += c.Currency + " " + c.Amount + ";"
		}
		return s
	}
	checks := map[string][2]string{
		"invoiced":    {amounts(ov.Invoiced), "EUR 300.00;USD 1000.00;"},
		"collected":   {amounts(ov.Collected), "USD 400.00;"},
		"outstanding": {amounts(ov.Outstanding), "EUR 300.00;USD 1000.00;"},
		"overdue":     {amounts(ov.Overdue), "USD 1000.00;"},
		"moneyIn":     {amounts(ov.MoneyIn), "EUR 364.00;"},
		"moneyOut":    {amounts(ov.MoneyOut), "EUR 4.00;USD 101.00;"},
		"fees":        {amounts(ov.Fees), "EUR 4.00;USD 1.00;"},
		"fxGainLoss":  {amounts(ov.FxGainLoss), "EUR 4.00;"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s: got %q, want %q", name, c[0], c[1])
		}
	}
	if len(ov.FeesBySource) != 2 || ov.FeesBySource[0].Key != "settlement" || ov.FeesBySource[1].Key != "conversion" {
		t.Fatalf("fees by source %+v", ov.FeesBySource)
	}
	if len(ov.RevenueByClient) != 2 || len(ov.MonthlyIncome) != 12 || ov.MonthlyIncome[11].Key != "2026-06" || amounts(ov.MonthlyIncome[11].Amounts) != "USD 400.00;" {
		t.Fatalf("groups %+v %+v", ov.RevenueByClient, ov.MonthlyIncome)
	}

	// Latest basis with a JPY rate missing: incomplete, JPY named.
	f.rate("USD", "EUR", "0.8", "2026-06-30")
	ov = decode[finance.FinanceOverview](t, f.do(http.MethodGet, q+"&basis=latest", nil))
	b := ov.Balances.Converted
	if b == nil || b.Complete || fmt.Sprint(b.MissingCurrencies) != "[JPY]" || b.Amount != "1874.00" {
		t.Fatalf("incomplete total %+v", b)
	}
	if len(ov.RatesUsed) != 1 || ov.RatesUsed[0].Method != "inverse" || ov.RatesUsed[0].Date != "2026-06-30" {
		t.Fatalf("rates used %+v", ov.RatesUsed)
	}

	// With every rate: complete, shares add up.
	f.rate("USD", "JPY", "125", "2026-06-29")
	ov = decode[finance.FinanceOverview](t, f.do(http.MethodGet, q+"&basis=latest", nil))
	b = ov.Balances.Converted
	if !b.Complete || b.Amount != "2074.00" {
		t.Fatalf("complete total %+v", b)
	}
	shares := map[string]string{}
	for _, a := range ov.Balances.ByCurrency {
		shares[a.Currency] = a.Share
	}
	if shares["USD"] != "38.5" || shares["EUR"] != "51.8" || shares["JPY"] != "9.6" {
		t.Fatalf("shares %v", shares)
	}

	// Transaction-date basis converts the FX gain at its own date's rate.
	f.rate("USD", "EUR", "0.5", "2026-06-16")
	ov = decode[finance.FinanceOverview](t, f.do(http.MethodGet, q+"&basis=transaction_date", nil))
	if ov.FxGainLoss.Converted == nil || ov.FxGainLoss.Converted.Amount != "8.00" {
		t.Fatalf("fx gain at transaction date %+v", ov.FxGainLoss)
	}
	if ov.Balances.Converted.Amount != "2074.00" {
		t.Fatalf("balances always use asOf: %+v", ov.Balances.Converted)
	}

	// An explicit report date moves balances and the latest basis back in time.
	ov = decode[finance.FinanceOverview](t, f.do(http.MethodGet, q+"&basis=latest&asOf=2026-06-16", nil))
	if ov.AsOf != "2026-06-16" || ov.Balances.Converted.Complete || fmt.Sprint(ov.Balances.Converted.MissingCurrencies) != "[JPY]" {
		t.Fatalf("asOf %+v", ov.Balances.Converted)
	}
	expectProblem(t, f.do(http.MethodGet, q+"&asOf=2999-01-01", nil), http.StatusUnprocessableEntity, "future")
	expectProblem(t, f.do(http.MethodGet, q+"&basis=nope", nil), http.StatusUnprocessableEntity, "basis")
	expectProblem(t, f.do(http.MethodGet, "/api/v1/finance/overview?from=2026-06-10&to=2026-06-01", nil), http.StatusUnprocessableEntity, "end date")
}

func TestFinanceRatesAPI(t *testing.T) {
	f := newFinFixture(t)
	st := decode[FinanceSettings](t, f.do(http.MethodGet, "/api/v1/finance/settings", nil))
	if st.ReportingCurrency != "USD" || !st.ReportingCurrencyIsDefault || st.Provider.Configured {
		t.Fatalf("settings %+v", st)
	}
	expectProblem(t, f.do(http.MethodPost, "/api/v1/fx/refresh", nil), http.StatusServiceUnavailable, "entered by hand")
	expectProblem(t, f.do(http.MethodGet, "/api/v1/fx/rate?base=USD&quote=EUR&date=2026-06-01", nil), http.StatusNotFound, "Enter one in Settings")
	expectProblem(t, f.do(http.MethodPost, "/api/v1/fx/rates", map[string]any{"base": "USD", "quote": "EUR", "rate": "-1", "date": "2026-06-01"}), http.StatusUnprocessableEntity, "body.rate")
	f.rate("USD", "EUR", "0.9", "2026-06-01")
	r := decode[fx.FxRateUsed](t, f.do(http.MethodGet, "/api/v1/fx/rate?base=EUR&quote=USD&date=2026-06-03", nil))
	if r.Rate != "1.111111111111" || r.Method != "inverse" || r.Date != "2026-06-01" {
		t.Fatalf("resolved %+v", r)
	}
	expectProblem(t, f.do(http.MethodPut, "/api/v1/finance/settings", map[string]any{"reportingCurrency": "ABC"}), http.StatusUnprocessableEntity, "body.reportingCurrency")
	expectProblem(t, f.anon(http.MethodGet, "/api/v1/accounts", nil), http.StatusUnauthorized, "")
}
