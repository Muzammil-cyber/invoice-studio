package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
	"invoice-studio/api/internal/platform/auth"
	"invoice-studio/api/internal/platform/database"
)

// Sign-in attempts allowed per client IP and per email in each window before
// further attempts are refused with 429.
const (
	loginMaxFailures         = 5
	loginMaxFailuresPerEmail = 20
	loginWindow              = 15 * time.Minute
)

type AuthOwner struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type AuthStatusInput struct {
	Session string `cookie:"is_session" hidden:"true"`
}

type AuthStatusOutput struct {
	Body struct {
		SetupRequired bool       `json:"setupRequired" doc:"No owner account exists yet: run the setup wizard"`
		SignedIn      bool       `json:"signedIn"`
		Owner         *AuthOwner `json:"owner,omitempty" doc:"The signed-in owner"`
	}
}

type SetupInput struct {
	Body struct {
		Name            string `json:"name" maxLength:"200" doc:"Your name"`
		Email           string `json:"email" maxLength:"254"`
		Password        string `json:"password" maxLength:"1024"`
		BusinessName    string `json:"businessName" maxLength:"200" doc:"Name of the first business profile"`
		DefaultCurrency string `json:"defaultCurrency" maxLength:"3" doc:"ISO 4217 code, e.g. USD"`
	}
}

type LoginInput struct {
	Body struct {
		Email    string `json:"email" maxLength:"254"`
		Password string `json:"password" maxLength:"1024"`
	}
}

type SessionOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      AuthOwner
}

type LogoutOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
}

type OwnerOutput struct {
	Body AuthOwner
}

type ChangePasswordInput struct {
	Body struct {
		CurrentPassword string `json:"currentPassword" maxLength:"1024"`
		NewPassword     string `json:"newPassword" maxLength:"1024"`
	}
}

type clientKey struct{}

type clientInfo struct{ ip, userAgent string }

