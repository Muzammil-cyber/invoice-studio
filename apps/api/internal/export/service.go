package export

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/database"
	"invoice-studio/api/internal/platform/jobs"
	"invoice-studio/api/internal/platform/storage"
)

// Export statuses, as stored in data_exports.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusMissing   = "missing"
)

// ErrBusy means another export is already queued or running.
var ErrBusy = errors.New("an export is already in progress")

// ErrNotFound means there is no such export, or its file is gone.
var ErrNotFound = errors.New("export not found")

// DefaultRetention is how many finished exports are kept on the server.
const DefaultRetention = 3

// Config is what exports need from the application settings.
type Config struct {
	Dir        string // where ZIPs are written (DATA_DIR/exports)
	AppVersion string
	Retention  int // keep this many successful exports; 0 means DefaultRetention
}

// Service runs exports in the background and serves their files.
type Service struct {
	cfg   Config
	pool  *pgxpool.Pool
	q     *dbq.Queries
	store storage.Storage
	enq   jobs.Enqueuer
	log   *slog.Logger
	// Now returns the current time; tests may replace it.
	Now func() time.Time
}

// New returns a Service. enq may be nil, in which case Request runs the export
// in a goroutine-free, synchronous way (tests and tools).
func New(cfg Config, pool *pgxpool.Pool, store storage.Storage, enq jobs.Enqueuer, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.Retention <= 0 {
		cfg.Retention = DefaultRetention
	}
	return &Service{cfg: cfg, pool: pool, q: dbq.New(pool), store: store, enq: enq, log: log, Now: time.Now}
}

var archiveName = regexp.MustCompile(`^invoice-studio-export-\d{8}T\d{6}Z\.zip$`)

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func (s *Service) audit(ctx context.Context, action string, id uuid.UUID, data map[string]any) {
	raw, _ := json.Marshal(data)
	if err := s.q.ExportInsertAudit(ctx, dbq.ExportInsertAuditParams{Action: action, EntityType: "data_export", EntityID: &id, Data: raw}); err != nil {
		s.log.Warn("export audit failed", "error", err)
	}
}

// Request records a queued export and hands it to the job queue (or runs it
// now when there is no queue). It returns ErrBusy when one is in progress.
func (s *Service) Request(ctx context.Context) (dbq.DataExport, error) {
	row, err := s.q.ExportCreate(ctx)
	if isUniqueViolation(err) {
		return dbq.DataExport{}, ErrBusy
	}
	if err != nil {
		return dbq.DataExport{}, err
	}
	s.audit(ctx, "export.requested", row.ID, map[string]any{})
	if s.enq == nil {
		if err := s.Execute(ctx, row.ID); err != nil {
			s.log.Warn("export failed", "error", err)
		}
		return s.q.ExportGet(ctx, row.ID)
	}
	if err := s.enq.Enqueue(ctx, Args{ID: row.ID}); err != nil {
		msg := "could not queue the export"
		_ = s.q.ExportMarkFailed(ctx, dbq.ExportMarkFailedParams{ID: row.ID, Error: &msg})
		return dbq.DataExport{}, fmt.Errorf("queue export: %w", err)
	}
	return row, nil
}

// List returns recent exports, newest first; a finished export whose file is
// gone is reported as missing.
func (s *Service) List(ctx context.Context, limit int32) ([]dbq.DataExport, error) {
	rows, err := s.q.ExportList(ctx, limit)
	for i, r := range rows {
		if r.Status == StatusSucceeded && r.Filename != nil {
			if _, err := os.Stat(filepath.Join(s.cfg.Dir, *r.Filename)); os.IsNotExist(err) {
				rows[i].Status = StatusMissing
			}
		}
	}
	return rows, err
}

// File returns the path of a finished export's ZIP.
func (s *Service) File(ctx context.Context, id uuid.UUID) (dbq.DataExport, string, error) {
	row, err := s.q.ExportGet(ctx, id)
	if err != nil {
		return row, "", ErrNotFound
	}
	if row.Status != StatusSucceeded || row.Filename == nil || !archiveName.MatchString(*row.Filename) {
		return row, "", ErrNotFound
	}
	p := filepath.Join(s.cfg.Dir, *row.Filename)
	if _, err := os.Stat(p); err != nil {
		_ = s.q.ExportMarkMissing(ctx, id)
		return row, "", ErrNotFound
	}
	return row, p, nil
}

