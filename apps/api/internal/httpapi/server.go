// Package httpapi wires the REST API (Gin + Huma) and serves the web app.
package httpapi

import (
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/gin-gonic/gin"

	"github.com/jackc/pgx/v5/pgxpool"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/auth"
	"invoice-studio/api/internal/platform/storage"
	"invoice-studio/api/internal/render"
)

// Version is set at build time with -ldflags "-X invoice-studio/api/internal/httpapi.Version=…".
var Version = "dev"

// Deps are the server's dependencies. Everything may be nil when the server is
// built only to print the OpenAPI document.
type Deps struct {
	Log      *slog.Logger
	Renderer *render.Renderer
	DB       *pgxpool.Pool
	Queries  *dbq.Queries
	Auth     *auth.Service
	Storage  storage.Storage
	WebDir   string
	// TrustedProxies are reverse proxies whose X-Forwarded-For header is believed
	// when working out a visitor's address (TRUSTED_PROXIES).
	TrustedProxies []netip.Prefix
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

	// Every operation below requires a signed-in session unless registered with
	// public(). See internal/platform/auth.
	auth.Register(api, d.Auth)

	registerSystem(api, d)
	registerDesign(api, d)
	registerMoney(api)

	// One file per feature area, so work on each stays separate.
	registerAuth(api, d)     // auth.go: setup wizard, sign-in, sign-out, password
	registerBusiness(api, d) // business.go: business profiles, logos, files
	registerClients(api, d)  // clients.go: clients
	registerInvoices(api, d) // invoices.go: invoices, numbering, issuing, PDFs
	registerPayments(api, d) // payments.go: payments, allocations, client credit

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

// public marks an operation as reachable without signing in.
func public(op huma.Operation) huma.Operation {
	auth.Public(&op)
	return op
}

func healthStatus(ok bool) int {
	if ok {
		return http.StatusOK
	}
	return http.StatusServiceUnavailable
}
