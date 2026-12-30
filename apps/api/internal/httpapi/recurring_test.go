package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/recurring"
)

// clock is a settable time source for the recurring service.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

func (c *clock) set(s string) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	c.mu.Lock()
	c.t = t.Add(10 * time.Hour)
	c.mu.Unlock()
}

type recurringFixture struct {
	workFixture
	svc   *recurring.Service
	clock *clock
}

func newRecurringFixture(t *testing.T) recurringFixture {
	t.Helper()
	c := &clock{}
	c.set("2027-03-15")
	var svc *recurring.Service
	ts := newTestServer(t, func(d *Deps) {
		svc = recurring.New(d.DB, invoicing.New(d.DB, d.Storage, d.Renderer), nil)
		svc.Now = c.now
		d.Recurring = svc
	})
	profile := invSeedProfile(t, ts, invProfileSeed{isDefault: true})
	client := invSeedClient(t, ts, "Example Client", invPtr("USD"), nil)
	return recurringFixture{workFixture: workFixture{ts: ts, profile: profile, client: client}, svc: svc, clock: c}
}

func (f recurringFixture) run(t *testing.T) recurring.RecurringRunResult {
	t.Helper()
	return workPost[recurring.RecurringRunResult](t, f.ts, "/api/v1/recurring-invoices/run", nil, http.StatusOK)
}

