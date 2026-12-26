// Package httpapi wires the REST API (Gin + Huma) and serves the web app.
package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/gin-gonic/gin"

	"invoice-studio/api/internal/render"
)

// Version is set at build time with -ldflags "-X invoice-studio/api/internal/httpapi.Version=…".
var Version = "dev"

type Deps struct {
	Log      *slog.Logger
	Renderer *render.Renderer // may be nil when only generating the OpenAPI document
	WebDir   string
}

// New builds the router and the API. Routes live under /api/v1.
func New(d Deps) (*gin.Engine, huma.API) {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery(), requestLog(d.Log), securityHeaders())

	// Arrays are never null in this API: handlers always return empty slices.
	huma.DefaultArrayNullable = false
	cfg := huma.DefaultConfig("Invoice Studio API", Version)
	// No "$schema" links in responses: they would make response types
	// read-only and differ from request types.
	cfg.CreateHooks = nil
	cfg.Info.Description = "Self-hosted invoicing and finance workspace."
	cfg.OpenAPIPath = "/api/openapi"
	cfg.DocsPath = "/api/docs"
	cfg.SchemasPath = "/api/schemas"
	cfg.Servers = []*huma.Server{{URL: "/"}}
	api := humagin.New(r, cfg)

	registerSystem(api, d)
	registerDesign(api, d)
	registerMoney(api)

	mountWeb(r, d.WebDir)
	return r, api
}

func requestLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if log == nil {
			return
		}
		log.Info("request",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"duration_ms", time.Since(start).Milliseconds(),
		)
	}
}

func securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		c.Next()
	}
}

func healthStatus(ok bool) int {
	if ok {
		return http.StatusOK
	}
	return http.StatusServiceUnavailable
}
