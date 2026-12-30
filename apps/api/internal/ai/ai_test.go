package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestConfigCheck(t *testing.T) {
	cases := []struct {
		c    Config
		want string
	}{
		{Config{}, ""},
		{Config{Provider: "anthropic"}, "AI_API_KEY"},
		{Config{Provider: "anthropic", APIKey: "k"}, ""},
		{Config{Provider: "openai-compatible", Model: "m"}, "AI_BASE_URL"},
		{Config{Provider: "openai-compatible", BaseURL: "http://127.0.0.1:11434/v1"}, "AI_MODEL"},
		{Config{Provider: "openai-compatible", BaseURL: "ftp://x", Model: "m"}, "http or https"},
		{Config{Provider: "openai-compatible", BaseURL: "http://127.0.0.1:11434/v1", Model: "m"}, ""},
		{Config{Provider: "openai-compatible", BaseURL: "http://192.168.1.5:1234/v1", Model: "m"}, ""},
		{Config{Provider: "openai-compatible", BaseURL: "http://ai.example.com/v1", Model: "m", APIKey: "k"}, "must use https"},
		{Config{Provider: "openai-compatible", BaseURL: "http://localhost:1234/v1", Model: "m", APIKey: "k"}, ""},
		{Config{Provider: "mock"}, "AI_ALLOW_MOCK=1"},
		{Config{Provider: "mock", AllowMock: true}, ""},
		{Config{Provider: "gemini"}, "must be anthropic or openai-compatible"},
		{Config{Provider: "mock", AllowMock: true, Timeout: -time.Second}, "AI_TIMEOUT"},
	}
	for _, c := range cases {
		err := c.c.Check()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%+v: unexpected %v", c.c, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%+v: want error with %q, got %v", c.c, c.want, err)
		}
	}
	p, err := New(Config{})
	if err != nil || p != nil {
		t.Fatalf("unset provider should be nil, got %v %v", p, err)
	}
	// The mock refuses to start without the explicit AI_ALLOW_MOCK=1, so a
	// typo can't ship fake AI.
	if p, err := New(Config{Provider: "mock"}); err == nil || p != nil {
		t.Fatalf("mock without AllowMock must fail, got %v %v", p, err)
	}
	if p, err := New(Config{Provider: "mock", AllowMock: true}); err != nil || p.Info().Provider != ProviderMock {
		t.Fatalf("mock with AllowMock: %v %v", p, err)
	}
	p, err = New(Config{Provider: "anthropic", APIKey: "secret-key"})
	if err != nil || p.Info().Model != DefaultAnthropicModel || p.Info().Timeout != 120*time.Second {
		t.Fatalf("anthropic defaults: %+v %v", p.Info(), err)
	}
}

type schemaSample struct {
	Name  string        `json:"name" doc:"A name"`
	Kind  string        `json:"kind" enum:"a,b"`
	Color string        `json:"color" pattern:"^#[0-9A-F]{6}$"`
	Items []schemaInner `json:"items"`
	Maybe *int          `json:"maybe"`
	Skip  string        `json:"-"`
}

type schemaInner struct {
	N float64 `json:"n"`
	B bool    `json:"b"`
}

