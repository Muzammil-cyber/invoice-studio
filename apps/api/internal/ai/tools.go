package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
)

// Tool is a read-only function the model may call. Tools never change data:
// they look things up and return JSON.
type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
	// Run gets the model's input (already checked to be a JSON object) and
	// returns a JSON-encodable result. Errors are shown to the model, so they
	// should say how to call the tool correctly.
	Run func(ctx context.Context, input json.RawMessage) (any, error)
}

// NewTool builds a Tool whose input schema comes from the struct In.
func NewTool[In any](name, description string, run func(ctx context.Context, in In) (any, error)) Tool {
	var zero In
	return Tool{
		Name:        name,
		Description: description,
		Schema:      SchemaFor(zero),
		Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var in In
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&in); err != nil {
				return nil, fmt.Errorf("the input doesn't match the tool's schema: %v", err)
			}
			return run(ctx, in)
		},
	}
}

// Registry is a set of tools. Features register their tools at start-up;
// later features (accounts, transactions, expenses) add theirs the same way.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{tools: map[string]Tool{}} }

// Register adds tools, failing on a duplicate name.
func (r *Registry) Register(tools ...Tool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range tools {
		if _, dup := r.tools[t.Name]; dup {
			return fmt.Errorf("tool %q is already registered", t.Name)
		}
		r.tools[t.Name] = t
	}
	return nil
}

// Specs lists the tools for a request, sorted by name so prompts are stable.
func (r *Registry) Specs() []ToolSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ToolSpec, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, ToolSpec{Name: t.Name, Description: t.Description, Schema: t.Schema})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get returns a tool by name.
func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

// Call runs one tool call and returns its result for the model.
func (r *Registry) Call(ctx context.Context, c ToolCall) ToolResult {
	res := ToolResult{CallID: c.ID, Name: c.Name}
	t, ok := r.Get(c.Name)
	if !ok {
		res.IsError, res.Content = true, fmt.Sprintf("There is no tool named %q.", c.Name)
		return res
	}
	input := c.Input
	if len(bytes.TrimSpace(input)) == 0 {
		input = json.RawMessage("{}")
	}
	out, err := t.Run(ctx, input)
	if err != nil {
		res.IsError, res.Content = true, err.Error()
		return res
	}
	raw, err := json.Marshal(out)
	if err != nil {
		res.IsError, res.Content = true, "The tool's result could not be encoded."
		return res
	}
	res.Content = string(raw)
	return res
}

// Transcript records a tool loop for the audit log.
type Transcript struct {
	Messages []Message
	Usage    Usage
	Steps    int
}

// RunTools sends req, runs the tools the model asks for, and repeats until
// the model answers without calling a tool or maxSteps requests were made.
// The final response is returned with the whole conversation.
func RunTools(ctx context.Context, p Provider, req Request, tools *Registry, maxSteps int) (*Response, Transcript, error) {
	req.Tools = tools.Specs()
	tr := Transcript{Messages: append([]Message(nil), req.Messages...)}
	for tr.Steps < maxSteps {
		req.Messages = tr.Messages
		res, err := p.Complete(ctx, req)
		tr.Steps++
		if err != nil {
			return nil, tr, err
		}
		tr.Usage = tr.Usage.Add(res.Usage)
		tr.Messages = append(tr.Messages, res.Message())
		if res.Stop != StopToolUse || len(res.ToolCalls) == 0 {
			res.Usage = tr.Usage
			return res, tr, nil
		}
		results := make([]ToolResult, len(res.ToolCalls))
		for i, c := range res.ToolCalls {
			results[i] = tools.Call(ctx, c)
		}
		// All results go back in one user turn.
		tr.Messages = append(tr.Messages, Message{Role: RoleUser, ToolResults: results})
	}
	return nil, tr, newError(ErrBadOutput, "The AI used too many lookups without answering. Ask a narrower question.")
}
