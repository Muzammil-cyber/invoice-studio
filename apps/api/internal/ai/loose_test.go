package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestExtractJSON(t *testing.T) {
	cases := map[string]string{
		`{"a":1}`:                              `{"a":1}`,
		"```json\n{\"a\":1}\n```":              `{"a":1}`,
		"```\n{\"a\":1}\n```":                  `{"a":1}`,
		"Here it is:\n{\"a\":{\"b\":2}}\nDone": `{"a":{"b":2}}`,
		"no json here":                         "no json here",
		"{broken":                              "{broken",
	}
	for in, want := range cases {
		if got := extractJSON(in); got != want {
			t.Errorf("extractJSON(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTooComplexForStrict(t *testing.T) {
	for _, msg := range []string{
		"400 The compiled grammar is too large, which would cause performance issues. Simplify your tool schemas or reduce the number of strict tools.",
		"Schema is too complex for compilation.",
	} {
		if !tooComplexForStrict(msg) {
			t.Errorf("not recognised: %q", msg)
		}
	}
	if tooComplexForStrict("400 messages: field required") {
		t.Error("unrelated 400 treated as a schema limit")
	}
}

// fakeAnthropic refuses any request with strict schemas the way the API does
// when they are too large, and records every request body.
func fakeAnthropic(t *testing.T) (*httptest.Server, func() []map[string]any) {
	t.Helper()
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		strict := body["output_config"] != nil || strings.Contains(string(raw), `"strict":true`)
		if strict {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"The compiled grammar is too large, which would cause performance issues. Simplify your tool schemas or reduce the number of strict tools."}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5",
			"content":[{"type":"text","text":"` + "```json\\n{\\\"ok\\\":true}\\n```" + `"}],
			"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":3}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []map[string]any { mu.Lock(); defer mu.Unlock(); return append([]map[string]any(nil), bodies...) }
}

func okSchema() *OutputSchema {
	return &OutputSchema{Name: "big", Schema: SchemaFor(struct {
		OK bool `json:"ok"`
	}{})}
}

func TestAnthropicFallsBackWhenSchemaTooLarge(t *testing.T) {
	srv, bodies := fakeAnthropic(t)
	p, err := New(Config{Provider: "anthropic", APIKey: "secret-key", BaseURL: srv.URL, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	req := Request{System: "sys", Messages: []Message{{Role: RoleUser, Text: "hi"}}, Output: okSchema()}

	res, err := p.Complete(context.Background(), req)
	if err != nil {
		t.Fatalf("expected the loose retry to succeed: %v", err)
	}
	if res.Text != `{"ok":true}` {
		t.Fatalf("code fences not removed: %q", res.Text)
	}
	got := bodies()
	if len(got) != 2 {
		t.Fatalf("want one strict attempt and one loose retry, got %d requests", len(got))
	}
	if got[1]["output_config"] != nil {
		t.Fatal("the retry still asked for strict output")
	}
	if sys, _ := json.Marshal(got[1]["system"]); !strings.Contains(string(sys), "output_format") || !strings.Contains(string(sys), `\"ok\"`) {
		t.Fatalf("the retry's instructions don't carry the schema: %s", sys)
	}

	// The provider remembers: the next request of this shape goes loose at once.
	if _, err := p.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if n := len(bodies()); n != 3 {
		t.Fatalf("want a single loose request the second time, got %d requests in total", n)
	}
}

func TestLooseOutputSkipsStrictAttempt(t *testing.T) {
	srv, bodies := fakeAnthropic(t)
	p, _ := New(Config{Provider: "anthropic", APIKey: "secret-key", BaseURL: srv.URL, Timeout: 5 * time.Second})
	o := okSchema()
	o.Loose = true
	if _, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}, Output: o}); err != nil {
		t.Fatal(err)
	}
	if n := len(bodies()); n != 1 {
		t.Fatalf("a loose schema should need one request, got %d", n)
	}
}

func TestOpenAIFallsBackWhenSchemaRefused(t *testing.T) {
	var mu sync.Mutex
	var formats []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		formats = append(formats, body["response_format"])
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if body["response_format"] != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format json_schema is not supported by this model","type":"invalid_request_error"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"c1","object":"chat.completion","created":1,"model":"local","choices":[{"index":0,
			"message":{"role":"assistant","content":"Sure: {\"ok\":true}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
	}))
	defer srv.Close()
	p, _ := New(Config{Provider: "openai-compatible", Model: "local", BaseURL: srv.URL + "/v1", Timeout: 5 * time.Second})
	res, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}, Output: okSchema()})
	if err != nil || res.Text != `{"ok":true}` {
		t.Fatalf("loose retry: %+v %v", res, err)
	}
	if len(formats) != 2 || formats[1] != nil {
		t.Fatalf("want a strict attempt then a loose one, got %v", formats)
	}
}
