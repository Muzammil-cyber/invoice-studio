package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

type ctxKey struct{}

// publicKey marks an operation as reachable without a session.
const publicKey = "public"

// Public marks an operation as reachable without signing in. Use it only for
// health, setup and sign-in endpoints.
func Public(op *huma.Operation) {
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata[publicKey] = true
	op.Security = []map[string][]string{} // explicitly no security in the OpenAPI document
}

// SecuritySchemeName is the OpenAPI security scheme for the session cookie.
const SecuritySchemeName = "session"

// Register adds the session security scheme and the middleware that requires a
// session on every operation not marked Public. Unsafe methods must also come
// from the app's own origin (CSRF protection on top of SameSite=Lax cookies).
func Register(api huma.API, svc *Service) {
	oapi := api.OpenAPI()
	if oapi.Components.SecuritySchemes == nil {
		oapi.Components.SecuritySchemes = map[string]*huma.SecurityScheme{}
	}
	oapi.Components.SecuritySchemes[SecuritySchemeName] = &huma.SecurityScheme{
		Type: "apiKey", In: "cookie", Name: CookieName,
		Description: "Session cookie set by POST /api/v1/auth/login or /api/v1/auth/setup.",
	}
	oapi.Security = []map[string][]string{{SecuritySchemeName: {}}}

	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		if !sameOrigin(ctx) {
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "request must come from this site")
			return
		}
		op := ctx.Operation()
		if op != nil && op.Metadata[publicKey] == true {
			next(ctx)
			return
		}
		cookie, err := huma.ReadCookie(ctx, CookieName)
		token := ""
		if err == nil {
			token = cookie.Value
		}
		owner, err := svc.Lookup(ctx.Context(), token)
		if err != nil {
			status := http.StatusUnauthorized
			msg := "sign in to continue"
			if err != ErrNoSession {
				status, msg = http.StatusInternalServerError, "could not check the session"
			}
			_ = huma.WriteErr(api, ctx, status, msg)
			return
		}
		next(huma.WithValue(ctx, ctxKey{}, owner))
	})
}

// OwnerFrom returns the signed-in owner. It is always set inside non-public operations.
func OwnerFrom(ctx context.Context) (Owner, bool) {
	o, ok := ctx.Value(ctxKey{}).(Owner)
	return o, ok
}

// WithOwner returns a context carrying the owner (for tests and internal calls).
func WithOwner(ctx context.Context, o Owner) context.Context {
	return context.WithValue(ctx, ctxKey{}, o)
}

// sameOrigin allows safe methods always; for unsafe methods, an Origin (or, failing
// that, Referer) header that is present must match the request's host.
func sameOrigin(ctx huma.Context) bool {
	switch ctx.Method() {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	origin := ctx.Header("Origin")
	if origin == "" {
		origin = ctx.Header("Referer")
	}
	if origin == "" {
		// Non-browser clients (curl, scripts) send neither; browsers always send
		// Origin on cross-site POSTs, so this does not weaken CSRF protection.
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := ctx.Host()
	if fwd := ctx.Header("X-Forwarded-Host"); fwd != "" {
		host = strings.TrimSpace(strings.Split(fwd, ",")[0])
	}
	return strings.EqualFold(u.Host, host)
}
