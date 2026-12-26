package auth

import (
	"fmt"
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	l := NewLimiter(3, 15*time.Minute)
	l.now = func() time.Time { return now }

	for i := range 3 {
		if blocked, _ := l.Blocked("ip:1", "email:a"); blocked {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail("ip:1", "email:a")
		now = now.Add(time.Minute)
	}
	blocked, wait := l.Blocked("ip:1")
	if !blocked || wait != 12*time.Minute {
		t.Fatalf("want blocked for 12m, got %v %v", blocked, wait)
	}
	// Any blocked key blocks the attempt; other keys are unaffected.
	if blocked, _ := l.Blocked("ip:2", "email:a"); !blocked {
		t.Fatal("email key must block from another IP")
	}
	if blocked, _ := l.Blocked("ip:2", "email:b"); blocked {
		t.Fatal("unrelated keys must not be blocked")
	}

	// The window ends 15 minutes after the first failure.
	now = now.Add(12 * time.Minute)
	if blocked, _ := l.Blocked("ip:1", "email:a"); blocked {
		t.Fatal("still blocked after the window")
	}
	l.Fail("ip:1")
	if blocked, _ := l.Blocked("ip:1"); blocked {
		t.Fatal("a new window starts counting from zero")
	}

	// Reset clears failures.
	l.Fail("ip:3")
	l.Fail("ip:3")
	l.Fail("ip:3")
	l.Reset("ip:3")
	if blocked, _ := l.Blocked("ip:3"); blocked {
		t.Fatal("reset did not clear")
	}
}

func TestLimiterPrunesExpired(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLimiter(5, time.Minute)
	l.now = func() time.Time { return now }
	for i := range maxLimiterEntries {
		l.Fail(fmt.Sprint(i))
	}
	now = now.Add(2 * time.Minute)
	l.Fail("fresh")
	if n := len(l.entries); n != 1 {
		t.Fatalf("expired entries kept: %d", n)
	}
}