func TestSchemaFor(t *testing.T) {
	s := SchemaFor(schemaSample{})
	raw, _ := json.Marshal(s)
	got := string(raw)
	for _, want := range []string{
		`"additionalProperties":false`, `"required":["name","kind","color","items","maybe"]`,
		`"description":"A name"`, `"enum":["a","b"]`, `"pattern":"^#[0-9A-F]{6}$"`,
		`"type":["integer","null"]`, `"n":{"type":"number"}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("schema missing %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Skip") {
		t.Error("json:\"-\" field should be left out")
	}
}

func TestLoadSkills(t *testing.T) {
	fsys := fstest.MapFS{
		"skills/one/SKILL.md":       {Data: []byte("---\nname: one\ndescription: First skill.\n---\nDo things.\n")},
		"skills/one/reference.json": {Data: []byte(`{"a":1}`)},
		"skills/two/SKILL.md":       {Data: []byte("---\nname: two\ndescription: Second.\n---\nMore.\n")},
	}
	skills, err := LoadSkills(fsys, "skills")
	if err != nil {
		t.Fatal(err)
	}
	picked, err := skills.Pick("one")
	if err != nil || len(picked) != 1 || len(picked[0].References) != 1 {
		t.Fatalf("pick: %+v %v", picked, err)
	}
	prompt := SystemPrompt("Base rules.", picked)
	for _, want := range []string{"Base rules.", `<skill name="one">`, "Do things.", `<reference file="reference.json">`} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if _, err := skills.Pick("missing"); err == nil {
		t.Error("picking an unknown skill should fail")
	}
	bad := fstest.MapFS{"skills/x/SKILL.md": {Data: []byte("---\nname: y\ndescription: d\n---\n")}}
	if _, err := LoadSkills(bad, "skills"); err == nil {
		t.Error("a name that doesn't match the folder should fail")
	}
	nodesc := fstest.MapFS{"skills/x/SKILL.md": {Data: []byte("---\nname: x\n---\nbody")}}
	if _, err := LoadSkills(nodesc, "skills"); err == nil {
		t.Error("a missing description should fail")
	}
}

type addInput struct {
	A int `json:"a"`
	B int `json:"b"`
}

func TestRunTools(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register(NewTool("add", "Adds.", func(_ context.Context, in addInput) (any, error) {
		return map[string]int{"sum": in.A + in.B}, nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(NewTool("add", "Again.", func(_ context.Context, in addInput) (any, error) { return nil, nil })); err == nil {
		t.Error("duplicate tool names should be rejected")
	}
	m := NewMock(Script(
		ToolReply("t1", "add", addInput{2, 3}),
		ToolReply("t2", "add", map[string]any{"a": 1, "c": 9}), // unknown field: tool error goes back to the model
		&Response{Text: "5", Stop: StopEnd},
	))
	res, tr, err := RunTools(context.Background(), m, Request{Messages: []Message{{Role: RoleUser, Text: "2+3?"}}}, reg, 5)
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "5" || tr.Steps != 3 {
		t.Fatalf("res %q steps %d", res.Text, tr.Steps)
	}
	calls := m.Calls()
	if len(calls[1].Tools) != 1 || calls[1].Messages[2].ToolResults[0].Content != `{"sum":5}` {
		t.Fatalf("tool result not sent back: %+v", calls[1].Messages)
	}
	if r := calls[2].Messages[4].ToolResults[0]; !r.IsError {
		t.Fatalf("bad tool input should be an error result: %+v", r)
	}

	loop := NewMock(func(context.Context, Request) (*Response, error) { return ToolReply("x", "add", addInput{}), nil })
	if _, _, err := RunTools(context.Background(), loop, Request{}, reg, 2); err == nil {
		t.Error("a tool loop that never ends should stop at maxSteps")
	}
}

func TestAnthropicAdapter(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		if r.Header.Get("Authorization") != "Bearer secret-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key secret-key"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5",
			"content":[{"type":"text","text":"{\"ok\":true}"},{"type":"tool_use","id":"toolu_1","name":"lookup","input":{"q":"x"}}],
			"stop_reason":"tool_use","usage":{"input_tokens":11,"output_tokens":7}}`))
	}))
	defer srv.Close()
	p, err := New(Config{Provider: "anthropic", APIKey: "secret-key", BaseURL: srv.URL, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Complete(context.Background(), Request{
		System:   "sys",
		Messages: []Message{{Role: RoleUser, Text: "hi"}},
		Tools: []ToolSpec{{Name: "lookup", Description: "d", Schema: SchemaFor(struct {
			Q string `json:"q"`
		}{})}},
		Output: &OutputSchema{Name: "o", Schema: SchemaFor(struct {
			OK bool `json:"ok"`
		}{})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != `{"ok":true}` || len(res.ToolCalls) != 1 || string(res.ToolCalls[0].Input) != `{"q":"x"}` || res.Stop != StopToolUse || res.Usage.InputTokens != 11 {
		t.Fatalf("response: %+v", res)
	}
	if body["model"] != DefaultAnthropicModel || body["output_config"] == nil || body["tools"] == nil {
		t.Fatalf("request body: %v", body)
	}
	if body["cache_control"] == nil {
		t.Fatal("a tool loop should cache the conversation")
	}
	body = nil
	if _, err := p.Complete(context.Background(), Request{System: "sys", Messages: []Message{{Role: RoleUser, Text: "hi"}}}); err != nil {
		t.Fatal(err)
	}
	if body["cache_control"] != nil || !strings.Contains(fmt.Sprint(body["system"]), "cache_control") {
		t.Fatalf("a one-off request caches only the system prompt: %v", body)
	}
	limit := statusError(http.StatusBadRequest, "400 You have reached your specified API usage limits.")
	if limit.Kind != ErrRateLimit || !strings.Contains(limit.Message, "spending limit") {
		t.Fatalf("usage limit error: %+v", limit)
	}

	bad, _ := New(Config{Provider: "anthropic", APIKey: "wrong-key-123", BaseURL: srv.URL, Timeout: 5 * time.Second})
	_, err = bad.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	var ae *Error
	if !errors.As(err, &ae) || ae.Kind != ErrAuth || !strings.Contains(ae.Message, "AI_API_KEY") || strings.Contains(ae.Message, "wrong-key-123") {
		t.Fatalf("auth error: %v", err)
	}
}

func TestOpenAIAdapter(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		if a := r.Header.Get("Authorization"); a != "" && a != "Bearer local-key" {
			t.Errorf("unexpected Authorization header %q", a)
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(raw), "use the tool") {
			_, _ = w.Write([]byte(`{"id":"c2","object":"chat.completion","created":1,"model":"local","choices":[{"index":0,
				"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"x\"}"}}]},
				"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"c1","object":"chat.completion","created":1,"model":"local","choices":[{"index":0,
			"message":{"role":"assistant","content":"{\"ok\":true}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
	}))
	defer srv.Close()
	p, err := New(Config{Provider: "openai-compatible", Model: "local", BaseURL: srv.URL + "/v1", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if p.Info().BaseURLHost != strings.TrimPrefix(srv.URL, "http://") {
		t.Errorf("base URL host: %q", p.Info().BaseURLHost)
	}
	res, err := p.Complete(context.Background(), Request{System: "sys", Messages: []Message{{Role: RoleUser, Text: "hi"}},
		Output: &OutputSchema{Name: "o", Schema: SchemaFor(struct {
			OK bool `json:"ok"`
		}{})}})
	if err != nil || res.Text != `{"ok":true}` || res.Stop != StopEnd || res.Usage.OutputTokens != 2 {
		t.Fatalf("text: %+v %v", res, err)
	}
	if body["response_format"] == nil || body["model"] != "local" {
		t.Fatalf("request body: %v", body)
	}
	res, err = p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "use the tool"}},
		Tools: []ToolSpec{{Name: "lookup", Description: "d", Schema: SchemaFor(struct {
			Q string `json:"q"`
		}{})}}})
	if err != nil || len(res.ToolCalls) != 1 || res.ToolCalls[0].Name != "lookup" || res.Stop != StopToolUse {
		t.Fatalf("tools: %+v %v", res, err)
	}
	keyed, err := New(Config{Provider: "openai-compatible", Model: "local", APIKey: "local-key", BaseURL: srv.URL + "/v1", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keyed.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); err != nil {
		t.Fatalf("keyed loopback request: %v", err)
	}
}

func TestMockHonoursCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	_, err := NewMock(nil).Complete(ctx, Request{})
	if ae := AsError(err); ae.Kind != ErrTimeout {
		t.Fatalf("want timeout, got %v", err)
	}
}
