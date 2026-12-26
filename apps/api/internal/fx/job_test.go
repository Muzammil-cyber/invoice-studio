package fx

import (
	"context"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"invoice-studio/api/internal/platform/database/dbtest"
	"invoice-studio/api/internal/platform/jobs"
)

func TestRefreshJob(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	now := day("2027-01-15").Add(10 * time.Hour)
	clock := func() time.Time { return now }

	// FX_PROVIDER=none: nothing is scheduled.
	if RegisterRefresh(jobs.New(pool, nil), New(pool, nil, Options{Now: clock})) {
		t.Fatal("no provider must not schedule a refresh")
	}
	p := &fakeProvider{date: day("2027-01-15")}
	s := New(pool, p, Options{Now: clock})
	if !s.HasProvider() || !RegisterRefresh(jobs.New(pool, nil), s) {
		t.Fatal("a provider schedules the refresh")
	}

	w := &refreshWorker{s: s}
	job := func(attempt int) *river.Job[RefreshArgs] {
		return &river.Job[RefreshArgs]{JobRow: &rivertype.JobRow{Attempt: attempt}}
	}
	if err := w.Work(ctx, job(1)); err != nil {
		t.Fatal(err)
	}
	if p.calls.Load() != 1 {
		t.Fatalf("provider called %d times", p.calls.Load())
	}
	if _, err := s.ResolveStored(ctx, "USD", "EUR", now); err != nil {
		t.Fatalf("refreshed rate not stored: %v", err)
	}
	// Failures are retried a few times, then wait for the next run.
	p.fail = true
	if err := w.Work(ctx, job(1)); err == nil {
		t.Fatal("first failure must be retried")
	}
	if err := w.Work(ctx, job(refreshAttempts)); err != nil {
		t.Fatalf("last attempt must not error: %v", err)
	}
}
