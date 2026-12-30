package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/database"
	"invoice-studio/api/internal/platform/jobs"
)

// Trigger says what started a backup.
const (
	TriggerScheduled = "scheduled"
	TriggerManual    = "manual"
	TriggerCLI       = "cli"
)

// Backup statuses, as stored in the backups table.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusMissing   = "missing"
)

// ErrBusy means another backup is already queued or running.
var ErrBusy = errors.New("a backup is already in progress")

// ErrNotFound means there is no such backup, or its file is gone.
var ErrNotFound = errors.New("backup not found")

// Config is the part of the application settings backups need.
type Config struct {
	Dir         string // BACKUP_DIR: where archives are written
	FilesDir    string // DATA_DIR/files: uploaded files
	DatabaseURL string
	PgDump      string // pg_dump binary
	PgRestore   string // pg_restore binary
	AppVersion  string
	Retention   int // keep this many successful backups; 0 keeps all
}

// Service runs backups and restores.
type Service struct {
	cfg  Config
	pool *pgxpool.Pool
	q    *dbq.Queries
	log  *slog.Logger
	enq  jobs.Enqueuer
}

// New returns a Service. enq may be nil when only the CLI is used.
func New(cfg Config, pool *pgxpool.Pool, enq jobs.Enqueuer, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.PgDump == "" {
		cfg.PgDump = "pg_dump"
	}
	if cfg.PgRestore == "" {
		cfg.PgRestore = "pg_restore"
	}
	return &Service{cfg: cfg, pool: pool, q: dbq.New(pool), log: log, enq: enq}
}

// Dir is the directory archives are written to.
func (s *Service) Dir() string { return s.cfg.Dir }

// Retention is how many successful backups are kept (0 = all).
func (s *Service) Retention() int { return s.cfg.Retention }

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// Request records a queued backup and hands it to the job queue. It returns
// ErrBusy when one is already queued or running.
func (s *Service) Request(ctx context.Context, trigger string) (dbq.Backup, error) {
	if s.enq == nil {
		return dbq.Backup{}, errors.New("background jobs are not running")
	}
	row, err := s.q.BackupsCreate(ctx, dbq.BackupsCreateParams{Status: StatusQueued, Trigger: trigger})
	if isUniqueViolation(err) {
		return dbq.Backup{}, ErrBusy
	}
	if err != nil {
		return dbq.Backup{}, err
	}
	if err := s.enq.Enqueue(ctx, Args{ID: row.ID, Trigger: trigger}); err != nil {
		_ = s.q.BackupsMarkFailed(ctx, dbq.BackupsMarkFailedParams{ID: row.ID, Error: ptr("could not queue the backup")})
		return dbq.Backup{}, fmt.Errorf("queue backup: %w", err)
	}
	return row, nil
}

// RunNow records and performs a backup in this process (the CLI uses it). It
// returns the finished archive, or ErrBusy when another backup is in progress.
func (s *Service) RunNow(ctx context.Context, trigger string) (Result, error) {
	row, err := s.q.BackupsCreate(ctx, dbq.BackupsCreateParams{Status: StatusQueued, Trigger: trigger})
	if isUniqueViolation(err) {
		return Result{}, ErrBusy
	}
	if err != nil {
		return Result{}, err
	}
	if err := s.Execute(ctx, row.ID); err != nil {
		return Result{}, err
	}
	done, err := s.q.BackupsGet(ctx, row.ID)
	if err != nil {
		return Result{}, err
	}
	return Result{Filename: ptrVal(done.Filename), Path: filepath.Join(s.cfg.Dir, ptrVal(done.Filename)), Size: *done.SizeBytes}, nil
}

// CatchUp queues a scheduled backup if one is overdue: there is no successful
// backup, or a scheduled time has passed since the newest one. Call it at
// startup, after Reconcile, so a server that was off at the scheduled time
// still gets backed up. A nil schedule means scheduled backups are off.
func (s *Service) CatchUp(ctx context.Context, schedule river.PeriodicSchedule) (bool, error) {
	if schedule == nil {
		return false, nil
	}
	rows, err := s.q.BackupsListSucceeded(ctx) // newest first
	if err != nil {
		return false, err
	}
	if len(rows) > 0 && schedule.Next(rows[0].CreatedAt).After(time.Now()) {
		return false, nil
	}
	_, err = s.Request(ctx, TriggerScheduled)
	if errors.Is(err, ErrBusy) {
		return false, nil
	}
	return err == nil, err
}

