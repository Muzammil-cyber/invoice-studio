package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/auth"
	"invoice-studio/api/internal/platform/auth/authtest"
	"invoice-studio/api/internal/platform/database/dbtest"
	"invoice-studio/api/internal/platform/storage"
)

// newFreshServer is a server whose database has no owner yet (setup not run).
// ts.cookie is nil until a test signs in.
func newFreshServer(t *testing.T) *testServer {
	t.Helper()
	pool := dbtest.New(t)
	q := dbq.New(pool)
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := Deps{DB: pool, Queries: q, Auth: auth.NewService(q, false), Storage: store}
	h, _ := New(d)
	return &testServer{t: t, h: h, d: d}
}

type statusBody struct {
	SetupRequired bool `json:"setupRequired"`
	SignedIn      bool `json:"signedIn"`
	Owner         *struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"owner"`
}

type problemBody struct {
	Detail string `json:"detail"`
	Errors []struct {
		Location string `json:"location"`
		Message  string `json:"message"`
	} `json:"errors"`
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	t.Fatalf("no session cookie in response (%d %s)", rec.Code, rec.Body)
	return nil
}

func validSetup() map[string]any {
	return map[string]any{
		"name": "Ada Lovelace", "email": " Ada@Example.com ", "password": "analytical engine",
		"businessName": "Ada Consulting", "defaultCurrency": "eur",
	}
}

func TestSetupOnce(t *testing.T) {
	ts := newFreshServer(t)
	ctx := context.Background()

	st := decode[statusBody](t, ts.anon(http.MethodGet, "/api/v1/auth/status", nil))
	if !st.SetupRequired || st.SignedIn {
		t.Fatalf("fresh install status: %+v", st)
	}
	// Setup can pick a currency before anyone is signed in.
	if rec := ts.anon(http.MethodGet, "/api/v1/currencies", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"code":"EUR"`) {
		t.Fatalf("setup currencies: %d %s", rec.Code, rec.Body)
	}

	rec := ts.anon(http.MethodPost, "/api/v1/auth/setup", validSetup())
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
	c := sessionCookie(t, rec)
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
		t.Fatalf("cookie attributes: %+v", c)
	}
	owner, err := ts.d.Queries.GetOwner(ctx)
	if err != nil || owner.Email != "ada@example.com" || owner.Name != "Ada Lovelace" {
		t.Fatalf("owner: %+v %v", owner, err)
	}
	var name, cur, profileEmail string
	var isDefault bool
	if err := ts.d.DB.QueryRow(ctx, `SELECT name, default_currency, is_default, email FROM business_profiles`).Scan(&name, &cur, &isDefault, &profileEmail); err != nil {
		t.Fatal(err)
	}
	if name != "Ada Consulting" || cur != "EUR" || !isDefault {
		t.Fatalf("profile: %s %s %v", name, cur, isDefault)
	}
	if profileEmail != "ada@example.com" {
		t.Fatalf("profile email = %q, want the owner's email", profileEmail)
	}
	var audits int
	_ = ts.d.DB.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('owner.created', 'business_profile.created')`).Scan(&audits)
	if audits != 2 {
		t.Fatalf("audit entries: %d", audits)
	}

	// The new session works.
	if rec := ts.send(http.MethodGet, "/api/v1/auth/me", nil, c, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "ada@example.com") {
		t.Fatalf("me after setup: %d %s", rec.Code, rec.Body)
	}
	st = decode[statusBody](t, ts.send(http.MethodGet, "/api/v1/auth/status", nil, c, nil))
	if st.SetupRequired || !st.SignedIn || st.Owner == nil || st.Owner.Name != "Ada Lovelace" {
		t.Fatalf("status after setup: %+v", st)
	}
	st = decode[statusBody](t, ts.anon(http.MethodGet, "/api/v1/auth/status", nil))
	if st.SetupRequired || st.SignedIn || st.Owner != nil {
		t.Fatalf("signed-out status after setup: %+v", st)
	}

	// Setup is refused once an owner exists.
	again := validSetup()
	again["email"] = "mallory@example.com"
	if rec := ts.anon(http.MethodPost, "/api/v1/auth/setup", again); rec.Code != http.StatusConflict {
		t.Fatalf("second setup: want 409, got %d %s", rec.Code, rec.Body)
	}
}

func TestSetupRace(t *testing.T) {
	ts := newFreshServer(t)
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Go(func() {
			body := validSetup()
			body["email"] = "owner" + strconv.Itoa(i) + "@example.com"
			codes[i] = ts.anon(http.MethodPost, "/api/v1/auth/setup", body).Code
		})
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
		default:
			t.Fatalf("unexpected status %d", c)
		}
	}
	var owners, profiles int
	_ = ts.d.DB.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM owner), (SELECT count(*) FROM business_profiles)`).Scan(&owners, &profiles)
	if created != 1 || owners != 1 || profiles != 1 {
		t.Fatalf("created=%d owners=%d profiles=%d", created, owners, profiles)
	}
}

