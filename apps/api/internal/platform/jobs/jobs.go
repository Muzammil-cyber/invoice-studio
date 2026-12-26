// Package jobs runs background work with River, a job queue stored in the same
// PostgreSQL database as everything else (no Redis).
//
// A feature adds work in a few lines:
//
//	type RefreshArgs struct{}
//
//	func (RefreshArgs) Kind() string { return "fx.refresh" }
//
//	type refreshWorker struct{ river.WorkerDefaults[RefreshArgs] }
//
//	func (w *refreshWorker) Work(ctx context.Context, job *river.Job[RefreshArgs]) error { … }
//
//	jobs.AddWorker(m, &refreshWorker{})
//	m.Every(6*time.Hour, RefreshArgs{}, jobs.RunOnStart())
//
// Register everything before calling Start. Jobs are inserted with Enqueue and
// may be retried by River, so a worker must be safe to run twice.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// Migrate applies River's own schema migrations (the river_* tables). It is run
// next to the application's migrations; both are idempotent.
func Migrate(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	res, err := m.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("job queue migrations: %w", err)
	}
	if log != nil {
		for _, v := range res.Versions {
			log.Info("migrated", "file", fmt.Sprintf("river %03d", v.Version))
		}
	}
	return nil
}

// Manager collects workers and periodic jobs, then runs them.
type Manager struct {
	pool *pgxpool.Pool
	log  *slog.Logger

	workers  *river.Workers
	periodic []*river.PeriodicJob

	mu     sync.Mutex
	client *river.Client[pgx.Tx]
	err    error
}

// New returns a Manager that stores its jobs in pool's database. log may be nil.
func New(pool *pgxpool.Pool, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Manager{pool: pool, log: log, workers: river.NewWorkers()}
}

// AddWorker registers the worker for its job kind. Call it before Start or Enqueue.
func AddWorker[T river.JobArgs](m *Manager, w river.Worker[T]) {
	m.register(func() { river.AddWorker(m.workers, w) })
}

// Option tunes a periodic job.
type Option func(*river.PeriodicJobOpts)

// RunOnStart also inserts one job each time the server starts, so a job with a
// long interval still runs when the server is restarted often.
func RunOnStart() Option { return func(o *river.PeriodicJobOpts) { o.RunOnStart = true } }

// Every inserts args as a job at a fixed interval.
func (m *Manager) Every(interval time.Duration, args river.JobArgs, opts ...Option) {
	m.Schedule(river.PeriodicInterval(interval), args, opts...)
}

// Schedule inserts args as a job on a custom schedule: any type with a
// Next(time.Time) time.Time method.
func (m *Manager) Schedule(s river.PeriodicSchedule, args river.JobArgs, opts ...Option) {
	o := &river.PeriodicJobOpts{ID: args.Kind()}
	for _, f := range opts {
		f(o)
	}
	m.register(func() {
		m.periodic = append(m.periodic, river.NewPeriodicJob(s, func() (river.JobArgs, *river.InsertOpts) { return args, nil }, o))
	})
}

// Enqueuer inserts jobs. *Manager implements it; tests can fake it.
type Enqueuer interface {
	Enqueue(ctx context.Context, args river.JobArgs) error
}

// Enqueue inserts one job to run as soon as a worker is free.
func (m *Manager) Enqueue(ctx context.Context, args river.JobArgs) error {
	c, err := m.build()
	if err != nil {
		return err
	}
	_, err = c.Insert(ctx, args, nil)
	return err
}

// Start begins working jobs. It returns immediately; stop with Stop.
func (m *Manager) Start(ctx context.Context) error {
	c, err := m.build()
	if err != nil {
		return err
	}
	return c.Start(ctx)
}

// Stop finishes running jobs and shuts down. If they are not done when ctx
// ends, they are cancelled and will be retried on the next start.
func (m *Manager) Stop(ctx context.Context) error {
	c, err := m.build()
	if err != nil {
		return err
	}
	err = c.Stop(ctx)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		hard, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return c.StopAndCancel(hard)
	}
	return err
}

func (m *Manager) build() (*river.Client[pgx.Tx], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client == nil && m.err == nil {
		m.client, m.err = river.NewClient(riverpgxv5.New(m.pool), &river.Config{
			Logger:       m.log,
			Workers:      m.workers,
			PeriodicJobs: m.periodic,
			Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}},
		})
	}
	return m.client, m.err
}

// register runs add while registrations are still allowed.
func (m *Manager) register(add func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client != nil {
		panic("jobs: register workers and schedules before Start or Enqueue")
	}
	add()
}
