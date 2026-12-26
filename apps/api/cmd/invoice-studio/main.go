// Command invoice-studio runs the Invoice Studio server and its tools.
//
//	invoice-studio serve     start the HTTP server
//	invoice-studio openapi   print the OpenAPI document (JSON)
//	invoice-studio version   print the version
package main

import (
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

	"invoice-studio/api/internal/httpapi"
	"invoice-studio/api/internal/platform/config"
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
	case "openapi":
		err = printOpenAPI()
	case "version":
		fmt.Println(httpapi.Version)
	case "help", "-h", "--help":
		fmt.Println("usage: invoice-studio [serve|openapi|version]")
	default:
		err = fmt.Errorf("unknown command %q (try: serve, openapi, version)", cmd)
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

	router, _ := httpapi.New(httpapi.Deps{Log: log, Renderer: renderer, WebDir: cfg.WebDir})
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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

func printOpenAPI() error {
	_, api := httpapi.New(httpapi.Deps{})
	b, err := json.MarshalIndent(api.OpenAPI(), "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}