func (f recurringFixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.ts.d.DB.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRecurringFromInvoiceCatchesUpOnceAndNeverIssues(t *testing.T) {
	f := newRecurringFixture(t)
	ts := f.ts
	src := invCreate(t, ts, map[string]any{
		"clientId": f.client, "issueDate": "2027-01-10", "dueDate": "2027-01-24",
		"lines": []any{
			invLine("Retainer {month} {year}", "1", "1500.1250"),
			map[string]any{"description": "Support hours", "details": "{period_start} – {period_end}", "quantity": "2.5", "unit": "hrs", "unitPrice": "80"},
		},
		"taxes":    []any{map[string]any{"name": "Sales tax", "rate": "7.25"}},
		"discount": map[string]any{"kind": "percent", "value": "5"},
		"charges":  []any{map[string]any{"name": "Hosting", "amount": "12.00"}},
	})

	sched := workPost[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices/from-invoice", map[string]any{
		"invoiceId": src.ID, "frequency": "monthly", "dayOfMonth": 1, "startDate": "2027-01-01", "backfillPast": true,
	}, http.StatusCreated)
	if sched.Status != "active" || sched.NextRunDate == nil || *sched.NextRunDate != "2027-01-01" || sched.PaymentTermsDays != 14 ||
		sched.Total != src.Total || len(sched.Lines) != 2 || sched.Lines[0].UnitPrice != "1500.125" || sched.Description != "Monthly on day 1" {
		t.Fatalf("schedule: %+v (source total %s)", sched, src.Total)
	}
	if sched.NextLinePreview[0] != "Retainer January 2027" {
		t.Fatalf("preview: %v", sched.NextLinePreview)
	}

	// The server was "off" since January: one run catches up on every missed
	// month, each exactly once.
	res := f.run(t)
	if res.Created != 3 || res.Failed != 0 {
		t.Fatalf("run: %+v", res)
	}
	if again := f.run(t); again.Created != 0 {
		t.Fatalf("second run created %d", again.Created)
	}
	got := workGet[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices/"+sched.ID)
	if got.RunsCreated != 3 || got.NextRunDate == nil || *got.NextRunDate != "2027-04-01" || len(got.Runs) != 3 {
		t.Fatalf("after catch-up: %+v", got)
	}

	months := map[string]string{"2027-01-01": "January", "2027-02-01": "February", "2027-03-01": "March"}
	for _, id := range res.Invoices {
		inv := workGet[invoicing.Invoice](t, ts, "/api/v1/invoices/"+id)
		if inv.Status != "draft" || inv.Number != nil {
			t.Fatalf("a recurring run must only create drafts: %+v", inv)
		}
		month := months[*inv.IssueDate]
		if month == "" || inv.Lines[0].Description != "Retainer "+month+" 2027" {
			t.Fatalf("draft dated %v: line %q", inv.IssueDate, inv.Lines[0].Description)
		}
		if inv.Lines[0].UnitPrice != "1500.125" || inv.Lines[1].UnitPrice != src.Lines[1].UnitPrice || inv.Total != src.Total ||
			inv.Currency != "USD" || inv.Discount == nil || inv.Discount.Value != "5" || len(inv.Taxes) != 1 || len(inv.Charges) != 1 {
			t.Fatalf("draft content differs from the source: %+v", inv)
		}
		if !strings.HasPrefix(inv.Lines[1].Details, "1 "+month+" 2027 – ") {
			t.Fatalf("period placeholders: %q", inv.Lines[1].Details)
		}
		due, _ := time.Parse("2006-01-02", *inv.DueDate)
		issue, _ := time.Parse("2006-01-02", *inv.IssueDate)
		if due.Sub(issue) != 14*24*time.Hour {
			t.Fatalf("terms not copied: %s → %s", *inv.IssueDate, *inv.DueDate)
		}
	}

	// Drafts ready to review lists them, newest first.
	review := workGet[[]recurring.RecurringDraft](t, ts, "/api/v1/recurring-invoices/drafts")
	if len(review) != 3 || review[0].RunDate != "2027-03-01" || review[0].ScheduleID != sched.ID || review[0].ClientName != "Example Client" {
		t.Fatalf("drafts to review: %+v", review)
	}

	// Changing the schedule never edits drafts it already created.
	body := map[string]any{
		"clientId": f.client, "frequency": "monthly", "dayOfMonth": 1, "startDate": "2027-01-01", "backfillPast": true,
		"lines": []any{invLine("New retainer {month}", "1", "9999")},
	}
	if rec := ts.do(http.MethodPut, "/api/v1/recurring-invoices/"+sched.ID, body); rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	for _, id := range res.Invoices {
		if inv := workGet[invoicing.Invoice](t, ts, "/api/v1/invoices/"+id); inv.Lines[0].UnitPrice != "1500.125" {
			t.Fatalf("updating the schedule changed a draft: %+v", inv.Lines)
		}
	}

	// Issuing one draft takes it off the review list; deleting another doesn't
	// bring its period back.
	invIssue(t, ts, res.Invoices[0], nil)
	if rec := ts.do(http.MethodDelete, "/api/v1/invoices/"+res.Invoices[1], nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete draft: %d", rec.Code)
	}
	if review := workGet[[]recurring.RecurringDraft](t, ts, "/api/v1/recurring-invoices/drafts"); len(review) != 1 {
		t.Fatalf("review after issue and delete: %+v", review)
	}
	if again := f.run(t); again.Created != 0 {
		t.Fatalf("deleted draft's period came back: %+v", again)
	}

	// Every state change is audited.
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'recurring.draft_created' AND entity_id = $1`, sched.ID); n != 3 {
		t.Fatalf("draft_created audit entries: %d", n)
	}
}

func TestRecurringConcurrentRunsCreateEachPeriodOnce(t *testing.T) {
	f := newRecurringFixture(t)
	for i := range 3 {
		workPost[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices", map[string]any{
			"clientId": f.client, "frequency": "weekly", "startDate": "2027-02-01", "backfillPast": true,
			"lines": []any{invLine("Week of {period_start}", "1", "100")}, "name": "Weekly " + string(rune('A'+i)),
		}, http.StatusCreated)
	}
	// 3 schedules × 7 weeks (Feb 1 … Mar 15) due.
	const workers = 8
	var wg sync.WaitGroup
	created := make([]int, workers)
	for i := range workers {
		wg.Go(func() {
			res, err := f.svc.RunDue(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			created[i] = res.Created
		})
	}
	wg.Wait()
	total := 0
	for _, n := range created {
		total += n
	}
	if total != 21 {
		t.Fatalf("concurrent runs created %d drafts, want 21 (%v)", total, created)
	}
	if n := f.count(t, `SELECT count(*) FROM invoices WHERE status = 'draft'`); n != 21 {
		t.Fatalf("drafts: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM (SELECT schedule_id, period_start FROM recurring_runs GROUP BY 1, 2 HAVING count(*) > 1) d`); n != 0 {
		t.Fatalf("duplicate periods: %d", n)
	}
}

