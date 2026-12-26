package config

import (
	"strings"
	"testing"

	"invoice-studio/api/internal/ai"
)

// AI_PROVIDER=mock only starts with AI_ALLOW_MOCK=1 as well, so a typo can't
// ship fake AI.
func TestAIMockNeedsAllowMock(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://invoice@127.0.0.1:5432/x")
	t.Setenv("AI_PROVIDER", "mock")
	t.Setenv("AI_ALLOW_MOCK", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AI_ALLOW_MOCK=1") {
		t.Fatalf("mock without AI_ALLOW_MOCK should refuse to start: %v", err)
	}
	t.Setenv("AI_ALLOW_MOCK", "1")
	c, err := Load()
	if err != nil {
		t.Fatalf("mock with AI_ALLOW_MOCK=1: %v", err)
	}
	if c.AI().Provider != ai.ProviderMock || !c.AI().AllowMock {
		t.Fatalf("config: %+v", c.AI())
	}
}