// registerAuth registers: Setup wizard, sign-in, sign-out, current owner, change password.
func registerAuth(api huma.API, d Deps) {
	// Per address: a few attempts. Per email: more, so someone who only knows the
	// owner's email can't easily lock them out.
	limiter := auth.NewLimiter(loginMaxFailures, loginWindow)
	emailLimiter := auth.NewLimiter(loginMaxFailuresPerEmail, loginWindow)
	withClient := huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
		ip := auth.ClientIP(ctx.RemoteAddr(), ctx.Header("X-Forwarded-For"), d.TrustedProxies)
		next(huma.WithValue(ctx, clientKey{}, clientInfo{ip: ip, userAgent: ctx.Header("User-Agent")}))
	}}

	huma.Register(api, public(huma.Operation{
		OperationID: "getAuthStatus",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/status",
		Summary:     "Whether setup is needed and whether you are signed in",
		Tags:        []string{"Auth"},
	}), func(ctx context.Context, in *AuthStatusInput) (*AuthStatusOutput, error) {
		out := &AuthStatusOutput{}
		exists, err := d.Queries.OwnerExists(ctx)
		if err != nil {
			return nil, err
		}
		out.Body.SetupRequired = !exists
		if exists && in.Session != "" {
			o, err := d.Auth.Lookup(ctx, in.Session)
			switch {
			case err == nil:
				out.Body.SignedIn = true
				out.Body.Owner = &AuthOwner{Name: o.Name, Email: o.Email}
			case !errors.Is(err, auth.ErrNoSession):
				return nil, err
			}
		}
		return out, nil
	})

	huma.Register(api, public(huma.Operation{
		OperationID:   "setup",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/setup",
		Summary:       "Create the owner account and first business profile",
		Description:   "Only allowed once, while no owner exists. Signs you in.",
		Tags:          []string{"Auth"},
		Middlewares:   withClient,
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusConflict, http.StatusUnprocessableEntity},
	}), func(ctx context.Context, in *SetupInput) (*SessionOutput, error) {
		b := in.Body
		name := strings.TrimSpace(b.Name)
		email := normalizeEmail(b.Email)
		business := strings.TrimSpace(b.BusinessName)
		var problems []error
		if name == "" {
			problems = append(problems, fieldError("body.name", "Enter your name.", b.Name))
		}
		if msg := checkEmail(email); msg != "" {
			problems = append(problems, fieldError("body.email", msg, b.Email))
		}
		if msg := checkPassword(b.Password); msg != "" {
			problems = append(problems, fieldError("body.password", msg, nil))
		}
		if business == "" {
			problems = append(problems, fieldError("body.businessName", "Enter your business name.", b.BusinessName))
		}
		cur, err := money.Lookup(b.DefaultCurrency)
		if err != nil {
			problems = append(problems, fieldError("body.defaultCurrency", "Choose a currency from the list.", b.DefaultCurrency))
		}
		if len(problems) > 0 {
			return nil, huma.Error422UnprocessableEntity("Some details need fixing.", problems...)
		}

		errSetupDone := huma.Error409Conflict("Setup is already complete. Sign in instead.")
		if exists, err := d.Queries.OwnerExists(ctx); err != nil {
			return nil, err
		} else if exists {
			return nil, errSetupDone
		}
		hash, err := auth.HashPassword(b.Password)
		if err != nil {
			return nil, err
		}

		var owner dbq.Owner
		err = database.InTx(ctx, d.DB, func(tx pgx.Tx) error {
			q := d.Queries.WithTx(tx)
			var err error
			// The owner_single unique index refuses a second owner, even in a race.
			owner, err = q.CreateOwner(ctx, dbq.CreateOwnerParams{Email: email, Name: name, PasswordHash: hash})
			if err != nil {
				return err
			}
			profileID, err := q.CreateSetupBusinessProfile(ctx, dbq.CreateSetupBusinessProfileParams{Name: business, DefaultCurrency: cur.Code, Email: email})
			if err != nil {
				return err
			}
			if err := audit(ctx, q, "owner.created", "owner", owner.ID, map[string]any{"email": email}); err != nil {
				return err
			}
			return audit(ctx, q, "business_profile.created", "business_profile", profileID,
				map[string]any{"name": business, "defaultCurrency": cur.Code, "source": "setup"})
		})
		if isUniqueViolation(err) {
			return nil, errSetupDone
		}
		if err != nil {
			return nil, err
		}
		return startSession(ctx, d, owner.ID, AuthOwner{Name: owner.Name, Email: owner.Email})
	})

	huma.Register(api, public(huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Summary:     "Sign in",
		Description: fmt.Sprintf("After %d failed attempts from one address, or %d for one email, within %s, further attempts are refused with 429 and Retry-After.",
			loginMaxFailures, loginMaxFailuresPerEmail, loginWindow),
		Tags:        []string{"Auth"},
		Middlewares: withClient,
		Errors:      []int{http.StatusUnauthorized, http.StatusTooManyRequests},
	}), func(ctx context.Context, in *LoginInput) (*SessionOutput, error) {
		email := normalizeEmail(in.Body.Email)
		ipKey, emailKey := "ip:"+client(ctx).ip, "email:"+email
		if blocked, wait := limiter.Blocked(ipKey); blocked {
			return nil, tooManyAttempts(wait)
		}
		if blocked, wait := emailLimiter.Blocked(emailKey); blocked {
			return nil, tooManyAttempts(wait)
		}
		ok := false
		owner, err := d.Queries.GetOwnerByEmail(ctx, email)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			// Spend the same time as a real check, so response times don't
			// reveal whether the email exists.
			_, _ = auth.VerifyPassword(dummyHash(), in.Body.Password)
		case err != nil:
			return nil, err
		default:
			if ok, err = auth.VerifyPassword(owner.PasswordHash, in.Body.Password); err != nil {
				return nil, err
			}
		}
		if !ok {
			limiter.Fail(ipKey)
			emailLimiter.Fail(emailKey)
			return nil, huma.Error401Unauthorized("That email and password don't match. Check them and try again.")
		}
		limiter.Reset(ipKey)
		emailLimiter.Reset(emailKey)
		return startSession(ctx, d, owner.ID, AuthOwner{Name: owner.Name, Email: owner.Email})
	})

	huma.Register(api, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/logout",
		Summary:       "Sign out",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, _ *struct{}) (*LogoutOutput, error) {
		o, _ := auth.OwnerFrom(ctx)
		c, err := d.Auth.End(ctx, o.TokenHash)
		if err != nil {
			return nil, err
		}
		return &LogoutOutput{SetCookie: *c}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getMe",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/me",
		Summary:     "The signed-in owner",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*OwnerOutput, error) {
		o, _ := auth.OwnerFrom(ctx)
		return &OwnerOutput{Body: AuthOwner{Name: o.Name, Email: o.Email}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "changePassword",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/password",
		Summary:       "Change your password",
		Description:   "Signs out every other session.",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnprocessableEntity, http.StatusTooManyRequests},
	}, func(ctx context.Context, in *ChangePasswordInput) (*struct{}, error) {
		o, _ := auth.OwnerFrom(ctx)
		key := "password:" + o.ID.String()
		if blocked, wait := limiter.Blocked(key); blocked {
			return nil, tooManyAttempts(wait)
		}
		if msg := checkPassword(in.Body.NewPassword); msg != "" {
			return nil, huma.Error422UnprocessableEntity("Choose a longer password.", fieldError("body.newPassword", msg, nil))
		}
		owner, err := d.Queries.GetOwnerByEmail(ctx, o.Email)
		if err != nil {
			return nil, err
		}
		ok, err := auth.VerifyPassword(owner.PasswordHash, in.Body.CurrentPassword)
		if err != nil {
			return nil, err
		}
		if !ok {
			limiter.Fail(key)
			return nil, huma.Error422UnprocessableEntity("Your current password is not correct.",
				fieldError("body.currentPassword", "This is not your current password.", nil))
		}
		limiter.Reset(key)
		hash, err := auth.HashPassword(in.Body.NewPassword)
		if err != nil {
			return nil, err
		}
		err = database.InTx(ctx, d.DB, func(tx pgx.Tx) error {
			q := d.Queries.WithTx(tx)
			if err := q.UpdateOwnerPassword(ctx, dbq.UpdateOwnerPasswordParams{ID: o.ID, PasswordHash: hash}); err != nil {
				return err
			}
			if err := q.DeleteOwnerSessionsExcept(ctx, dbq.DeleteOwnerSessionsExceptParams{OwnerID: o.ID, TokenHash: o.TokenHash}); err != nil {
				return err
			}
			return audit(ctx, q, "owner.password_changed", "owner", o.ID, map[string]any{})
		})
		if err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func startSession(ctx context.Context, d Deps, ownerID uuid.UUID, o AuthOwner) (*SessionOutput, error) {
	ci := client(ctx)
	c, err := d.Auth.NewSession(ctx, ownerID, ci.userAgent, ci.ip)
	if err != nil {
		return nil, err
	}
	return &SessionOutput{SetCookie: *c, Body: o}, nil
}

func client(ctx context.Context) clientInfo {
	ci, _ := ctx.Value(clientKey{}).(clientInfo)
	return ci
}

func audit(ctx context.Context, q *dbq.Queries, action, entityType string, id uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, dbq.InsertAuditParams{Action: action, EntityType: entityType, EntityID: &id, Data: raw})
}

