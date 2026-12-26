package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/auth"
	"invoice-studio/api/internal/platform/auth/authtest"
	"invoice-studio/api/internal/platform/database/dbtest"
	"invoice-studio/api/internal/platform/jobs"
)

func queuePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if err := jobs.Migrate(context.Background(), pool, nil); err != nil {
		t.Fatal(err)
	}
	// Migrating again is a no-op.
	if err := jobs.Migrate(context.Background(), pool, nil); err != nil {
		t.Fatal(err)
	}
	return pool
}

type pingArgs struct{ N int }

func (pingArgs) Kind() string { return "test.ping" }

type tickArgs struct{}

func (tickArgs) Kind() string { return "test.tick" }

type pingWorker struct {
	river.WorkerDefaults[pingArgs]
	got chan int
}

func (w *pingWorker) Work(_ context.Context, job *river.Job[pingArgs]) error {
	w.got <- job.Args.N
	return nil
}

type tickWorker struct {
	river.WorkerDefaults[tickArgs]
	ticks chan struct{}
}

func (w *tickWorker) Work(context.Context, *river.Job[tickArgs]) error {
	w.ticks <- struct{}{}
	return nil
}

func wait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(15 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

func TestRegisteredWorkersRunEnqueuedAndPeriodicJobs(t *testing.T) {
	pool := queuePool(t)
	m := jobs.New(pool, nil)
	ping := &pingWorker{got: make(chan int, 4)}
	tick := &tickWorker{ticks: make(chan struct{}, 4)}
	jobs.AddWorker(m, ping)
	jobs.AddWorker(m, tick)
	m.Every(time.Hour, tickArgs{}, jobs.RunOnStart())

	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop(context.Background()) })

	wait(t, tick.ticks, "the periodic job to run on start")
	if err := m.Enqueue(ctx, pingArgs{N: 7}); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, ping.got, "the enqueued job"); got != 7 {
		t.Fatalf("job args = %d, want 7", got)
	}
}

func TestRegisteringAfterStartPanics(t *testing.T) {
	m := jobs.New(queuePool(t), nil)
	jobs.AddWorker(m, &pingWorker{got: make(chan int, 1)})
	if err := m.Enqueue(context.Background(), pingArgs{}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic when registering after the client is built")
		}
	}()
	jobs.AddWorker(m, &tickWorker{ticks: make(chan struct{}, 1)})
}

func TestCleanupJobsDeleteExpiredSessionsAndOldIdempotencyKeys(t *testing.T) {
	pool := queuePool(t)
	ctx := context.Background()
	q := dbq.New(pool)
	svc := auth.NewService(q, false)
	owner, _ := authtest.SignIn(t, q, svc) // one live session
	if _, err := pool.Exec(ctx, `INSERT INTO sessions (token_hash, owner_id, expires_at)
		VALUES ('expired-a', $1, now() - interval '1 minute'), ('expired-b', $1, now() - interval '3 days')`, owner.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO idempotency_keys (key, scope, request_hash, status, response, created_at) VALUES
		('old', 'POST /x', 'h', 200, '{}', now() - interval '8 days'),
		('recent', 'POST /x', 'h', 200, '{}', now() - interval '6 days')`); err != nil {
		t.Fatal(err)
	}

	m := jobs.New(pool, nil)
	jobs.RegisterCleanup(m, q)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop(context.Background()) })

	// Both jobs run once at start.
	deadline := time.Now().Add(15 * time.Second)
	for {
		var sessions, keys int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&sessions)
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM idempotency_keys`).Scan(&keys)
		if sessions == 1 && keys == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("cleanup did not finish: %d sessions (want 1), %d keys (want 1)", sessions, keys)
		}
		time.Sleep(100 * time.Millisecond)
	}
	var key string
	if err := pool.QueryRow(ctx, `SELECT key FROM idempotency_keys`).Scan(&key); err != nil || key != "recent" {
		t.Fatalf("remaining key = %q, %v; want recent", key, err)
	}
}
