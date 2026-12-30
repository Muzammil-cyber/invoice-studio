package httpapi

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/recurring"
	"invoice-studio/api/internal/work"
)

func (f recurringFixture) project(t *testing.T, extra map[string]any) work.Project {
	t.Helper()
	body := map[string]any{"clientId": f.client, "name": "Retainer work", "hourlyRate": "50", "paymentTerms": 7}
	for k, v := range extra {
		body[k] = v
	}
	return workPost[work.Project](t, f.ts, "/api/v1/projects", body, http.StatusCreated)
}

func (f recurringFixture) logTime(t *testing.T, project, date, hours string) {
	t.Helper()
	workPost[map[string]any](t, f.ts, "/api/v1/work-logs", map[string]any{
		"projectId": project, "date": date, "quantity": hours, "unit": "hrs", "description": "Build",
	}, http.StatusCreated)
}

func TestProjectBillingPullsUnbilledTime(t *testing.T) {
	f := newRecurringFixture(t)
	p := f.project(t, nil)
	// Every 2 weeks from 1 March: runs on 1 and 15 March. Today is the 15th.
	sched := workPost[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices", map[string]any{
		"clientId": f.client, "projectId": p.ID, "billTime": true,
		"frequency": "weekly", "interval": 2, "startDate": "2027-03-01", "backfillPast": true,
	}, http.StatusCreated)
	if !sched.BillTime || sched.ProjectID == nil || *sched.ProjectID != p.ID || len(sched.Lines) != 0 || sched.PaymentTermsDays != 7 {
		t.Fatalf("schedule: %+v", sched)
	}

	// Nothing logged on or before 1 March, so only the run on the 15th bills.
	f.logTime(t, p.ID, "2027-03-05", "3")
	f.logTime(t, p.ID, "2027-03-12", "2")
	f.logTime(t, p.ID, "2027-03-20", "4")
	res := f.run(t)
	if res.Created != 1 || res.Failed != 0 {
		t.Fatalf("run: %+v", res)
	}
	inv := workGet[invoicing.Invoice](t, f.ts, "/api/v1/invoices/"+res.Invoices[0])
	if len(inv.Lines) != 1 || inv.Lines[0].Quantity != "5" || inv.Total != "250.00" ||
		*inv.IssueDate != "2027-03-15" || *inv.DueDate != "2027-03-22" {
		t.Fatalf("draft: %+v", inv)
	}

	// The next run takes only what is still unbilled.
	f.clock.set("2027-03-29")
	res = f.run(t)
	if res.Created != 1 {
		t.Fatalf("second run: %+v", res)
	}
	if next := workGet[invoicing.Invoice](t, f.ts, "/api/v1/invoices/"+res.Invoices[0]); next.Total != "200.00" {
		t.Fatalf("second draft total %s", next.Total)
	}

	// An empty period makes no draft and leaves no run behind.
	f.clock.set("2027-04-12")
	if res = f.run(t); res.Created != 0 || res.Failed != 0 {
		t.Fatalf("empty period: %+v", res)
	}
	got := workGet[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices/"+sched.ID)
	if got.RunsCreated != 2 || len(got.Runs) != 2 || *got.NextRunDate != "2027-04-26" {
		t.Fatalf("after empty period: %+v", got)
	}

	// One live billing schedule per project.
	f.expect(t, f.ts.do(http.MethodPost, "/api/v1/recurring-invoices", map[string]any{
		"clientId": f.client, "projectId": p.ID, "billTime": true, "frequency": "monthly",
	}), http.StatusConflict)
}

