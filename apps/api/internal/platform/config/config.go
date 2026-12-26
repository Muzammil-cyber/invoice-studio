// Package config loads settings from environment variables.
package config

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/caarlos0/env/v11"

	"invoice-studio/api/internal/ai"
)

type Config struct {
	Env       string `env:"APP_ENV" envDefault:"development"`
	HTTPAddr  string `env:"HTTP_ADDR" envDefault:"127.0.0.1:8080"`
	LogFormat string `env:"LOG_FORMAT" envDefault:"text"` // text | json
	LogLevel  string `env:"LOG_LEVEL" envDefault:"info"`  // debug | info | warn | error

	// DatabaseURL is a PostgreSQL connection string, e.g.
	// postgres://invoice:secret@127.0.0.1:5432/invoice_studio?sslmode=disable
	DatabaseURL string `env:"DATABASE_URL"`
	// MigrateOnStart applies pending migrations when the server starts.
	MigrateOnStart bool `env:"MIGRATE_ON_START" envDefault:"true"`
	// SecureCookies marks the session cookie Secure. Defaults to on in production;
	// set false only for plain-HTTP access on a trusted network.
	SecureCookies *bool `env:"SECURE_COOKIES"`
	// TrustedProxies lists reverse proxies (IPs or CIDR ranges, comma-separated)
	// whose X-Forwarded-For header is trusted, e.g. "127.0.0.1" for nginx on the
	// same machine or "172.16.0.0/12" for a proxy container.
	TrustedProxies string `env:"TRUSTED_PROXIES"`

	DataDir  string `env:"DATA_DIR" envDefault:"./data"`
	TypstBin string `env:"TYPST_BIN" envDefault:"./.tools/bin/typst"`
	FontDir  string `env:"FONT_DIR" envDefault:"./fonts"`
	// WebDir serves a built frontend from disk instead of the embedded one
	// (useful when developing the API against a fresh `pnpm build`).
	WebDir string `env:"WEB_DIR"`

	// BackupDir is where backup archives are written. Defaults to DATA_DIR/backups;
	// point it at a different disk or volume to survive losing the data volume.
	BackupDir string `env:"BACKUP_DIR"`
	// BackupSchedule is off, hourly, daily (02:00 UTC), weekly (Sunday 02:00 UTC)
	// or a duration such as 12h.
	BackupSchedule string `env:"BACKUP_SCHEDULE" envDefault:"daily"`
	// BackupRetention is how many successful backups to keep; 0 keeps all.
	BackupRetention int `env:"BACKUP_RETENTION" envDefault:"14"`
	// PgDumpBin and PgRestoreBin are the PostgreSQL client tools used by backups.
	PgDumpBin    string `env:"PG_DUMP_BIN" envDefault:"pg_dump"`
	PgRestoreBin string `env:"PG_RESTORE_BIN" envDefault:"pg_restore"`
	// FXProvider is where exchange rates come from: currency-api (default),
	// exchangerate-api, or none (manual rates only).
	FXProvider string `env:"FX_PROVIDER" envDefault:"currency-api"`
	// FXProviderURL overrides the provider's address (a mirror).
	FXProviderURL string `env:"FX_PROVIDER_URL"`
	// FXStaleAfterHours is how old the newest rate may be before it is refreshed when needed.
	FXStaleAfterHours int `env:"FX_STALE_AFTER_HOURS" envDefault:"24"`

	RenderConcurrency int `env:"RENDER_CONCURRENCY" envDefault:"0"` // 0 = number of CPUs
	RenderTimeoutSec  int `env:"RENDER_TIMEOUT_SECONDS" envDefault:"15"`

	// AI (optional; see docs/PLAN.md §8). Unset AI_PROVIDER turns every AI
	// feature off. The key is read here only: it is never stored in the
	// database, shown in the UI, logged or included in error messages.
	AIProvider  string        `env:"AI_PROVIDER"` // anthropic | openai-compatible | (mock: automated tests only)
	AIModel     string        `env:"AI_MODEL"`
	AIAPIKey    string        `env:"AI_API_KEY"`
	AIBaseURL   string        `env:"AI_BASE_URL"` // openai-compatible: e.g. http://127.0.0.1:11434/v1
	AIMaxTokens int           `env:"AI_MAX_TOKENS" envDefault:"16000"`
	AITimeout   time.Duration `env:"AI_TIMEOUT" envDefault:"120s"`
	// AIAllowMock must also be set for AI_PROVIDER=mock (automated tests only).
	AIAllowMock bool `env:"AI_ALLOW_MOCK"`
}

// AI returns the AI provider configuration.
func (c Config) AI() ai.Config {
	return ai.Config{
		Provider: c.AIProvider, Model: c.AIModel, APIKey: c.AIAPIKey, BaseURL: c.AIBaseURL,
		MaxTokens: c.AIMaxTokens, Timeout: c.AITimeout, AllowMock: c.AIAllowMock,
	}
}

func (c Config) IsProduction() bool { return c.Env == "production" }

// CookiesSecure is SECURE_COOKIES if set, otherwise true in production.
func (c Config) CookiesSecure() bool {
	if c.SecureCookies != nil {
		return *c.SecureCookies
	}
	return c.IsProduction()
}

// Load reads the environment and makes paths absolute.
func Load() (Config, error) {
	var c Config
	var err error
	if err = env.Parse(&c); err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	for _, p := range []*string{&c.DataDir, &c.TypstBin, &c.FontDir} {
		abs, err := filepath.Abs(*p)
		if err != nil {
			return c, err
		}
		*p = abs
	}
	if c.BackupDir == "" {
		c.BackupDir = filepath.Join(c.DataDir, "backups")
	} else if c.BackupDir, err = filepath.Abs(c.BackupDir); err != nil {
		return c, err
	}
	if c.BackupRetention < 0 {
		return c, fmt.Errorf("config: BACKUP_RETENTION must be 0 (keep all) or more")
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("config: DATABASE_URL is required (see .env.example)")
	}
	if c.LogFormat != "text" && c.LogFormat != "json" {
		return c, fmt.Errorf("config: LOG_FORMAT must be text or json")
	}
	if err := c.AI().Check(); err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	return c, nil
}
