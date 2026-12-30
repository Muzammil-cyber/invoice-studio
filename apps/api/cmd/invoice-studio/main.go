// Command invoice-studio runs the Invoice Studio server and its tools.
//
//	invoice-studio serve     start the HTTP server (applies migrations first by default)
//	invoice-studio migrate   apply pending database migrations and exit
//	invoice-studio reset-password
//	                         set a new owner password (read from standard input)
//	                         and sign out everywhere
//	invoice-studio backup    write a backup archive (database + files) to BACKUP_DIR
//	invoice-studio restore [--force] <file>
//	                         restore a backup into an empty database and data directory
//	invoice-studio openapi   print the OpenAPI document (JSON)
//	invoice-studio version   print the version
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/assistant"
	"invoice-studio/api/internal/backup"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/export"
	"invoice-studio/api/internal/fx"
	"invoice-studio/api/internal/httpapi"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/platform/auth"
	"invoice-studio/api/internal/platform/config"
	"invoice-studio/api/internal/platform/database"
	"invoice-studio/api/internal/platform/jobs"
	"invoice-studio/api/internal/platform/storage"
	"invoice-studio/api/internal/recurring"
	"invoice-studio/api/internal/render"
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "migrate":
		err = migrateOnly()
	case "reset-password":
		err = resetPassword()
	case "backup":
		err = backupNow()
	case "restore":
		err = restoreBackup(os.Args[2:])
	case "openapi":
		err = printOpenAPI()
	case "version":
		fmt.Println(httpapi.Version)
	case "help", "-h", "--help":
		fmt.Println("usage: invoice-studio [serve|migrate|backup|restore|reset-password|openapi|version]")
	default:
		err = fmt.Errorf("unknown command %q (try: serve, migrate, backup, restore, reset-password, openapi, version)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func newLogger(cfg config.Config) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(strings.ToUpper(cfg.LogLevel)))
	opts := &slog.HandlerOptions{Level: level}
	if cfg.LogFormat == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := newLogger(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if cfg.MigrateOnStart {
		if err := migrateAll(ctx, pool, log); err != nil {
			return err
		}
	}
	schedule, err := backup.ParseSchedule(cfg.BackupSchedule)
	if err != nil {
		return err
	}
	store, err := storage.NewLocal(filepath.Join(cfg.DataDir, "files"))
	if err != nil {
		return fmt.Errorf("storage: %w", err)
	}

	renderer, err := render.New(render.Config{
		TypstBin:    cfg.TypstBin,
		FontDir:     cfg.FontDir,
		WorkDir:     filepath.Join(cfg.DataDir, "render"),
		Timeout:     time.Duration(cfg.RenderTimeoutSec) * time.Second,
		Concurrency: cfg.RenderConcurrency,
	})
	if err != nil {
		return fmt.Errorf("renderer: %w", err)
	}
	log.Info("renderer ready", "typst", renderer.Version())

	trusted, err := auth.ParseTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		return fmt.Errorf("TRUSTED_PROXIES: %w", err)
	}
	provider, err := fx.NewProvider(cfg.FXProvider, cfg.FXProviderURL, nil)
	if err != nil {
		return err
	}
	rates := fx.New(pool, provider, fx.Options{StaleAfter: time.Duration(cfg.FXStaleAfterHours) * time.Hour, Log: log})
	aiProvider, err := assistant.NewProvider(cfg.AI())
	if err != nil {
		return fmt.Errorf("AI: %w", err)
	}
	writeTimeout := 60 * time.Second
	if aiProvider != nil {
		info := aiProvider.Info()
		log.Info("AI enabled", "provider", info.Provider, "model", info.Model, "base_url_host", info.BaseURLHost)
		if info.Provider == ai.ProviderMock {
			log.Warn("AI_PROVIDER=mock (with AI_ALLOW_MOCK=1) answers with canned test data and never calls a model. Use it only for automated tests.")
		}
		// AI requests can take a model call plus one retry (or a tool loop),
		// each bounded by AI_TIMEOUT.
		writeTimeout = max(writeTimeout, 2*info.Timeout+30*time.Second)
	}
	q := dbq.New(pool)

	// Background jobs: housekeeping, the daily exchange-rate refresh (unless
	// FX_PROVIDER=none), scheduled backups, exports and recurring drafts.
	queue := jobs.New(pool, log)
	jobs.RegisterCleanup(queue, q)
	if !fx.RegisterRefresh(queue, rates) {
		log.Info("no exchange-rate provider (FX_PROVIDER=none): rates are entered by hand")
	}
	backups := newBackupService(cfg, pool, queue, log)
	backup.Register(queue, backups, schedule)
	if err := backups.Reconcile(ctx); err != nil {
		return fmt.Errorf("backups: %w", err)
	}
	exports := export.New(export.Config{Dir: filepath.Join(cfg.DataDir, "exports"), AppVersion: httpapi.Version}, pool, store, queue, log)
	export.Register(queue, exports)
	if err := exports.Reconcile(ctx); err != nil {
		return fmt.Errorf("exports: %w", err)
	}
	schedules := recurring.New(pool, invoicing.New(pool, store, renderer), log)
	recurring.Register(queue, schedules)
	if err := queue.Start(ctx); err != nil {
		return fmt.Errorf("start background jobs: %w", err)
	}
	// A backup missed while the server was off runs now. A failure here must not
	// stop the app from starting.
	if queued, err := backups.CatchUp(ctx, schedule); err != nil {
		log.Warn("could not queue the missed backup", "error", err)
	} else if queued {
		log.Info("backup overdue: queued one now")
	}

	router, _ := httpapi.New(httpapi.Deps{
		Backups:        backups,
		Exports:        exports,
		Recurring:      schedules,
		BackupSchedule: cfg.BackupSchedule,
		FX:             rates,
		AI:             aiProvider,
		TrustedProxies: trusted,
		Log:            log,
		Renderer:       renderer,
		DB:             pool,
		Queries:        q,
		Auth:           auth.NewService(q, cfg.CookiesSecure()),
		Storage:        store,
		WebDir:         cfg.WebDir,
	})
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.HTTPAddr, "env", cfg.Env, "version", httpapi.Version)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		httpErr := srv.Shutdown(shutdownCtx)
		// Let running jobs (such as a backup) finish, for up to 30 seconds.
		jobsCtx, cancelJobs := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancelJobs()
		return errors.Join(httpErr, queue.Stop(jobsCtx))
	}
	_ = queue.Stop(context.Background())
	return nil
}

