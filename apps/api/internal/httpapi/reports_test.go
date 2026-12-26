package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"invoice-studio/api/internal/finance"
)

func amounts(a finance.FinanceAmounts) string {
	var parts []string
	for _, c := range a.ByCurrency {
		parts = append(parts, c.Currency+" "+c.Amount)
	}
	if a.Converted != nil {
		s := "= " + a.Converted.Currency + " " + a.Converted.Amount
		if !a.Converted.Complete {
			s += " (missing " + strings.Join(a.Converted.MissingCurrencies, ",") + ")"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

// reportFixture: two clients, USD and EUR, two projects, an invoice billing both,
// a payment partly left as credit, expenses in both currencies and an FX settlement.
func reportFixture(t *testing.T) *finFixture {
	f := newFinFixture(t)
	acme, beta := f.client("Acme"), f.client("Beta")
	var web, app uuid.UUID
	f.exec(`INSERT INTO projects (client_id, name, currency) VALUES ($1, 'Website', 'USD') RETURNING id`, &web, acme)
	f.exec(`INSERT INTO projects (client_id, name, currency) VALUES ($1, 'App', 'USD') RETURNING id`, &app, acme)
	inv := func(client uuid.UUID, cur, total, issued, due string, projects ...uuid.UUID) uuid.UUID {
		id := f.invoice(client, "issued", cur, total)
		f.exec(`UPDATE invoices SET issue_date = $2::date, due_date = nullif($3, '')::date WHERE id = $1 RETURNING id`, nil, id, issued, due)
		for _, p := range projects {
			f.exec(`INSERT INTO work_logs (project_id, work_date, quantity, currency, invoice_id) VALUES ($1, $2::date, 1, $3, $4) RETURNING id`, nil, p, issued, cur, id)
		}
		return id
	}
	inv1 := inv(acme, "USD", "1000.00", "2026-11-01", "2026-11-15", web)
	inv2 := inv(beta, "EUR", "500.00", "2026-11-01", "2026-12-01")
	inv3 := inv(acme, "USD", "300.00", "2026-11-02", "2026-12-02", web, app)
	inv(beta, "EUR", "400.00", "2026-10-01", "2026-10-31")                                                                         // unpaid, 56 days overdue on 26 Dec
	inv(acme, "USD", "250.00", "2026-12-01", "")                                                                                   // unpaid, no due date
	inv(acme, "USD", "999.00", "2026-12-27", "2027-01-10")                                                                         // issued after the report date
	f.record(map[string]any{"clientId": acme, "currency": "USD", "amount": "1200", "receivedOn": "2026-11-15", "invoiceId": inv1}) // 200 left as credit
	pb := f.record(map[string]any{"clientId": beta, "currency": "EUR", "amount": "500", "receivedOn": "2026-12-05", "invoiceId": inv2})
	f.record(map[string]any{"clientId": acme, "currency": "USD", "amount": "300", "receivedOn": "2026-12-15", "invoiceId": inv3})
	f.post("/api/v1/expenses", map[string]any{"date": "2026-11-20", "amount": "100.00", "currency": "USD", "vendor": "Example Hosting", "clientId": acme, "projectId": web}, 201)
	f.post("/api/v1/expenses", map[string]any{"date": "2026-12-10", "amount": "50.00", "currency": "EUR", "vendor": "Example Books"}, 201)
	f.post("/api/v1/expenses", map[string]any{"date": "2026-10-10", "amount": "70.00", "currency": "EUR", "vendor": "Before the period"}, 201)
	f.rate("EUR", "USD", "1.10", "2026-12-05")
	f.rate("EUR", "USD", "1.20", "2026-12-10")
	f.rate("EUR", "USD", "1.25", "2026-12-20")
	// The EUR payment lands in a USD account: 560 credited + 5 fee vs 550 at market → 15 gain.
	usd := f.account("USD bank", "bank", "USD", "0")
	f.post("/api/v1/payments/"+pb.ID.String()+"/settlements", map[string]any{"accountId": usd.ID, "settledOn": "2026-12-06", "amountCredited": "560.00", "fee": "5.00"}, 201)
	return f
}

const reportPeriod = "from=2026-11-01&to=2026-12-26"

func TestReportsPerCurrencyAndBasis(t *testing.T) {
	f := reportFixture(t)
	r := decode[finance.ReportFinance](t, f.do(http.MethodGet, "/api/v1/reports?"+reportPeriod, nil))
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
	}
	// Per currency, never added together without a basis.
	check("income", amounts(r.Income), "EUR 500.00, USD 1500.00")
	check("expenses", amounts(r.Expenses), "EUR 50.00, USD 100.00")
	check("surplus", amounts(r.OperatingSurplus), "EUR 450.00, USD 1400.00")
	if r.IncomeCount != 3 || r.ExpenseCount != 2 || r.AsOf != "2026-12-26" || len(r.RatesUsed) != 0 {
		t.Fatalf("counts %d %d %s %v", r.IncomeCount, r.ExpenseCount, r.AsOf, r.RatesUsed)
	}
	if len(r.ByMonth) != 2 || r.ByMonth[0].Label != "Nov 2026" {
		t.Fatalf("months %+v", r.ByMonth)
	}
	check("Nov", amounts(r.ByMonth[0].Income)+" | "+amounts(r.ByMonth[0].Expenses), "USD 1200.00 | USD 100.00")
	check("Dec", amounts(r.ByMonth[1].Income)+" | "+amounts(r.ByMonth[1].Surplus), "EUR 500.00, USD 300.00 | EUR 450.00, USD 300.00")

	var clients []string
	for _, c := range r.ByClient {
		clients = append(clients, c.Label+": "+amounts(c.Income)+" / "+amounts(c.Expenses))
	}
	check("clients", strings.Join(clients, "; "), "Acme: USD 1500.00 / USD 100.00; Beta: EUR 500.00 / ; No client:  / EUR 50.00")

	var projects []string
	for _, p := range r.ByProject {
		projects = append(projects, p.Key[:min(len(p.Key), 9)]+" "+p.Label+": "+amounts(p.Income)+" / "+amounts(p.Expenses))
	}
	check("projects", strings.Join(projects[1:], "; "), "none No project: EUR 500.00 / EUR 50.00; several Several projects: USD 300.00 / ; unapplied Not applied to an invoice: USD 200.00 / ")
	check("website", r.ByProject[0].Label+": "+amounts(r.ByProject[0].Income)+" / "+amounts(r.ByProject[0].Surplus), "Website: USD 1000.00 / USD 900.00")

	check("fx", amounts(r.FxGainLoss), "USD 15.00")
	if len(r.FxDifferences) != 1 || r.FxDifferences[0].ClientName != "Beta" || r.FxDifferences[0].PaymentAmount != "500.00" || r.FxDifferences[0].MarketRate != "1.1" {
		t.Fatalf("fx differences %+v", r.FxDifferences)
	}
	check("fees", amounts(r.Fees), "USD 5.00")
	if len(r.FeesByType) != 1 || r.FeesByType[0].Key != "settlement" {
		t.Fatalf("fees by type %+v", r.FeesByType)
	}
	check("outstanding", amounts(r.Outstanding), "EUR 400.00, USD 250.00")
	var aging []string
	for _, b := range r.Aging {
		aging = append(aging, b.Key+" "+amounts(b.Amounts))
	}
	check("aging", strings.Join(aging, "; "), "current USD 250.00; 1-30 ; 31-60 EUR 400.00; 61-90 ; 90+ ")

	// Transaction-date basis: each EUR amount at the rate on its date.
	r = decode[finance.ReportFinance](t, f.do(http.MethodGet, "/api/v1/reports?"+reportPeriod+"&basis=transaction_date", nil))
	check("income td", amounts(r.Income), "EUR 500.00, USD 1500.00, = USD 2050.00")  // 500 × 1.10
	check("expenses td", amounts(r.Expenses), "EUR 50.00, USD 100.00, = USD 160.00") // 50 × 1.20
	check("surplus td", amounts(r.OperatingSurplus), "EUR 450.00, USD 1400.00, = USD 1890.00")
	if len(r.RatesUsed) != 3 { // 1.10 (5 Dec), 1.20 (10 Dec) and 1.25 for the outstanding balance on 26 Dec
		t.Fatalf("rates used %+v", r.RatesUsed)
	}
	// Latest basis: everything at the rate on the report date.
	r = decode[finance.ReportFinance](t, f.do(http.MethodGet, "/api/v1/reports?"+reportPeriod+"&basis=latest", nil))
	check("income latest", amounts(r.Income), "EUR 500.00, USD 1500.00, = USD 2125.00")
	check("surplus latest", amounts(r.OperatingSurplus), "EUR 450.00, USD 1400.00, = USD 1962.50")
	check("outstanding latest", amounts(r.Outstanding), "EUR 400.00, USD 250.00, = USD 750.00")
	if len(r.RatesUsed) != 1 || r.RatesUsed[0].Rate != "1.25" {
		t.Fatalf("rates used %+v", r.RatesUsed)
	}
	// A currency with no rate is left out of the converted total, and said so.
	f.post("/api/v1/expenses", map[string]any{"date": "2026-12-11", "amount": "1000", "currency": "JPY", "vendor": "Example Store"}, 201)
	r = decode[finance.ReportFinance](t, f.do(http.MethodGet, "/api/v1/reports?"+reportPeriod+"&basis=latest", nil))
	check("missing rate", amounts(r.Expenses), "EUR 50.00, JPY 1000, USD 100.00, = USD 162.50 (missing JPY)")

	expectProblem(t, f.do(http.MethodGet, "/api/v1/reports?from=2026-12-01&to=2026-11-01", nil), http.StatusUnprocessableEntity, "query.to")
}

func TestReportCSV(t *testing.T) {
	f := reportFixture(t)
	rec := f.do(http.MethodGet, "/api/v1/reports/csv?report=months&basis=transaction_date&"+reportPeriod, nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "report-months-2026-11-01-to-2026-12-26.csv") {
		t.Fatalf("csv: %d %v", rec.Code, rec.Header())
	}
	body := strings.TrimPrefix(rec.Body.String(), "\ufeff")
	for _, want := range []string{
		"Month,Currency,Income,Expenses,Operating surplus,Note\n",
		"Nov 2026,USD,1200.00,100.00,1100.00,\n",
		"Dec 2026,EUR,500.00,50.00,450.00,\n",
		"Dec 2026,USD,300.00,0.00,300.00,\n",
		"Dec 2026,Total in USD (rate on each date),850.00,60.00,790.00,\n",
		"Total,Total in USD (rate on each date),2050.00,160.00,1890.00,\n",
		"Rates used,Base,Quote,Rate,Date,Source,Method\n",
		",EUR,USD,1.1,2026-12-05,manual,",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("months CSV lacks %q:\n%s", want, body)
		}
	}
	// Without a basis: per currency only, no rates.
	body = f.do(http.MethodGet, "/api/v1/reports/csv?report=aging&"+reportPeriod, nil).Body.String()
	if !strings.Contains(body, "31–60 days overdue,EUR,400.00,") || strings.Contains(body, "Rates used") || strings.Contains(body, "Total in") {
		t.Fatalf("aging CSV:\n%s", body)
	}
	// Names from the database can't become formulas.
	f.exec(`UPDATE clients SET name = '=cmd|calc' WHERE name = 'Beta' RETURNING id`, nil)
	body = f.do(http.MethodGet, "/api/v1/reports/csv?report=clients&"+reportPeriod, nil).Body.String()
	if !strings.Contains(body, "'=cmd|calc,EUR,500.00") {
		t.Fatalf("clients CSV:\n%s", body)
	}
	for _, name := range []string{"projects", "fx", "fees"} {
		if rec := f.do(http.MethodGet, "/api/v1/reports/csv?report="+name+"&"+reportPeriod, nil); rec.Code != 200 {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	expectProblem(t, f.do(http.MethodGet, "/api/v1/reports/csv?report=bogus", nil), http.StatusUnprocessableEntity, "report")
}

func TestOverviewExpensesAndProjects(t *testing.T) {
	f := reportFixture(t)
	ov := decode[finance.FinanceOverview](t, f.do(http.MethodGet, "/api/v1/finance/overview?"+reportPeriod, nil))
	if got := amounts(ov.Expenses); got != "EUR 50.00, USD 100.00" || ov.ExpenseCount != 2 {
		t.Fatalf("expenses %q", got)
	}
	if got := amounts(ov.OperatingSurplus); got != "EUR 450.00, USD 1400.00" {
		t.Fatalf("surplus %q", got)
	}
	// Payments received is the same figure the reports call income.
	if got := amounts(ov.Collected); got != "EUR 500.00, USD 1500.00" {
		t.Fatalf("collected %q", got)
	}
	byKey := map[string]finance.FinanceGroupAmounts{}
	for _, g := range ov.RevenueByProject {
		byKey[g.Label] = g
	}
	if amounts(byKey["Website"].Amounts) != "USD 1000.00" || amounts(byKey["No project"].Amounts) != "EUR 500.00, USD 250.00" ||
		byKey["No project"].Count != 2 || amounts(byKey["Several projects"].Amounts) != "USD 300.00" {
		t.Fatalf("revenue by project %+v", ov.RevenueByProject)
	}
}
