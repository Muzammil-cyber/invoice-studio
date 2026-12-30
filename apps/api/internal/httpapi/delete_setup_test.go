package httpapi

import (
	"net/http"
	"testing"

	"invoice-studio/api/internal/recurring"
)

func TestDeletingProjectsAndClients(t *testing.T) {
	f := newRecurringFixture(t)
	setup := func(name string) string {
		p := f.project(t, map[string]any{"name": name})
		workPost[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices", map[string]any{
			"clientId": f.client, "projectId": p.ID, "frequency": "monthly", "startDate": "2027-04-01",
			"lines": []any{invLine("Retainer", "1", "100")},
		}, http.StatusCreated)
		workPost[map[string]any](t, f.ts, "/api/v1/contracts", map[string]any{
			"clientId": f.client, "projectId": p.ID, "title": name + " contract",
		}, http.StatusCreated)
		return p.ID
	}

	// A project with only setup goes, its schedule with it; the contract stays.
	gone := setup("Gone")
	f.expect(t, f.ts.do(http.MethodDelete, "/api/v1/projects/"+gone, nil), http.StatusNoContent)
	if n := f.count(t, `SELECT count(*) FROM recurring_schedules`); n != 0 {
		t.Fatalf("schedules left: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM contracts WHERE project_id IS NULL`); n != 1 {
		t.Fatalf("contracts kept: %d", n)
	}

	// Logged time keeps the project, and so the client.
	kept := setup("Kept")
	f.logTime(t, kept, "2027-03-05", "1")
	f.expect(t, f.ts.do(http.MethodDelete, "/api/v1/projects/"+kept, nil), http.StatusConflict)
	f.expect(t, f.ts.do(http.MethodDelete, "/api/v1/clients/"+f.client, nil), http.StatusConflict)

	// A client with no records goes with its projects, contracts and schedules.
	f.ts.exec(`DELETE FROM work_logs`)
	f.expect(t, f.ts.do(http.MethodDelete, "/api/v1/clients/"+f.client, nil), http.StatusNoContent)
	if n := f.count(t, `SELECT (SELECT count(*) FROM projects) + (SELECT count(*) FROM contracts) + (SELECT count(*) FROM recurring_schedules)`); n != 0 {
		t.Fatalf("left behind: %d", n)
	}
}