// List returns the most recent runs, newest first. A successful run whose
// archive has been deleted from disk is reported as missing.
func (s *Service) List(ctx context.Context, limit int32) ([]dbq.Backup, error) {
	rows, err := s.q.BackupsList(ctx, limit)
	for i, r := range rows {
		if r.Status == StatusSucceeded && r.Filename != nil {
			if _, err := os.Stat(filepath.Join(s.cfg.Dir, *r.Filename)); os.IsNotExist(err) {
				rows[i].Status = StatusMissing
			}
		}
	}
	return rows, err
}

// File returns the path of a successful backup's archive.
func (s *Service) File(ctx context.Context, id uuid.UUID) (dbq.Backup, string, error) {
	row, err := s.q.BackupsGet(ctx, id)
	if err != nil {
		return dbq.Backup{}, "", ErrNotFound
	}
	if row.Status != StatusSucceeded || row.Filename == nil || !archiveName.MatchString(*row.Filename) {
		return row, "", ErrNotFound
	}
	p := filepath.Join(s.cfg.Dir, *row.Filename)
	if _, err := os.Stat(p); err != nil {
		_ = s.q.BackupsMarkMissing(ctx, id)
		return row, "", ErrNotFound
	}
	return row, p, nil
}

var archiveName = regexp.MustCompile(`^invoice-studio-\d{8}T\d{6}Z\.tar$`)

// Execute performs the backup recorded as id and records the outcome. It is what
// the job worker and the CLI call. Errors are recorded on the row and returned.
func (s *Service) Execute(ctx context.Context, id uuid.UUID) error {
	if err := s.q.BackupsMarkRunning(ctx, id); err != nil {
		return err
	}
	res, err := s.Create(ctx)
	// Record the outcome even when ctx was cancelled by a shutdown.
	rec := context.WithoutCancel(ctx)
	if err != nil {
		msg := err.Error()
		if len(msg) > 1000 {
			msg = msg[:1000]
		}
		_ = s.q.BackupsMarkFailed(rec, dbq.BackupsMarkFailedParams{ID: id, Error: &msg})
		return err
	}
	if err := s.q.BackupsMarkSucceeded(rec, dbq.BackupsMarkSucceededParams{
		ID: id, Filename: &res.Filename, SizeBytes: &res.Size,
		AppVersion: &res.Manifest.AppVersion, MigrationVersion: &res.Manifest.MigrationVersion,
		FileCount: ptr(int32(res.Manifest.FileCount)),
	}); err != nil {
		return err
	}
	if err := s.Prune(rec); err != nil {
		s.log.Warn("backup retention failed", "error", err)
	}
	return nil
}

// Result describes a finished archive.
type Result struct {
	Filename string
	Path     string
	Size     int64
	Manifest Manifest
}

