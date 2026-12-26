package ai

import (
	"fmt"
	"net"
	"net/url"
	"time"
)

// DefaultAnthropicModel is used when AI_PROVIDER=anthropic and AI_MODEL is unset.
const DefaultAnthropicModel = "claude-opus-5-5"

// Config is the provider configuration, read from the environment only
// (AI_PROVIDER, AI_MODEL, AI_API_KEY, AI_BASE_URL, AI_MAX_TOKENS, AI_TIMEOUT,
// and AI_ALLOW_MOCK for the test-only mock provider).
type Config struct {
	Provider  string
	Model     string
	APIKey    string
	BaseURL   string
	MaxTokens int
	Timeout   time.Duration
	// AllowMock must be set (AI_ALLOW_MOCK=1) for Provider "mock" to start.
	// The mock answers with canned data and never calls a model; requiring a
	// second, explicit variable means a typo can't ship fake AI.
	AllowMock bool
	// MockHandler answers requests when Provider is "mock".
	MockHandler MockHandler
}

// Check reports a configuration problem with advice on fixing it. An unset
// provider is valid: AI is then off.
func (c Config) Check() error {
	switch c.Provider {
	case "":
		return nil
	case ProviderAnthropic:
		if c.APIKey == "" {
			return fmt.Errorf("AI_PROVIDER=anthropic needs AI_API_KEY (a Claude API key)")
		}
	case ProviderOpenAICompatible:
		if c.BaseURL == "" {
			return fmt.Errorf("AI_PROVIDER=openai-compatible needs AI_BASE_URL, e.g. http://127.0.0.1:11434/v1 for Ollama")
		}
		if c.Model == "" {
			return fmt.Errorf("AI_PROVIDER=openai-compatible needs AI_MODEL, the model name your server expects")
		}
	case ProviderMock:
		if !c.AllowMock {
			return fmt.Errorf("AI_PROVIDER=mock is for automated tests only: it answers with canned data and never calls a model. It also needs AI_ALLOW_MOCK=1; for real AI use anthropic or openai-compatible")
		}
	default:
		return fmt.Errorf("AI_PROVIDER must be anthropic or openai-compatible (or unset to turn AI off), not %q", c.Provider)
	}
	if c.BaseURL != "" {
		u, err := url.Parse(c.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("AI_BASE_URL must be an http or https URL, e.g. http://127.0.0.1:11434/v1")
		}
		if c.Provider == ProviderOpenAICompatible && c.APIKey != "" && u.Scheme == "http" && !isLoopback(u.Hostname()) {
			return fmt.Errorf("AI_BASE_URL must use https when AI_API_KEY is set, so the key is never sent in plain text (plain http is allowed for localhost, or with no key)")
		}
	}
	if c.MaxTokens < 0 {
		return fmt.Errorf("AI_MAX_TOKENS must be a positive number")
	}
	if c.Timeout < 0 {
		return fmt.Errorf("AI_TIMEOUT must be a positive duration such as 90s")
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// New returns the configured provider, or nil when AI is off.
func New(c Config) (Provider, error) {
	if err := c.Check(); err != nil {
		return nil, err
	}
	if c.MaxTokens == 0 {
		c.MaxTokens = 16000
	}
	if c.Timeout == 0 {
		c.Timeout = 120 * time.Second
	}
	switch c.Provider {
	case ProviderAnthropic:
		if c.Model == "" {
			c.Model = DefaultAnthropicModel
		}
		return newAnthropic(c), nil
	case ProviderOpenAICompatible:
		return newOpenAI(c), nil
	case ProviderMock:
		if c.Model == "" {
			c.Model = "mock"
		}
		m := NewMock(c.MockHandler)
		m.info.Model, m.info.MaxTokens, m.info.Timeout = c.Model, c.MaxTokens, c.Timeout
		return m, nil
	}
	return nil, nil
}
