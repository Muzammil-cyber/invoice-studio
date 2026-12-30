// Package ai is Invoice Studio's provider-neutral AI layer: one Provider
// interface with two real adapters (Anthropic and OpenAI-compatible) and a
// mock for tests, JSON Schemas generated from Go structs for structured
// output, app-owned skills loaded into the system prompt, and a registry of
// read-only tools the model may call.
//
// Nothing in this package can change data. Features (internal/assistant)
// decide what is sent and check what comes back; this package only talks to
// the provider.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Provider names accepted in AI_PROVIDER.
const (
	ProviderAnthropic        = "anthropic"
	ProviderOpenAICompatible = "openai-compatible"
	// ProviderMock is for automated tests only: it never calls a network
	// service and answers with fixed, rule-abiding outputs.
	ProviderMock = "mock"
)

// Info describes the configured provider. It never contains the API key.
type Info struct {
	Provider    string
	Model       string
	BaseURLHost string // host[:port] only; empty for the provider's default endpoint
	MaxTokens   int
	Timeout     time.Duration
}

// Provider sends one request to a model and returns its reply.
type Provider interface {
	Info() Info
	Complete(ctx context.Context, req Request) (*Response, error)
}

// Role of a message in a conversation.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Message is one turn. Assistant turns may carry tool calls; the user turn
// after them carries the results. Input is text only: Invoice Studio never
// sends images to a model.
type Message struct {
	Role        Role         `json:"role"`
	Text        string       `json:"text,omitempty"`
	ToolCalls   []ToolCall   `json:"toolCalls,omitempty"`
	ToolResults []ToolResult `json:"toolResults,omitempty"`
	// Raw is the adapter's own copy of an assistant turn (for example with
	// thinking blocks that must be sent back unchanged). Adapters use it when
	// it is theirs and ignore it otherwise. It is never logged.
	Raw any `json:"-"`
}

// ToolCall is the model asking to run a tool.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ToolResult answers a ToolCall. Content is JSON (or an error message).
type ToolResult struct {
	CallID  string `json:"callId"`
	Name    string `json:"name"`
	Content string `json:"content"`
	IsError bool   `json:"isError,omitempty"`
}

// ToolSpec is a tool offered to the model.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"-"`
}

// OutputSchema asks for a JSON reply that matches Schema.
type OutputSchema struct {
	Name   string         `json:"name"`
	Schema map[string]any `json:"-"`
	// Loose skips provider-side enforcement for a schema too large for it
	// (see loose.go): the schema goes in the instructions and the caller
	// validates the reply, as every feature does anyway.
	Loose bool `json:"-"`
}

// Request is one call to the model.
type Request struct {
	System    string
	Messages  []Message
	Tools     []ToolSpec
	Output    *OutputSchema
	MaxTokens int // 0 = the provider's configured default
}

// StopReason says why the model stopped.
type StopReason string

const (
	StopEnd       StopReason = "end"
	StopToolUse   StopReason = "tool_use"
	StopMaxTokens StopReason = "max_tokens"
	StopRefusal   StopReason = "refusal"
)

// Usage counts tokens, when the provider reports them.
type Usage struct {
	InputTokens  int64 `json:"inputTokens"`
	OutputTokens int64 `json:"outputTokens"`
}

// Add returns the sum of two usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{InputTokens: u.InputTokens + o.InputTokens, OutputTokens: u.OutputTokens + o.OutputTokens}
}

// Response is the model's reply.
type Response struct {
	Text      string
	ToolCalls []ToolCall
	Stop      StopReason
	Usage     Usage
	// Raw is the assistant turn in the adapter's own form, to send back in a
	// tool loop (see Message.Raw).
	Raw any
}

// Message returns the reply as an assistant message for the next request.
func (r *Response) Message() Message {
	return Message{Role: RoleAssistant, Text: r.Text, ToolCalls: r.ToolCalls, Raw: r.Raw}
}

// ErrorKind classifies provider failures so the API can pick a status and a
// helpful message.
type ErrorKind string

const (
	ErrTimeout     ErrorKind = "timeout"
	ErrAuth        ErrorKind = "auth"
	ErrRateLimit   ErrorKind = "rate_limit"
	ErrBilling     ErrorKind = "billing"
	ErrRefused     ErrorKind = "refused"
	ErrBadRequest  ErrorKind = "bad_request"
	ErrUnavailable ErrorKind = "unavailable"
	ErrBadOutput   ErrorKind = "bad_output"
)

// Error is a provider failure with a message that is safe to show and log:
// it never contains the API key.
type Error struct {
	Kind    ErrorKind
	Message string
}

func (e *Error) Error() string { return e.Message }

// ErrNotConfigured means AI_PROVIDER is unset.
var ErrNotConfigured = errors.New("AI is not configured on this server")

func newError(kind ErrorKind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

// AsError returns err as a *Error, wrapping unknown errors as unavailable.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newError(ErrTimeout, "The AI provider did not answer in time. Try again, or raise AI_TIMEOUT.")
	}
	return newError(ErrUnavailable, "The AI provider could not be reached: %s", err.Error())
}

// redact removes a secret from text before it is shown or stored.
func redact(text, secret string) string {
	if secret == "" || len(secret) < 4 {
		return text
	}
	return strings.ReplaceAll(text, secret, "[redacted]")
}

// hostOf returns the host[:port] of a URL, or "" when it can't be parsed.
func hostOf(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}
