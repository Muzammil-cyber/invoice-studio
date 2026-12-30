package httpapi

import (
	"net/http"
	"testing"

	"invoice-studio/api/internal/recurring"
)

func TestExpectedIncomeAddsUpSchedules(t *testing.T) {
	f := newRecurringFixture(t) // today is 15 March 2027
	p := f.project(t, map[string]any{"endDate": "2027-05-31"})
	workPost[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices", map[string]any{
		"clientId": f.client, "projectId": p.ID, "frequency": "monthly", "startDate": "2027-03-01", "backfillPast": true,
		"lines": []any{invLine("Retainer", "1", "100")},
	}, http.StatusCreated)
	want := func(invoices int, amount string) {
		t.Helper()
		got := workGet[recurring.ExpectedIncome](t, f.ts, "/api/v1/recurring-invoices/expected")
		if got.From != "2027-03-15" || got.To != "2028-03-14" || len(got.Items) != 1 || got.Items[0].Invoices != invoices ||
			len(got.Totals) != 1 || got.Totals[0].Amount != amount {
			t.Fatalf("expected income: %+v", got)
		}
	}
	// March (past, asked for), April and May; then the project ends.
	want(3, "300.00")
	// One total in the reporting currency; a second currency needs a rate.
	converted := func() recurring.ExpectedIncome {
		return workGet[recurring.ExpectedIncome](t, f.ts, "/api/v1/recurring-invoices/expected?convert=true")
	}
	got := converted()
	if got.Total == nil || !got.Total.Complete || got.Total.Currency != got.Totals[0].Currency || got.Total.Amount != "300.00" {
		t.Fatalf("converted total: %+v of %+v", got.Total, got.Totals)
	}
	// Making March's draft moves it from "to come" to "waiting": same total.
	f.run(t)
	want(3, "300.00")
}