// Create writes one backup archive into the backup directory.
func (s *Service) Create(ctx context.Context) (Result, error) {
	conn, err := parsePGConn(s.cfg.DatabaseURL)
	if err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(s.cfg.Dir, 0o700); err != nil {
		return Result{}, fmt.Errorf("backup directory %s: %w", s.cfg.Dir, err)
	}
	migration, err := database.CurrentMigration(ctx, s.pool)
	if err != nil {
		return Result{}, err
	}
	var pgVersion string
	if err := s.pool.QueryRow(ctx, `SHOW server_version`).Scan(&pgVersion); err != nil {
		return Result{}, err
	}

	// 1. Dump the database to a temporary file, hashing it as it is written.
	dump, err := os.CreateTemp(s.cfg.Dir, ".dump-*")
	if err != nil {
		return Result{}, fmt.Errorf("backup directory %s: %w", s.cfg.Dir, err)
	}
	defer func() { _ = os.Remove(dump.Name()) }()
	hash := sha256.New()
	err = conn.run(ctx, s.cfg.PgDump,
		[]string{"--format=custom", "--no-owner", "--no-privileges", "--dbname=" + conn.dbname},
		nil, io.MultiWriter(dump, hash))
	if cerr := dump.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Result{}, err
	}

	// 2. Write the archive under a temporary name, then move it into place.
	now := time.Now().UTC()
	name := "invoice-studio-" + now.Format("20060102T150405Z") + ".tar"
	tmp, err := os.CreateTemp(s.cfg.Dir, ".archive-*")
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	m, err := writeArchive(tmp, Manifest{
		AppVersion:       s.cfg.AppVersion,
		MigrationVersion: migration,
		PostgresVersion:  pgVersion,
		CreatedAt:        now,
		DumpSHA256:       hex.EncodeToString(hash.Sum(nil)),
	}, dump.Name(), s.cfg.FilesDir)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Result{}, err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return Result{}, err
	}
	final := filepath.Join(s.cfg.Dir, name)
	if err := os.Rename(tmp.Name(), final); err != nil {
		return Result{}, err
	}
	info, err := os.Stat(final)
	if err != nil {
		return Result{}, err
	}
	return Result{Filename: name, Path: final, Size: info.Size(), Manifest: m}, nil
}

// Prune deletes the oldest successful backups beyond the retention count.
func (s *Service) Prune(ctx context.Context) error {
	if s.cfg.Retention <= 0 {
		return nil
	}
	rows, err := s.q.BackupsListSucceeded(ctx)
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
		if err := s.q.BackupsDelete(ctx, r.ID); err != nil {
			return err
		}
		s.log.Info("deleted old backup", "file", ptrVal(r.Filename))
	}
	return nil
}

// Reconcile fixes rows that no longer match reality: a run that was in progress
// when the process stopped is marked failed, and a successful run whose archive
// is gone is marked missing. Call it at startup and after a restore.
func (s *Service) Reconcile(ctx context.Context) error {
	if _, err := s.q.BackupsFailRunning(ctx, ptr("Interrupted: the server stopped before this backup finished.")); err != nil {
		return err
	}
	rows, err := s.q.BackupsListSucceeded(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Filename == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(s.cfg.Dir, *r.Filename)); os.IsNotExist(err) {
			if err := s.q.BackupsMarkMissing(ctx, r.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// Args is the job that runs a backup. A zero ID means a scheduled run, which
// records its own row.
type Args struct {
	ID      uuid.UUID `json:"id"`
	Trigger string    `json:"trigger"`
}

func (Args) Kind() string { return "backup.run" }

// InsertOpts: a failed backup is not retried (the next schedule or a click does it).
func (Args) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 1} }

type worker struct {
	river.WorkerDefaults[Args]
	s *Service
}

// Timeout: backups can take a long time on big databases.
func (w *worker) Timeout(*river.Job[Args]) time.Duration { return 4 * time.Hour }

func (w *worker) Work(ctx context.Context, job *river.Job[Args]) error {
	id := job.Args.ID
	if id == uuid.Nil {
		row, err := w.s.q.BackupsCreate(ctx, dbq.BackupsCreateParams{Status: StatusQueued, Trigger: TriggerScheduled})
		if isUniqueViolation(err) {
			w.s.log.Info("scheduled backup skipped: another backup is in progress")
			return nil
		}
		if err != nil {
			return err
		}
		id = row.ID
	}
	w.s.log.Info("backup started", "trigger", job.Args.Trigger)
	if err := w.s.Execute(ctx, id); err != nil {
		w.s.log.Error("backup failed", "error", err)
		return nil // recorded on the row; River must not retry
	}
	w.s.log.Info("backup finished")
	return nil
}

// Register adds the backup worker and, unless schedule is nil, the scheduled run.
func Register(m *jobs.Manager, s *Service, schedule river.PeriodicSchedule) {
	jobs.AddWorker(m, &worker{s: s})
	if schedule != nil {
		m.Schedule(schedule, Args{Trigger: TriggerScheduled})
	}
}

func ptr[T any](v T) *T { return &v }

func ptrVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