func TestSetupValidation(t *testing.T) {
	ts := newFreshServer(t)
	rec := ts.anon(http.MethodPost, "/api/v1/auth/setup", map[string]any{
		"name": " ", "email": "Bob <bob@example.com>", "password": "short", "businessName": "", "defaultCurrency": "XXX",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d %s", rec.Code, rec.Body)
	}
	p := decode[problemBody](t, rec)
	got := map[string]bool{}
	for _, e := range p.Errors {
		got[e.Location] = true
	}
	for _, loc := range []string{"body.name", "body.email", "body.password", "body.businessName", "body.defaultCurrency"} {
		if !got[loc] {
			t.Errorf("missing error for %s: %s", loc, rec.Body)
		}
	}
	if exists, _ := ts.d.Queries.OwnerExists(context.Background()); exists {
		t.Fatal("invalid setup created an owner")
	}
}

func TestLogin(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.anon(http.MethodPost, "/api/v1/auth/login", map[string]any{"email": " OWNER@example.com", "password": authtest.Password})
	if rec.Code != 200 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	c := sessionCookie(t, rec)
	if rec := ts.send(http.MethodGet, "/api/v1/auth/me", nil, c, nil); rec.Code != 200 {
		t.Fatalf("me with new session: %d", rec.Code)
	}

	wrong := ts.anon(http.MethodPost, "/api/v1/auth/login", map[string]any{"email": "owner@example.com", "password": "not the password"})
	unknown := ts.anon(http.MethodPost, "/api/v1/auth/login", map[string]any{"email": "nobody@example.com", "password": authtest.Password})
	if wrong.Code != 401 || unknown.Code != 401 {
		t.Fatalf("failures: wrong=%d unknown=%d", wrong.Code, unknown.Code)
	}
	if decode[problemBody](t, wrong).Detail != decode[problemBody](t, unknown).Detail {
		t.Fatal("unknown email and wrong password must give the same message")
	}
	if len(wrong.Result().Cookies()) != 0 {
		t.Fatal("failed login set a cookie")
	}
}

func TestLoginRateLimit(t *testing.T) {
	ts := newTestServer(t)
	login := func(email, password, ip string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
			strings.NewReader(`{"email":"`+email+`","password":"`+password+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = ip + ":1234"
		rec := httptest.NewRecorder()
		ts.h.ServeHTTP(rec, req)
		return rec
	}
	for i := range loginMaxFailures {
		if rec := login("owner@example.com", "wrong password", "10.0.0.1"); rec.Code != 401 {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
	}
	// Blocked, even with the right password.
	rec := login("owner@example.com", authtest.Password, "10.0.0.1")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("want 429, got %d %s", rec.Code, rec.Body)
	}
	if ra, _ := strconv.Atoi(rec.Header().Get("Retry-After")); ra <= 0 || ra > int(loginWindow.Seconds()) {
		t.Fatalf("Retry-After: %q", rec.Header().Get("Retry-After"))
	}
	// The address is blocked for other emails too.
	if rec := login("someone@example.com", "whatever pass", "10.0.0.1"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("IP with another email: want 429, got %d", rec.Code)
	}
	// One address's failures don't lock the owner out from elsewhere…
	if rec := login("owner@example.com", authtest.Password, "10.0.0.2"); rec.Code != http.StatusOK {
		t.Fatalf("owner from another IP: want 200, got %d %s", rec.Code, rec.Body)
	}
	// …but many failures for one email, from many addresses, block that email.
	for i := range loginMaxFailuresPerEmail {
		login("owner@example.com", "wrong password", fmt.Sprintf("10.1.%d.%d", i/200, i%200+1))
	}
	if rec := login("owner@example.com", authtest.Password, "10.0.0.9"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("email after %d failures: want 429, got %d", loginMaxFailuresPerEmail, rec.Code)
	}
}

func TestLoginBehindTrustedProxy(t *testing.T) {
	ts := newTestServer(t)
	trusted, _ := auth.ParseTrustedProxies("127.0.0.1")
	ts.d.TrustedProxies = trusted
	ts.h, _ = New(ts.d)
	login := func(visitor string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
			strings.NewReader(`{"email":"someone@example.com","password":"wrong password"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", visitor)
		req.RemoteAddr = "127.0.0.1:1234" // every request arrives from the proxy
		rec := httptest.NewRecorder()
		ts.h.ServeHTTP(rec, req)
		return rec.Code
	}
	for range loginMaxFailures {
		login("198.51.100.1")
	}
	if code := login("198.51.100.1"); code != http.StatusTooManyRequests {
		t.Fatalf("the failing visitor: want 429, got %d", code)
	}
	// A different visitor behind the same proxy is not blocked.
	if code := login("198.51.100.2"); code != http.StatusUnauthorized {
		t.Fatalf("another visitor behind the proxy: want 401, got %d", code)
	}
}

func TestLogout(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(http.MethodPost, "/api/v1/auth/logout", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	c := sessionCookie(t, rec)
	if c.Value != "" || c.MaxAge >= 0 {
		t.Fatalf("logout must clear the cookie: %+v", c)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/auth/me", nil); rec.Code != 401 {
		t.Fatalf("old cookie after logout: want 401, got %d", rec.Code)
	}
	if rec := ts.anon(http.MethodPost, "/api/v1/auth/logout", nil); rec.Code != 401 {
		t.Fatalf("logout signed out: want 401, got %d", rec.Code)
	}
}

func TestChangePassword(t *testing.T) {
	ts := newTestServer(t)
	_, other := authtest.SignIn(t, ts.d.Queries, ts.d.Auth)

	rec := ts.do(http.MethodPost, "/api/v1/auth/password", map[string]any{"currentPassword": "not it at all", "newPassword": "a brand new secret"})
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "body.currentPassword") {
		t.Fatalf("wrong current: %d %s", rec.Code, rec.Body)
	}
	rec = ts.do(http.MethodPost, "/api/v1/auth/password", map[string]any{"currentPassword": authtest.Password, "newPassword": "short"})
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "body.newPassword") {
		t.Fatalf("weak new: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.send(http.MethodGet, "/api/v1/auth/me", nil, other, nil); rec.Code != 200 {
		t.Fatal("failed changes must not end sessions")
	}

	rec = ts.do(http.MethodPost, "/api/v1/auth/password", map[string]any{"currentPassword": authtest.Password, "newPassword": "a brand new secret"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/auth/me", nil); rec.Code != 200 {
		t.Fatalf("current session must survive: %d", rec.Code)
	}
	if rec := ts.send(http.MethodGet, "/api/v1/auth/me", nil, other, nil); rec.Code != 401 {
		t.Fatalf("other session must end: %d", rec.Code)
	}
	if rec := ts.anon(http.MethodPost, "/api/v1/auth/login", map[string]any{"email": "owner@example.com", "password": authtest.Password}); rec.Code != 401 {
		t.Fatalf("old password still works: %d", rec.Code)
	}
	if rec := ts.anon(http.MethodPost, "/api/v1/auth/login", map[string]any{"email": "owner@example.com", "password": "a brand new secret"}); rec.Code != 200 {
		t.Fatalf("new password: %d %s", rec.Code, rec.Body)
	}
}

func TestAuthEndpointAccess(t *testing.T) {
	ts := newTestServer(t)
	for _, path := range []string{"/api/v1/auth/status", "/api/v1/currencies"} {
		if rec := ts.anon(http.MethodGet, path, nil); rec.Code != 200 {
			t.Errorf("GET %s must be public: %d", path, rec.Code)
		}
	}
	for _, path := range []string{"/api/v1/auth/setup", "/api/v1/auth/login"} {
		if rec := ts.anon(http.MethodPost, path, map[string]any{}); rec.Code == 401 {
			t.Errorf("POST %s must be public", path)
		}
	}
	if rec := ts.anon(http.MethodGet, "/api/v1/auth/me", nil); rec.Code != 401 {
		t.Errorf("me must need a session: %d", rec.Code)
	}
	if rec := ts.anon(http.MethodPost, "/api/v1/auth/password", map[string]any{"currentPassword": "x", "newPassword": "y"}); rec.Code != 401 {
		t.Errorf("password must need a session: %d", rec.Code)
	}
	// Cross-site sign-in attempts are refused like any other write.
	cross := http.Header{"Origin": {"https://evil.example"}}
	if rec := ts.send(http.MethodPost, "/api/v1/auth/login", map[string]any{}, nil, cross); rec.Code != 403 {
		t.Errorf("cross-site login: want 403, got %d", rec.Code)
	}
}