func tooManyAttempts(wait time.Duration) error {
	secs := int(math.Ceil(wait.Seconds()))
	mins := int(math.Ceil(wait.Minutes()))
	unit := "minutes"
	if mins == 1 {
		unit = "minute"
	}
	return huma.ErrorWithHeaders(
		huma.Error429TooManyRequests(fmt.Sprintf("Too many failed attempts. Wait %d %s and try again.", mins, unit)),
		http.Header{"Retry-After": {strconv.Itoa(secs)}},
	)
}

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// checkEmail returns a message for the user when the (normalised) email is not
// usable, or "".
func checkEmail(email string) string {
	if email == "" {
		return "Enter your email address."
	}
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return "Enter an email address like name@example.com."
	}
	return ""
}

// checkPassword returns a message for the user when the password is too weak, or "".
func checkPassword(p string) string {
	if len([]rune(p)) < auth.MinPasswordLength {
		return fmt.Sprintf("Use at least %d characters.", auth.MinPasswordLength)
	}
	return ""
}

func fieldError(location, message string, value any) error {
	return &huma.ErrorDetail{Location: location, Message: message, Value: value}
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// dummyHash is verified against for unknown emails, to equalise timing.
var dummyHash = sync.OnceValue(func() string {
	h, err := auth.HashPassword("not a real password, only for timing")
	if err != nil {
		panic(err)
	}
	return h
})
