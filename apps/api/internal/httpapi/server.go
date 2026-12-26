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

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/assistant"
	"invoice-studio/api/internal/backup"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/export"
	"invoice-studio/api/internal/fx"
	"invoice-studio/api/internal/platform/auth"
	"invoice-studio/api/internal/platform/storage"
	"invoice-studio/api/internal/recurring"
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
	// Backups runs and lists backups; nil disables the Backups API.
	Backups *backup.Service
	// BackupSchedule is BACKUP_SCHEDULE, shown on the Backups page.
	BackupSchedule string
	// FX resolves and refreshes exchange rates. nil means manual rates only
	// (tests never reach the network).
	FX *fx.Service
	// TrustedProxies are reverse proxies whose X-Forwarded-For header is believed
	// when working out a visitor's address (TRUSTED_PROXIES).
	TrustedProxies []netip.Prefix
	// AI is the configured AI provider, or nil when AI is off (AI_PROVIDER
	// unset). Core invoicing never depends on it.
	AI ai.Provider
	// AIConfigure, when set, is called with the AI service after it is built
	// (tests use it to fix the clock).
	AIConfigure func(*assistant.Service)
	// Exports runs full data exports; nil disables Settings → Export (list
	// CSV downloads still work).
	Exports *export.Service
	// Recurring runs recurring invoice schedules. nil builds one from DB
	// (the background job then isn't running, but the API works).
	Recurring *recurring.Service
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
	registerDesignHistory(api, d) // design_history.go: design file import, template versions
	registerMoney(api)

	// One file per feature area, so work on each stays separate.
	registerAuth(api, d)       // auth.go: setup wizard, sign-in, sign-out, password
	registerBusiness(api, d)   // business.go: business profiles, logos, files
	registerClients(api, d)    // clients.go: clients
	registerInvoices(api, d)   // invoices.go: invoices, numbering, issuing, PDFs
	registerPayments(api, d)   // payments.go: payments, allocations, client credit
	registerBackups(api, d)    // backups.go: backup history, back up now, download
	registerWork(api, d)       // work.go: projects, contracts, estimates, work logs, expenses
	registerFinance(api, d)    // finance.go: accounts, transactions, transfers, conversions, FX
	registerReports(api, d)    // reports.go: finance reports and CSV downloads
	registerBankImport(api, d) // bankimport.go: statement import, reconciliation, expense links
	registerAI(api, d)         // ai.go: optional AI features (off unless configured)
	registerExports(api, d)    // exports.go: full data export, list CSV downloads
	registerRecurring(api, d)  // recurring.go: recurring invoice schedules (drafts only)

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

// contentSecurityPolicy only allows the app's own scripts, so injected markup
// can't run code. Previews are data: images and downloads are blob: URLs;
// inline styles are needed for React style attributes.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; " +
	"frame-src 'self' blob:; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

func securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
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
