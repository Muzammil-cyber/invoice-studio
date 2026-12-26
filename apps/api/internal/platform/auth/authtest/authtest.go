// Package authtest creates a signed-in owner for tests.
package authtest

import (
	"context"
	"net/http"
	"testing"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/auth"
)

// Password is the test owner's password.
const Password = "correct horse battery"

// SignIn creates the owner (if none exists) and a session, and returns its cookie.
func SignIn(t testing.TB, q *dbq.Queries, svc *auth.Service) (dbq.Owner, *http.Cookie) {
	t.Helper()
	ctx := context.Background()
	owner, err := q.GetOwner(ctx)
	if err != nil {
		hash, herr := auth.HashPassword(Password)
		if herr != nil {
			t.Fatal(herr)
		}
		if owner, err = q.CreateOwner(ctx, dbq.CreateOwnerParams{Email: "owner@example.com", Name: "Test Owner", PasswordHash: hash}); err != nil {
			t.Fatal(err)
		}
	}
	cookie, err := svc.NewSession(ctx, owner.ID, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return owner, cookie
}
