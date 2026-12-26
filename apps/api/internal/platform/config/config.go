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
	if c.LogFormat != "text" && c.LogFormat != "json" {
		return c, fmt.Errorf("config: LOG_FORMAT must be text or json")
	}
	return c, nil
}