func TestProjectBillingFixedAmountAndPausedProject(t *testing.T) {
	f := newRecurringFixture(t)
	p := f.project(t, nil)
	// Every 5 days.
	sched := workPost[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices", map[string]any{
		"clientId": f.client, "projectId": p.ID, "frequency": "daily", "interval": 5, "startDate": "2027-03-15",
		"lines": []any{invLine("Retainer", "1", "900")},
	}, http.StatusCreated)
	res := f.run(t)
	if res.Created != 1 {
		t.Fatalf("run: %+v", res)
	}
	if inv := workGet[invoicing.Invoice](t, f.ts, "/api/v1/invoices/"+res.Invoices[0]); inv.Total != "900.00" || *inv.DueDate != "2027-03-22" {
		t.Fatalf("draft: %+v", inv)
	}

	rec := f.ts.do(http.MethodPut, "/api/v1/projects/"+p.ID, map[string]any{"clientId": f.client, "name": p.Name, "status": "paused"})
	f.expect(t, rec, http.StatusOK)
	f.clock.set("2027-04-01")
	if res = f.run(t); res.Created != 0 || res.Failed != 0 {
		t.Fatalf("paused project: %+v", res)
	}
	got := workGet[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices/"+sched.ID)
	if got.RunsCreated != 1 || *got.NextRunDate != "2027-04-04" {
		t.Fatalf("paused periods should pass: %+v", got)
	}
}

func (f recurringFixture) expect(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
}

// The project page lists what its billing schedule made, not only logged work.
func TestProjectShowsItsScheduledInvoices(t *testing.T) {
	f := newRecurringFixture(t)
	p := f.project(t, nil)
	workPost[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices", map[string]any{
		"clientId": f.client, "projectId": p.ID, "frequency": "monthly", "startDate": "2027-01-01", "backfillPast": true,
		"lines": []any{invLine("Retainer", "1", "100")},
	}, http.StatusCreated)
	if res := f.run(t); res.Created != 3 {
		t.Fatalf("run: %+v", res)
	}
	summary := workGet[work.ProjectSummary](t, f.ts, "/api/v1/projects/"+p.ID+"/summary")
	if len(summary.Invoices) != 3 || summary.Invoices[0].IssueDate == nil || *summary.Invoices[0].IssueDate != "2027-03-01" {
		t.Fatalf("project invoices: %+v", summary.Invoices)
	}
}

func TestProjectBillingStopsAtTheProjectsEnd(t *testing.T) {
	f := newRecurringFixture(t) // today is 15 March 2027
	ended := map[string]any{"startDate": "2027-01-01", "endDate": "2027-02-10"}
	fixed, hours := f.project(t, ended), f.project(t, map[string]any{"name": "Hourly", "startDate": "2027-01-01", "endDate": "2027-02-10"})
	create := func(project string, extra map[string]any) recurring.RecurringSchedule {
		body := map[string]any{"clientId": f.client, "projectId": project, "frequency": "monthly", "startDate": "2027-01-01", "backfillPast": true}
		maps.Copy(body, extra)
		return workPost[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices", body, http.StatusCreated)
	}
	a := create(fixed.ID, map[string]any{"lines": []any{invLine("Retainer", "1", "100")}})
	b := create(hours.ID, map[string]any{"billTime": true})
	// Within the project, then after its end: only the first is billed.
	f.logTime(t, hours.ID, "2027-02-05", "2")
	f.logTime(t, hours.ID, "2027-02-20", "7")

	res := f.run(t)
	// Fixed: January and February. Hours: the run of 1 March bills the 5th of February.
	if res.Created != 3 || res.Failed != 0 {
		t.Fatalf("run: %+v", res)
	}
	for _, id := range []string{a.ID, b.ID} {
		got := workGet[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices/"+id)
		if got.NextRunDate != nil || got.ProjectEndDate == nil || *got.ProjectEndDate != "2027-02-10" {
			t.Fatalf("still billing after the end: %+v", got)
		}
	}
	summary := workGet[work.ProjectSummary](t, f.ts, "/api/v1/projects/"+hours.ID+"/summary")
	if len(summary.Invoices) != 1 || summary.Invoices[0].Total != "100.00" {
		t.Fatalf("hours billed: %+v", summary.Invoices)
	}
}
