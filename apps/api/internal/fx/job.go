package fx

import (
	"context"
	"errors"
	"time"

	"github.com/riverqueue/river"

	"invoice-studio/api/internal/platform/jobs"
)

// RefreshEvery is how often the background job fetches the latest rates.
const RefreshEvery = 24 * time.Hour

// refreshAttempts is how many times a failed refresh is retried before it waits
// for the next day (rates are also fetched on demand when they are stale).
const refreshAttempts = 3

// RefreshArgs is the periodic exchange-rate refresh.
type RefreshArgs struct{}

// Kind identifies the job.
func (RefreshArgs) Kind() string { return "fx.refresh" }

type refreshWorker struct {
	river.WorkerDefaults[RefreshArgs]
	s *Service
}

// Work fetches the latest rates. Snapshots are kept once per pair and day, so
// running it twice stores nothing new.
func (w *refreshWorker) Work(ctx context.Context, job *river.Job[RefreshArgs]) error {
	res, err := w.s.Refresh(ctx, nil)
	if err != nil {
		var fe *Error
		if errors.As(err, &fe) && fe.Kind == Unavailable && job.Attempt >= refreshAttempts {
			// Recorded in the provider status; try again tomorrow.
			w.s.log.Warn("exchange-rate refresh failed", "err", err, "attempt", job.Attempt)
			return nil
		}
		return err
	}
	w.s.log.Info("exchange rates refreshed", "source", res.Source, "date", res.Date, "stored", res.Stored)
	return nil
}

// HasProvider reports whether a rate provider is configured (FX_PROVIDER is not none).
func (s *Service) HasProvider() bool { return s.provider != nil }

// RegisterRefresh adds the daily refresh of the latest rates, also run once at
// start. With no provider (FX_PROVIDER=none) nothing is registered and it
// returns false.
func RegisterRefresh(m *jobs.Manager, s *Service) bool {
	if !s.HasProvider() {
		return false
	}
	jobs.AddWorker(m, &refreshWorker{s: s})
	m.Every(RefreshEvery, RefreshArgs{}, jobs.RunOnStart())
	return true
}
