// Package config loads settings from environment variables.
package config

import (
	"fmt"
	"path/filepath"

	"github.com/caarlos0/env/v11"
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

	RenderConcurrency int `env:"RENDER_CONCURRENCY" envDefault:"0"` // 0 = number of CPUs
	RenderTimeoutSec  int `env:"RENDER_TIMEOUT_SECONDS" envDefault:"15"`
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
	if err := env.Parse(&c); err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	for _, p := range []*string{&c.DataDir, &c.TypstBin, &c.FontDir} {
		abs, err := filepath.Abs(*p)
		if err != nil {
			return c, err
		}
		*p = abs
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("config: DATABASE_URL is required (see .env.example)")
	}
	if c.LogFormat != "text" && c.LogFormat != "json" {
		return c, fmt.Errorf("config: LOG_FORMAT must be text or json")
	}
	return c, nil
}
