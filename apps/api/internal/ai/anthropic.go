package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// anthropicProvider talks to the Claude API through the official SDK.
type anthropicProvider struct {
	client anthropic.Client
	info   Info
	key    string
	loose  looseMemo
}

func newAnthropic(c Config) *anthropicProvider {
	opts := []option.RequestOption{
		option.WithAPIKey(c.APIKey),
		option.WithRequestTimeout(c.Timeout),
		option.WithMaxRetries(1),
	}
	if c.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(c.BaseURL))
	}
	return &anthropicProvider{
		client: anthropic.NewClient(opts...),
		info:   Info{Provider: ProviderAnthropic, Model: c.Model, BaseURLHost: hostOf(c.BaseURL), MaxTokens: c.MaxTokens, Timeout: c.Timeout},
		key:    c.APIKey,
	}
}

func (p *anthropicProvider) Info() Info { return p.info }

func (p *anthropicProvider) Complete(ctx context.Context, req Request) (*Response, error) {
	loose := wantsLoose(req, &p.loose)
	out, err := p.complete(ctx, req, loose)
	if err != nil && !loose {
		// The provider refused to compile the strict schemas: retry once with
		// the schema as instructions, and skip the strict attempt from now on.
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest && tooComplexForStrict(apiErr.Error()) {
			p.loose.remember(shapeKey(req))
			out, err = p.complete(ctx, req, true)
		}
	}
	if err != nil {
		return nil, p.mapError(ctx, err)
	}
	return out, nil
}

func (p *anthropicProvider) complete(ctx context.Context, req Request, loose bool) (*Response, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = p.info.MaxTokens
	}
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(p.info.Model),
		MaxTokens: int64(maxTokens),
		Messages:  make([]anthropic.MessageParam, 0, len(req.Messages)),
	}
	system := req.System
	if loose && req.Output != nil {
		system += looseInstructions(req.Output)
	}
	if system != "" {
		// The system prompt (base instructions + skills) is the same for every
		// request of a feature, so cache it.
		params.System = []anthropic.TextBlockParam{{Text: system, CacheControl: anthropic.NewCacheControlEphemeralParam()}}
	}
	for _, m := range req.Messages {
		params.Messages = append(params.Messages, anthropicMessage(m))
	}
	// A tool loop resends the whole conversation each turn, so let the API keep
	// a second breakpoint at its end. One-off requests don't get one: a cache
	// write costs extra and nothing would read it back.
	if len(req.Tools) > 0 {
		params.CacheControl = anthropic.NewCacheControlEphemeralParam()
	}
	for _, t := range req.Tools {
		props, required, extra := splitObjectSchema(t.Schema)
		params.Tools = append(params.Tools, anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{
			Name:        t.Name,
			Description: anthropic.String(t.Description),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: props, Required: required, ExtraFields: extra},
			Strict:      anthropic.Bool(!loose),
		}})
	}
	if req.Output != nil && !loose {
		params.OutputConfig = anthropic.OutputConfigParam{Format: anthropic.JSONOutputFormatParam{Schema: req.Output.Schema}}
	}

	msg, err := p.client.Messages.New(ctx, params)
	if err != nil {
		return nil, err
	}
	out := &Response{
		Raw:   msg.ToParam(),
		Usage: Usage{InputTokens: msg.Usage.InputTokens + msg.Usage.CacheReadInputTokens + msg.Usage.CacheCreationInputTokens, OutputTokens: msg.Usage.OutputTokens},
	}
	for _, block := range msg.Content {
		switch b := block.AsAny().(type) {
		case anthropic.TextBlock:
			out.Text += b.Text
		case anthropic.ToolUseBlock:
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: b.ID, Name: b.Name, Input: json.RawMessage(b.JSON.Input.Raw())})
		}
	}
	if loose && req.Output != nil {
		out.Text = extractJSON(out.Text)
	}
	switch msg.StopReason {
	case anthropic.StopReasonToolUse:
		out.Stop = StopToolUse
	case anthropic.StopReasonMaxTokens, anthropic.StopReasonModelContextWindowExceeded:
		out.Stop = StopMaxTokens
	case anthropic.StopReasonRefusal:
		out.Stop = StopRefusal
	default:
		out.Stop = StopEnd
	}
	return out, nil
}

func anthropicMessage(m Message) anthropic.MessageParam {
	if m.Role == RoleAssistant {
		if raw, ok := m.Raw.(anthropic.MessageParam); ok {
			return raw // thinking and tool-use blocks exactly as received
		}
		var blocks []anthropic.ContentBlockParamUnion
		if m.Text != "" {
			blocks = append(blocks, anthropic.NewTextBlock(m.Text))
		}
		for _, c := range m.ToolCalls {
			blocks = append(blocks, anthropic.NewToolUseBlock(c.ID, c.Input, c.Name))
		}
		return anthropic.NewAssistantMessage(blocks...)
	}
	var blocks []anthropic.ContentBlockParamUnion
	for _, r := range m.ToolResults {
		blocks = append(blocks, anthropic.NewToolResultBlock(r.CallID, r.Content, r.IsError))
	}
	if m.Text != "" {
		blocks = append(blocks, anthropic.NewTextBlock(m.Text))
	}
	return anthropic.NewUserMessage(blocks...)
}

// splitObjectSchema splits an object schema into the pieces the SDK's tool
// input schema takes.
func splitObjectSchema(s map[string]any) (any, []string, map[string]any) {
	extra := map[string]any{}
	var props any
	var required []string
	for k, v := range s {
		switch k {
		case "type":
		case "properties":
			props = v
		case "required":
			if r, ok := v.([]string); ok {
				required = r
			}
		default:
			extra[k] = v
		}
	}
	return props, required, extra
}

func (p *anthropicProvider) mapError(ctx context.Context, err error) error {
	var own *Error
	if errors.As(err, &own) {
		return own // already ours (e.g. an empty reply)
	}
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return newError(ErrTimeout, "The AI provider did not answer in time. Try again, or raise AI_TIMEOUT.")
	}
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		return statusError(apiErr.StatusCode, redact(apiErr.Error(), p.key))
	}
	return newError(ErrUnavailable, "The AI provider could not be reached: %s", redact(err.Error(), p.key))
}

// statusError turns an HTTP status from a provider into an Error with advice.
func statusError(status int, detail string) *Error {
	switch {
	case strings.Contains(detail, "usage limits") || strings.Contains(detail, "credit balance is too low") ||
		strings.Contains(detail, "insufficient_quota") || status == http.StatusPaymentRequired:
		// Reported as a 400 or 429, but nothing is wrong with the request or the model.
		return newError(ErrBilling, "Your AI provider account has reached its spending limit or has no credit. Check the limits in the provider's console. Details: %s", truncate(detail, 300))
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return newError(ErrAuth, "The AI provider rejected the API key. Check AI_API_KEY on the server.")
	case status == http.StatusNotFound:
		return newError(ErrBadRequest, "The AI provider doesn't know this model or address. Check AI_MODEL and AI_BASE_URL.")
	case status == http.StatusTooManyRequests:
		return newError(ErrRateLimit, "The AI provider is rate limiting requests. Wait a moment and try again.")
	case status >= 400 && status < 500:
		return newError(ErrBadRequest, "The AI provider refused the request (%d). Check AI_MODEL supports this feature. Details: %s", status, truncate(detail, 300))
	default:
		return newError(ErrUnavailable, "The AI provider had a problem (%d). Try again in a moment.", status)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
