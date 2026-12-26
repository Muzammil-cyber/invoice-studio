package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"invoice-studio/api/internal/db/dbq"
)

// IdempotencyKeyRetention is how long a saved response to an Idempotency-Key
// request is kept. Retries come within minutes, so a week is generous.
const IdempotencyKeyRetention = 7 * 24 * time.Hour

// SessionCleanupArgs deletes sessions that have expired.
type SessionCleanupArgs struct{}

func (SessionCleanupArgs) Kind() string { return "cleanup.sessions" }

// IdempotencyCleanupArgs deletes old idempotency keys.
type IdempotencyCleanupArgs struct{}

func (IdempotencyCleanupArgs) Kind() string { return "cleanup.idempotency_keys" }

type sessionCleaner struct {
	river.WorkerDefaults[SessionCleanupArgs]
	q   *dbq.Queries
	log *slog.Logger
}

func (w *sessionCleaner) Work(ctx context.Context, _ *river.Job[SessionCleanupArgs]) error {
	n, err := w.q.JobsDeleteExpiredSessions(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		w.log.Info("deleted expired sessions", "count", n)
	}
	return nil
}

type idempotencyCleaner struct {
	river.WorkerDefaults[IdempotencyCleanupArgs]
	q   *dbq.Queries
	log *slog.Logger
	now func() time.Time
}

func (w *idempotencyCleaner) Work(ctx context.Context, _ *river.Job[IdempotencyCleanupArgs]) error {
	n, err := w.q.JobsDeleteOldIdempotencyKeys(ctx, w.now().Add(-IdempotencyKeyRetention))
	if err != nil {
		return err
	}
	if n > 0 {
		w.log.Info("deleted old idempotency keys", "count", n)
	}
	return nil
}

// RegisterCleanup adds the housekeeping jobs: expired sessions hourly and old
// idempotency keys daily, each also run once at start.
func RegisterCleanup(m *Manager, q *dbq.Queries) {
	AddWorker(m, &sessionCleaner{q: q, log: m.log})
	AddWorker(m, &idempotencyCleaner{q: q, log: m.log, now: time.Now})
	m.Every(time.Hour, SessionCleanupArgs{}, RunOnStart())
	m.Every(24*time.Hour, IdempotencyCleanupArgs{}, RunOnStart())
}
