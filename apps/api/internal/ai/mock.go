package ai

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// MockHandler answers one request for the mock provider.
type MockHandler func(ctx context.Context, req Request) (*Response, error)

// Mock is a provider for tests. It never touches the network: every request
// goes to its handler, and every request is recorded.
type Mock struct {
	mu      sync.Mutex
	handler MockHandler
	calls   []Request
	info    Info
}

// NewMock returns a mock that answers with handler. A nil handler replies
// "OK" to everything.
func NewMock(handler MockHandler) *Mock {
	return &Mock{handler: handler, info: Info{Provider: ProviderMock, Model: "mock", MaxTokens: 16000, Timeout: 30 * time.Second}}
}

func (m *Mock) Info() Info { return m.info }

// SetHandler replaces the handler.
func (m *Mock) SetHandler(h MockHandler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handler = h
}

// Calls returns the requests received so far.
func (m *Mock) Calls() []Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Request(nil), m.calls...)
}

func (m *Mock) Complete(ctx context.Context, req Request) (*Response, error) {
	m.mu.Lock()
	m.calls = append(m.calls, req)
	h := m.handler
	m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, AsError(err)
	}
	if h == nil {
		return &Response{Text: "OK", Stop: StopEnd}, nil
	}
	return h(ctx, req)
}

// Script returns a handler that gives the replies in order, then fails.
func Script(replies ...*Response) MockHandler {
	var mu sync.Mutex
	i := 0
	return func(context.Context, Request) (*Response, error) {
		mu.Lock()
		defer mu.Unlock()
		if i >= len(replies) {
			return nil, errors.New("mock: no more scripted replies")
		}
		r := replies[i]
		i++
		return r, nil
	}
}

// JSONReply is a reply whose text is v encoded as JSON.
func JSONReply(v any) *Response {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return &Response{Text: string(raw), Stop: StopEnd, Usage: Usage{InputTokens: 100, OutputTokens: int64(len(raw) / 4)}}
}

// ToolReply is a reply that calls one tool with input encoded as JSON.
func ToolReply(id, name string, input any) *Response {
	raw, err := json.Marshal(input)
	if err != nil {
		panic(err)
	}
	return &Response{ToolCalls: []ToolCall{{ID: id, Name: name, Input: raw}}, Stop: StopToolUse, Usage: Usage{InputTokens: 100, OutputTokens: 20}}
}