func TestRecurringPauseResumeEndAndLimits(t *testing.T) {
	f := newRecurringFixture(t)
	ts := f.ts
	f.clock.set("2027-01-01")
	ts.exec(`UPDATE business_profiles SET locale = 'de'`)
	sched := workPost[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices", map[string]any{
		"clientId": f.client, "frequency": "monthly", "lastDayOfMonth": true, "maxRuns": 2,
		"lines": []any{invLine("Wartung {month} {year}", "1", "250")},
	}, http.StatusCreated)
	if *sched.NextRunDate != "2027-01-31" {
		t.Fatalf("next: %v", sched.NextRunDate)
	}

	// Paused schedules make nothing; resuming skips the paused periods.
	workPost[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices/"+sched.ID+"/pause", nil, http.StatusOK)
	f.clock.set("2027-03-05")
	if res := f.run(t); res.Created != 0 {
		t.Fatalf("paused schedule created %d", res.Created)
	}
	resumed := workPost[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices/"+sched.ID+"/resume", nil, http.StatusOK)
	if resumed.Status != "active" || *resumed.NextRunDate != "2027-03-31" {
		t.Fatalf("resumed: %+v", resumed)
	}
	invExpect(t, ts.do(http.MethodPost, "/api/v1/recurring-invoices/"+sched.ID+"/resume", nil), http.StatusConflict, "already active")

	f.clock.set("2027-04-30")
	res := f.run(t)
	if res.Created != 2 {
		t.Fatalf("created %d, want 2 (March and April)", res.Created)
	}
	inv := workGet[invoicing.Invoice](t, ts, "/api/v1/invoices/"+res.Invoices[0])
	if inv.Lines[0].Description != "Wartung März 2027" {
		t.Fatalf("German placeholders: %q", inv.Lines[0].Description)
	}
	// maxRuns reached: the schedule ended by itself.
	done := workGet[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices/"+sched.ID)
	if done.Status != "ended" || done.NextRunDate != nil || done.RunsCreated != 2 {
		t.Fatalf("after the last run: %+v", done)
	}
	invExpect(t, ts.do(http.MethodPost, "/api/v1/recurring-invoices/"+sched.ID+"/resume", nil), http.StatusConflict, "end date or number")

	// A schedule whose client was archived records why and is retried later.
	other := workPost[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices", map[string]any{
		"clientId": f.client, "frequency": "monthly", "dayOfMonth": 1, "startDate": "2027-05-01",
		"lines": []any{invLine("Retainer", "1", "10")},
	}, http.StatusCreated)
	ts.exec(`UPDATE clients SET archived_at = now()`)
	f.clock.set("2027-05-02")
	if res := f.run(t); res.Created != 0 || res.Failed != 1 {
		t.Fatalf("archived client: %+v", res)
	}
	failed := workGet[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices/"+other.ID)
	if !strings.Contains(failed.LastError, "archived") || *failed.NextRunDate != "2027-05-01" {
		t.Fatalf("last error: %+v", failed)
	}
	ts.exec(`UPDATE clients SET archived_at = NULL`)
	if res := f.run(t); res.Created != 1 {
		t.Fatalf("retry after fixing the client: %+v", res)
	}
	ended := workPost[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices/"+other.ID+"/end", nil, http.StatusOK)
	if ended.Status != "ended" || ended.LastError != "" {
		t.Fatalf("end: %+v", ended)
	}

	// Validation follows the invoice rules.
	rec := ts.do(http.MethodPost, "/api/v1/recurring-invoices", map[string]any{
		"clientId": f.client, "frequency": "fortnightly", "endDate": "2020-01-01",
		"lines": []any{invLine("", "0", "x")},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("validation: %d %s", rec.Code, rec.Body)
	}
}

func TestRecurringEveryFourWeeks(t *testing.T) {
	f := newRecurringFixture(t)
	ts := f.ts
	f.clock.set("2027-01-04")
	line := []any{invLine("Sprint {period_start} to {period_end}", "1", "900")}
	sched := workPost[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices", map[string]any{
		"clientId": f.client, "frequency": "weekly", "interval": 4, "startDate": "2027-01-04", "lines": line,
	}, http.StatusCreated)
	if sched.Interval != 4 || sched.Description != "Every 4 weeks on Monday" || sched.Name != "Example Client – every 4 weeks" ||
		*sched.NextPeriodEnd != "2027-01-31" {
		t.Fatalf("schedule: %+v", sched)
	}
	f.clock.set("2027-03-01")
	res := f.run(t)
	if res.Created != 3 {
		t.Fatalf("created %d, want 3 (4 Jan, 1 Feb, 1 Mar)", res.Created)
	}
	got := workGet[recurring.RecurringSchedule](t, ts, "/api/v1/recurring-invoices/"+sched.ID)
	if got.NextRunDate == nil || *got.NextRunDate != "2027-03-29" {
		t.Fatalf("next: %+v", got.NextRunDate)
	}

	// Changing the interval moves the next run, still counted from the start.
	changed := ts.do(http.MethodPut, "/api/v1/recurring-invoices/"+sched.ID, map[string]any{
		"clientId": f.client, "frequency": "weekly", "interval": 6, "startDate": "2027-01-04", "lines": line,
	})
	if changed.Code != http.StatusOK || !strings.Contains(changed.Body.String(), `"nextRunDate":"2027-03-29"`) {
		t.Fatalf("update: %d %s", changed.Code, changed.Body)
	}
	for _, bad := range []map[string]any{
		{"frequency": "weekly", "interval": 0},
		{"frequency": "quarterly", "interval": 2},
	} {
		bad["clientId"], bad["lines"] = f.client, line
		if rec := ts.do(http.MethodPost, "/api/v1/recurring-invoices", bad); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%v: %d %s", bad, rec.Code, rec.Body)
		}
	}
}

// A start date before today only sets the rhythm, unless backfillPast asks for
// the past periods too.
func TestRecurringPastStartDate(t *testing.T) {
	f := newRecurringFixture(t) // today is 15 March 2027
	body := map[string]any{
		"clientId": f.client, "frequency": "monthly", "startDate": "2026-12-01",
		"lines": []any{invLine("Retainer", "1", "100")},
	}
	preview := workGet[recurring.RecurringPastDrafts](t, f.ts, "/api/v1/recurring-invoices/past-drafts?frequency=monthly&startDate=2026-12-01")
	if preview.Count != 4 || preview.FirstDate == nil || *preview.FirstDate != "2027-04-01" {
		t.Fatalf("preview: %+v", preview)
	}

	skipped := workPost[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices", body, http.StatusCreated)
	if skipped.NextRunDate == nil || *skipped.NextRunDate != "2027-04-01" {
		t.Fatalf("next draft: %+v", skipped.NextRunDate)
	}
	if res := f.run(t); res.Created != 0 {
		t.Fatalf("back-filled %d drafts without being asked", res.Created)
	}

	body["backfillPast"] = true
	filled := workPost[recurring.RecurringSchedule](t, f.ts, "/api/v1/recurring-invoices", body, http.StatusCreated)
	if res := f.run(t); res.Created != preview.Count {
		t.Fatalf("back-filled %d drafts, want %d", res.Created, preview.Count)
	}

	// Asking again on a schedule that has run doesn't bill a period twice.
	again := workGet[recurring.RecurringPastDrafts](t, f.ts,
		"/api/v1/recurring-invoices/past-drafts?frequency=monthly&startDate=2026-12-01&scheduleId="+filled.ID)
	if again.Count != 0 {
		t.Fatalf("after running: %+v", again)
	}
}
