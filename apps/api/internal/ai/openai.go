package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
	"github.com/openai/openai-go/v4/shared"
)

// openAIProvider talks to any server that implements the OpenAI chat
// completions API (OpenAI itself, Ollama, vLLM, LM Studio, OpenRouter…)
// through the official openai-go SDK pointed at AI_BASE_URL.
type openAIProvider struct {
	client openai.Client
	info   Info
	key    string
	loose  looseMemo
}

func newOpenAI(c Config) *openAIProvider {
	opts := []option.RequestOption{
		option.WithBaseURL(c.BaseURL),
		option.WithRequestTimeout(c.Timeout),
		option.WithMaxRetries(1),
		// The SDK only sends credentials over HTTPS; this also allows plain
		// HTTP to localhost (Ollama, LM Studio). Config.Check refuses a key
		// with a remote http:// URL.
		option.WithUnsafeAllowHTTP(),
	}
	if c.APIKey != "" {
		opts = append(opts, option.WithAPIKey(c.APIKey))
	} else {
		// No key: send no Authorization header at all (local servers don't
		// need one), so plain HTTP on the local network works too.
		opts = append(opts, option.WithAPIKey("none"), option.WithHeaderDel("Authorization"))
	}
	return &openAIProvider{
		client: openai.NewClient(opts...),
		info:   Info{Provider: ProviderOpenAICompatible, Model: c.Model, BaseURLHost: hostOf(c.BaseURL), MaxTokens: c.MaxTokens, Timeout: c.Timeout},
		key:    c.APIKey,
	}
}

func (p *openAIProvider) Info() Info { return p.info }

func (p *openAIProvider) Complete(ctx context.Context, req Request) (*Response, error) {
	loose := wantsLoose(req, &p.loose)
	out, err := p.complete(ctx, req, loose)
	if err != nil && !loose {
		// The server refused the strict schemas (too complex, or strict mode
		// unsupported): retry once with the schema as instructions.
		var apiErr *openai.Error
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest &&
			(tooComplexForStrict(openAIErrorText(apiErr)) || strings.Contains(strings.ToLower(openAIErrorText(apiErr)), "json_schema")) {
			p.loose.remember(shapeKey(req))
			out, err = p.complete(ctx, req, true)
		}
	}
	if err != nil {
		return nil, p.mapError(ctx, err)
	}
	return out, nil
}

func (p *openAIProvider) complete(ctx context.Context, req Request, loose bool) (*Response, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = p.info.MaxTokens
	}
	params := openai.ChatCompletionNewParams{
		Model:     shared.ChatModel(p.info.Model),
		MaxTokens: openai.Int(int64(maxTokens)),
	}
	system := req.System
	if loose && req.Output != nil {
		system += looseInstructions(req.Output)
	}
	if system != "" {
		params.Messages = append(params.Messages, openai.SystemMessage(system))
	}
	for _, m := range req.Messages {
		params.Messages = append(params.Messages, openAIMessages(m)...)
	}
	for _, t := range req.Tools {
		params.Tools = append(params.Tools, openai.ChatCompletionToolUnionParam{OfFunction: &openai.ChatCompletionFunctionToolParam{
			Function: shared.FunctionDefinitionParam{
				Name:        t.Name,
				Description: openai.String(t.Description),
				Parameters:  shared.FunctionParameters(t.Schema),
				Strict:      openai.Bool(!loose),
			},
		}})
	}
	if req.Output != nil && !loose {
		params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
			JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{Name: req.Output.Name, Schema: req.Output.Schema, Strict: openai.Bool(true)},
		}}
	}

	res, err := p.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(res.Choices) == 0 {
		return nil, newError(ErrBadOutput, "The AI provider returned an empty reply. Try again.")
	}
	choice := res.Choices[0]
	out := &Response{
		Text:  choice.Message.Content,
		Usage: Usage{InputTokens: res.Usage.PromptTokens, OutputTokens: res.Usage.CompletionTokens},
	}
	if loose && req.Output != nil {
		out.Text = extractJSON(out.Text)
	}
	for _, tc := range choice.Message.ToolCalls {
		if tc.Type != "" && tc.Type != "function" {
			continue
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Input: json.RawMessage(tc.Function.Arguments)})
	}
	switch {
	case choice.Message.Refusal != "":
		out.Stop = StopRefusal
	case len(out.ToolCalls) > 0 || choice.FinishReason == "tool_calls":
		out.Stop = StopToolUse
	case choice.FinishReason == "length":
		out.Stop = StopMaxTokens
	default:
		out.Stop = StopEnd
	}
	return out, nil
}

func openAIMessages(m Message) []openai.ChatCompletionMessageParamUnion {
	if m.Role == RoleAssistant {
		a := openai.ChatCompletionAssistantMessageParam{}
		if m.Text != "" {
			a.Content = openai.ChatCompletionAssistantMessageParamContentUnion{OfString: openai.String(m.Text)}
		}
		for _, c := range m.ToolCalls {
			a.ToolCalls = append(a.ToolCalls, openai.ChatCompletionMessageToolCallUnionParam{OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
				ID:       c.ID,
				Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{Name: c.Name, Arguments: string(c.Input)},
			}})
		}
		return []openai.ChatCompletionMessageParamUnion{{OfAssistant: &a}}
	}
	var out []openai.ChatCompletionMessageParamUnion
	for _, r := range m.ToolResults {
		out = append(out, openai.ToolMessage(r.Content, r.CallID))
	}
	if m.Text != "" {
		out = append(out, openai.UserMessage(m.Text))
	}
	return out
}

func (p *openAIProvider) mapError(ctx context.Context, err error) error {
	var own *Error
	if errors.As(err, &own) {
		return own // already ours (e.g. an empty reply)
	}
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return newError(ErrTimeout, "The AI provider did not answer in time. Try again, or raise AI_TIMEOUT.")
	}
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		return statusError(apiErr.StatusCode, redact(openAIErrorText(apiErr), p.key))
	}
	return newError(ErrUnavailable, "The AI provider could not be reached at %s. Check AI_BASE_URL and that the server is running. (%s)", p.info.BaseURLHost, redact(err.Error(), p.key))
}

// openAIErrorText is the SDK's status line plus the server's own message,
// which the SDK's Error() leaves out.
func openAIErrorText(e *openai.Error) string {
	if e.Message == "" {
		return e.Error()
	}
	return e.Error() + ": " + e.Message
}