// migrateAll applies the application's migrations and the job queue's own.
func migrateAll(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	if err := database.Migrate(ctx, pool, log); err != nil {
		return err
	}
	return jobs.Migrate(ctx, pool, log)
}

func newBackupService(cfg config.Config, pool *pgxpool.Pool, enq jobs.Enqueuer, log *slog.Logger) *backup.Service {
	return backup.New(backup.Config{
		Dir:         cfg.BackupDir,
		FilesDir:    filepath.Join(cfg.DataDir, "files"),
		DatabaseURL: cfg.DatabaseURL,
		PgDump:      cfg.PgDumpBin,
		PgRestore:   cfg.PgRestoreBin,
		AppVersion:  httpapi.Version,
		Retention:   cfg.BackupRetention,
	}, pool, enq, log)
}

// backupNow writes a backup archive to BACKUP_DIR and prints its path.
func backupNow() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	res, err := newBackupService(cfg, pool, nil, newLogger(cfg)).RunNow(ctx, backup.TriggerCLI)
	if err != nil {
		return err
	}
	fmt.Printf("%s (%d bytes)\n", res.Path, res.Size)
	return nil
}

// restoreBackup loads a backup archive. Run it with the app stopped.
func restoreBackup(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	force := fs.Bool("force", false, "replace an existing database and files (all current data is lost)")
	// Allow the file before or after the flags.
	var file string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		if file != "" {
			return errors.New("usage: invoice-studio restore [--force] <backup file>")
		}
		file, args = fs.Arg(0), fs.Args()[1:]
	}
	if file == "" {
		return errors.New("usage: invoice-studio restore [--force] <backup file>")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	m, err := newBackupService(cfg, pool, nil, newLogger(cfg)).Restore(ctx, file, backup.RestoreOptions{Force: *force})
	if err != nil {
		return err
	}
	fmt.Printf("Restored the backup from %s (app %s, migration %d, %d files). Start the app to continue.\n",
		m.CreatedAt.Format(time.RFC3339), m.AppVersion, m.MigrationVersion, m.FileCount)
	return nil
}

func migrateOnly() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return migrateAll(ctx, pool, newLogger(cfg))
}

// resetPassword sets a new owner password for when it has been forgotten. It is
// run on the server (e.g. docker compose exec app invoice-studio reset-password),
// so access to the machine is the proof of ownership. The password is read from
// standard input so it never appears in shell history or process lists.
func resetPassword() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	q := dbq.New(pool)
	owner, err := q.GetOwner(ctx)
	if err != nil {
		return fmt.Errorf("no owner account yet: open the app to run setup (%w)", err)
	}
	fmt.Fprintf(os.Stderr, "New password for %s (at least %d characters), then Enter:\n", owner.Email, auth.MinPasswordLength)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return fmt.Errorf("read password: %w", err)
	}
	hash, err := auth.HashPassword(strings.TrimRight(line, "\r\n"))
	if err != nil {
		return err
	}
	if err := q.UpdateOwnerPassword(ctx, dbq.UpdateOwnerPasswordParams{ID: owner.ID, PasswordHash: hash}); err != nil {
		return err
	}
	if err := q.DeleteOwnerSessions(ctx, owner.ID); err != nil {
		return err
	}
	_ = q.InsertAudit(ctx, dbq.InsertAuditParams{Action: "owner.password_reset", EntityType: "owner", EntityID: &owner.ID, Data: []byte(`{"via":"cli"}`)})
	fmt.Fprintln(os.Stderr, "Password changed. All sessions were signed out; sign in with the new password.")
	return nil
}

func printOpenAPI() error {
	_, api := httpapi.New(httpapi.Deps{})
	b, err := json.MarshalIndent(api.OpenAPI(), "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}
