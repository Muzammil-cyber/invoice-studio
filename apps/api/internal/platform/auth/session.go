// Package auth handles the owner's password, sessions and request authentication.
//
// Every /api/v1 operation requires a valid session unless it is registered with
// Public (see middleware.go). Sessions are server-side rows; the browser holds a
// random token in an HttpOnly cookie and only its SHA-256 is stored.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"invoice-studio/api/internal/db/dbq"
)

const (
	CookieName = "is_session"
	// SessionTTL is how long a session lives without use; each use extends it.
	SessionTTL = 30 * 24 * time.Hour
	// touchEvery limits how often a session's expiry is written back.
	touchEvery = 10 * time.Minute
)

var ErrNoSession = errors.New("not signed in")

// Owner is the signed-in owner, available to handlers via OwnerFrom.
type Owner struct {
	ID        uuid.UUID
	Email     string
	Name      string
	TokenHash string
}

type Service struct {
	q *dbq.Queries
	// SecureCookies marks cookies Secure (set in production, or behind HTTPS).
	SecureCookies bool
}

func NewService(q *dbq.Queries, secureCookies bool) *Service {
	return &Service{q: q, SecureCookies: secureCookies}
}

// NewSession creates a session and returns the cookie to set.
func (s *Service) NewSession(ctx context.Context, ownerID uuid.UUID, userAgent, ip string) (*http.Cookie, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := time.Now().Add(SessionTTL)
	if err := s.q.CreateSession(ctx, dbq.CreateSessionParams{
		TokenHash: HashToken(token),
		OwnerID:   ownerID,
		UserAgent: truncate(userAgent, 300),
		Ip:        truncate(ip, 64),
		ExpiresAt: expires,
	}); err != nil {
		return nil, err
	}
	return s.cookie(token, expires), nil
}

// Lookup returns the owner for a session token, extending the session when due.
func (s *Service) Lookup(ctx context.Context, token string) (Owner, error) {
	if token == "" {
		return Owner{}, ErrNoSession
	}
	h := HashToken(token)
	row, err := s.q.GetSession(ctx, h)
	if errors.Is(err, pgx.ErrNoRows) {
		return Owner{}, ErrNoSession
	}
	if err != nil {
		return Owner{}, err
	}
	if time.Since(row.LastSeenAt) > touchEvery {
		_ = s.q.TouchSession(ctx, dbq.TouchSessionParams{TokenHash: h, ExpiresAt: time.Now().Add(SessionTTL)})
	}
	return Owner{ID: row.OwnerID, Email: row.Email, Name: row.Name, TokenHash: h}, nil
}

// End deletes the session and returns a cookie that clears it in the browser.
func (s *Service) End(ctx context.Context, tokenHash string) (*http.Cookie, error) {
	if err := s.q.DeleteSession(ctx, tokenHash); err != nil {
		return nil, err
	}
	c := s.cookie("", time.Unix(0, 0))
	c.MaxAge = -1
	return c, nil
}

func (s *Service) cookie(token string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	}
}

// HashToken is the stored form of a session token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