// Execute writes the export recorded as id and records the outcome.
func (s *Service) Execute(ctx context.Context, id uuid.UUID) error {
	if err := s.q.ExportMarkRunning(ctx, id); err != nil {
		return err
	}
	name, size, sum, err := s.create(ctx)
	rec := context.WithoutCancel(ctx)
	if err != nil {
		msg := err.Error()
		if len(msg) > 1000 {
			msg = msg[:1000]
		}
		_ = s.q.ExportMarkFailed(rec, dbq.ExportMarkFailedParams{ID: id, Error: &msg})
		s.audit(rec, "export.failed", id, map[string]any{"error": msg})
		return err
	}
	tables, files := int32(sum.Tables), int32(sum.Files) //nolint:gosec // small counts
	if err := s.q.ExportMarkSucceeded(rec, dbq.ExportMarkSucceededParams{
		ID: id, Filename: &name, SizeBytes: &size, TableCount: &tables, RowCount: &sum.Rows, FileCount: &files,
	}); err != nil {
		return err
	}
	s.audit(rec, "export.completed", id, map[string]any{"filename": name, "tables": sum.Tables, "rows": sum.Rows, "files": sum.Files})
	if err := s.Prune(rec); err != nil {
		s.log.Warn("export retention failed", "error", err)
	}
	return nil
}

// create writes one ZIP into the export directory from a consistent snapshot.
func (s *Service) create(ctx context.Context) (string, int64, Summary, error) {
	if err := os.MkdirAll(s.cfg.Dir, 0o700); err != nil {
		return "", 0, Summary{}, fmt.Errorf("export directory %s: %w", s.cfg.Dir, err)
	}
	migration, err := database.CurrentMigration(ctx, s.pool)
	if err != nil {
		return "", 0, Summary{}, err
	}
	now := s.Now().UTC()
	name := "invoice-studio-export-" + now.Format("20060102T150405Z") + ".zip"
	tmp, err := os.CreateTemp(s.cfg.Dir, ".export-*")
	if err != nil {
		return "", 0, Summary{}, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	var sum Summary
	err = func() error {
		tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		sum, err = Write(ctx, tmp, tx, s.store, s.cfg.AppVersion, migration, now)
		return err
	}()
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, sum, err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return "", 0, sum, err
	}
	final := filepath.Join(s.cfg.Dir, name)
	if err := os.Rename(tmp.Name(), final); err != nil {
		return "", 0, sum, err
	}
	info, err := os.Stat(final)
	if err != nil {
		return "", 0, sum, err
	}
	return name, info.Size(), sum, nil
}

// Prune deletes the oldest finished exports beyond the retention count.
func (s *Service) Prune(ctx context.Context) error {
	rows, err := s.q.ExportListSucceeded(ctx)
	if err != nil {
		return err
	}
	for i, r := range rows {
		if i < s.cfg.Retention {
			continue
		}
		if r.Filename != nil && archiveName.MatchString(*r.Filename) {
			if err := os.Remove(filepath.Join(s.cfg.Dir, *r.Filename)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if err := s.q.ExportDelete(ctx, r.ID); err != nil {
			return err
		}
	}
	return nil
}

// Reconcile marks exports that were running when the server stopped as
// failed. Call it at startup.
func (s *Service) Reconcile(ctx context.Context) error {
	msg := "Interrupted: the server stopped before this export finished."
	_, err := s.q.ExportFailRunning(ctx, &msg)
	return err
}

// Args is the job that writes an export.
type Args struct {
	ID uuid.UUID `json:"id"`
}

// Kind names the job in the queue.
func (Args) Kind() string { return "export.run" }

// InsertOpts: a failed export is not retried; the owner can start another.
func (Args) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 1} }

type worker struct {
	river.WorkerDefaults[Args]
	s *Service
}

// Timeout: large exports with many files can take a while.
func (w *worker) Timeout(*river.Job[Args]) time.Duration { return 2 * time.Hour }

func (w *worker) Work(ctx context.Context, job *river.Job[Args]) error {
	if err := w.s.Execute(ctx, job.Args.ID); err != nil {
		w.s.log.Error("export failed", "error", err)
	}
	return nil // recorded on the row; River must not retry
}

// Register adds the export worker.
func Register(m *jobs.Manager, s *Service) {
	jobs.AddWorker(m, &worker{s: s})
}
