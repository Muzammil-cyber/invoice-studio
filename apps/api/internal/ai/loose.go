package ai

import (
	"encoding/json"
	"strings"
	"sync"
)

// Strict structured output (and strict tools) make the provider enforce a
// schema while the model writes. Providers cap how complex such a schema may
// be: Claude 5.5 models refuse large ones ("compiled grammar is too large",
// "schema is too complex"), and the limits count every strict schema in the
// request together. Large schemas (an invoice design) therefore go "loose":
// the schema is given to the model as instructions, and the caller validates
// the reply as it does anyway (every feature checks the output and retries
// once with the problems listed). Loose mode is chosen up front with
// OutputSchema.Loose, or after the provider refuses a strict request.

// looseMemo remembers which request shapes a provider refused to compile, so
// later requests of that shape skip the doomed strict attempt.
type looseMemo struct{ m sync.Map }

func (l *looseMemo) known(key string) bool { _, ok := l.m.Load(key); return ok }
func (l *looseMemo) remember(key string)   { l.m.Store(key, struct{}{}) }

// shapeKey names a request's strict schemas: its output schema and its tools.
func shapeKey(req Request) string {
	var b strings.Builder
	if req.Output != nil {
		b.WriteString(req.Output.Name)
	}
	for _, t := range req.Tools {
		b.WriteByte('|')
		b.WriteString(t.Name)
	}
	return b.String()
}

// wantsLoose reports whether a request should skip strict enforcement.
func wantsLoose(req Request, memo *looseMemo) bool {
	return (req.Output != nil && req.Output.Loose) || memo.known(shapeKey(req))
}

// tooComplexForStrict recognizes a provider refusing to compile a strict schema.
func tooComplexForStrict(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range []string{
		"grammar is too large", "schema is too complex", "too complex for compilation",
		"reduce the number of strict tools", "optional parameters", "parameters with union types",
		"strict tools per request",
	} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

// looseInstructions is appended to the system prompt when the schema isn't enforced.
func looseInstructions(o *OutputSchema) string {
	schema, _ := json.Marshal(o.Schema)
	return "\n\n<output_format>\nReply with one JSON object and nothing else: no prose and no code fences. " +
		"It must match this JSON Schema exactly (every required property present, no other properties):\n" +
		string(schema) + "\n</output_format>"
}

// extractJSON returns the JSON object in a loose reply, dropping code fences or
// text around it. A reply with no object comes back unchanged, so the caller's
// own check reports it.
func extractJSON(text string) string {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "```") {
		t = strings.TrimPrefix(t, "```json")
		t = strings.TrimPrefix(t, "```")
		t = strings.TrimSuffix(strings.TrimSpace(t), "```")
		t = strings.TrimSpace(t)
	}
	if json.Valid([]byte(t)) {
		return t
	}
	start, end := strings.IndexByte(t, '{'), strings.LastIndexByte(t, '}')
	if start >= 0 && end > start && json.Valid([]byte(t[start:end+1])) {
		return t[start : end+1]
	}
	return text
}
