package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestPassword(t *testing.T) {
	if _, err := HashPassword("short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("short password: %v", err)
	}
	h, err := HashPassword("a long enough secret")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("hash format: %s", h)
	}
	h2, _ := HashPassword("a long enough secret")
	if h == h2 {
		t.Fatal("hashes must be salted")
	}
	if ok, err := VerifyPassword(h, "a long enough secret"); !ok || err != nil {
		t.Fatalf("correct password rejected: %v", err)
	}
	if ok, _ := VerifyPassword(h, "a long enough secreT"); ok {
		t.Fatal("wrong password accepted")
	}
	if _, err := VerifyPassword("$2a$10$bcrypt", "x"); err == nil {
		t.Fatal("foreign hash format accepted")
	}
}
