// Command invoice-studio runs the Invoice Studio server and its tools.
//
//	invoice-studio serve     start the HTTP server (applies migrations first by default)
//	invoice-studio migrate   apply pending database migrations and exit
//	invoice-studio reset-password
//	                         set a new owner password (read from standard input)
//	                         and sign out everywhere
//	invoice-studio openapi   print the OpenAPI document (JSON)
//	invoice-studio version   print the version
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/httpapi"
	"invoice-studio/api/internal/platform/auth"
	"invoice-studio/api/internal/platform/config"
	"invoice-studio/api/internal/platform/database"
	"invoice-studio/api/internal/platform/storage"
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
	case "openapi":
		err = printOpenAPI()
	case "version":
		fmt.Println(httpapi.Version)
	case "help", "-h", "--help":
		fmt.Println("usage: invoice-studio [serve|migrate|reset-password|openapi|version]")
	default:
		err = fmt.Errorf("unknown command %q (try: serve, migrate, reset-password, openapi, version)", cmd)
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
		if err := database.Migrate(ctx, pool, log); err != nil {
			return err
		}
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
	q := dbq.New(pool)
	router, _ := httpapi.New(httpapi.Deps{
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
		WriteTimeout:      60 * time.Second,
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
		return srv.Shutdown(shutdownCtx)
	}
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
	return database.Migrate(ctx, pool, newLogger(cfg))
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
