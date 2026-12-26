package assistant

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/db/dbq"
)

// Outcomes recorded in ai_generations.
const (
	OutcomeOK       = "ok"
	OutcomeInvalid  = "invalid"  // output failed validation (e.g. a design with errors)
	OutcomeRejected = "rejected" // output broke a rule (e.g. changed an amount) and was thrown away
	OutcomeError    = "error"    // the provider failed
)

// exchange is one feature request to the provider, kept for the audit log.
type exchange struct {
	feature string
	base    string
	skills  []string
	req     ai.Request
	started time.Time
	res     *ai.Response
	tr      ai.Transcript
	err     error
}

// loggedRequest is what ai_generations.request stores: everything sent
// except the skill text (named instead; it ships with the app) and secrets
// (never part of a request).
type loggedRequest struct {
	Instructions string       `json:"instructions"`
	Skills       []string     `json:"skills"`
	Tools        []string     `json:"tools,omitempty"`
	OutputSchema string       `json:"outputSchema,omitempty"`
	Messages     []ai.Message `json:"messages"`
}

// call sends one request (no tools).
func (s *Service) call(ctx context.Context, feature, base string, skillNames []string, req ai.Request) *exchange {
	x := s.prepare(feature, base, skillNames, &req)
	if x.err != nil {
		return x
	}
	ctx, cancel := context.WithTimeout(ctx, s.provider.Info().Timeout)
	defer cancel()
	x.res, x.err = s.provider.Complete(ctx, req)
	x.req = req
	if x.err == nil {
		x.tr = ai.Transcript{Messages: append(append([]ai.Message{}, req.Messages...), x.res.Message()), Usage: x.res.Usage, Steps: 1}
		x.err = checkStop(x.res)
	}
	return x
}

// callTools runs a tool loop.
func (s *Service) callTools(ctx context.Context, feature, base string, skillNames []string, req ai.Request, tools *ai.Registry, maxSteps int) *exchange {
	x := s.prepare(feature, base, skillNames, &req)
	if x.err != nil {
		return x
	}
	ctx, cancel := context.WithTimeout(ctx, s.provider.Info().Timeout*2)
	defer cancel()
	x.res, x.tr, x.err = ai.RunTools(ctx, s.provider, req, tools, maxSteps)
	x.req = req
	x.req.Tools = tools.Specs()
	if x.err == nil {
		x.err = checkStop(x.res)
	}
	return x
}

func (s *Service) prepare(feature, base string, skillNames []string, req *ai.Request) *exchange {
	x := &exchange{feature: feature, base: base, skills: skillNames, req: *req, started: time.Now()}
	skills, err := s.skills.Pick(skillNames...)
	if err != nil {
		x.err = err
		return x
	}
	req.System = ai.SystemPrompt(base, skills)
	return x
}

func checkStop(r *ai.Response) error {
	switch r.Stop {
	case ai.StopRefusal:
		return &ai.Error{Kind: ai.ErrRefused, Message: "The AI model declined this request. Rephrase it and try again."}
	case ai.StopMaxTokens:
		return &ai.Error{Kind: ai.ErrBadOutput, Message: "The AI reply was cut off before it finished. Try a shorter request, or raise AI_MAX_TOKENS."}
	}
	return nil
}

// decode parses the model's JSON reply into v.
func (x *exchange) decode(v any) error {
	if x.err != nil {
		return x.err
	}
	text := strings.TrimSpace(x.res.Text)
	// Some OpenAI-compatible servers wrap JSON in a code fence.
	text = strings.TrimPrefix(strings.TrimPrefix(text, "```json"), "```")
	text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	if err := json.Unmarshal([]byte(text), v); err != nil {
		return &ai.Error{Kind: ai.ErrBadOutput, Message: "The AI reply wasn't in the expected format. Try again; if it keeps happening, the model may not support structured output."}
	}
	return nil
}

// record writes the exchange to ai_generations. It never fails the request.
func (s *Service) record(ctx context.Context, x *exchange, outcome string, output any, problem string) {
	if s.q == nil {
		return
	}
	if x.err != nil && outcome == OutcomeOK {
		outcome = OutcomeError
	}
	if problem == "" && x.err != nil {
		problem = ai.AsError(x.err).Message
	}
	msgs := x.tr.Messages
	if len(msgs) == 0 {
		msgs = x.req.Messages
	}
	lr := loggedRequest{Instructions: x.base, Skills: x.skills, Messages: msgs}
	if lr.Skills == nil {
		lr.Skills = []string{}
	}
	for _, t := range x.req.Tools {
		lr.Tools = append(lr.Tools, t.Name)
	}
	if x.req.Output != nil {
		lr.OutputSchema = x.req.Output.Name
	}
	reqJSON, _ := json.Marshal(lr)
	resJSON := []byte("null")
	if output != nil {
		resJSON, _ = json.Marshal(output)
	} else if x.res != nil {
		resJSON, _ = json.Marshal(map[string]string{"text": x.res.Text})
	}
	info := s.provider.Info()
	p := dbq.AIInsertGenerationParams{
		Feature: x.feature, Provider: info.Provider, Model: info.Model, Request: reqJSON, Response: resJSON,
		Outcome: outcome, Error: problem, DurationMs: int32(time.Since(x.started).Milliseconds()),
	}
	if x.tr.Usage.InputTokens > 0 || x.tr.Usage.OutputTokens > 0 {
		in, out := x.tr.Usage.InputTokens, x.tr.Usage.OutputTokens
		p.InputTokens, p.OutputTokens = &in, &out
	}
	if _, err := s.q.AIInsertGeneration(context.WithoutCancel(ctx), p); err != nil {
		s.log.Warn("ai: could not record generation", "feature", x.feature, "err", err)
	}
}

// AIGeneration is one row of the AI request log.
type AIGeneration struct {
	ID           uuid.UUID       `json:"id"`
	Feature      string          `json:"feature"`
	Provider     string          `json:"provider"`
	Model        string          `json:"model"`
	Outcome      string          `json:"outcome" enum:"ok,invalid,rejected,error"`
	Error        string          `json:"error"`
	InputTokens  *int64          `json:"inputTokens" nullable:"true"`
	OutputTokens *int64          `json:"outputTokens" nullable:"true"`
	DurationMs   int32           `json:"durationMs"`
	Request      json.RawMessage `json:"request" doc:"What was sent: instructions, skill names, tools, messages and tool results"`
	Response     json.RawMessage `json:"response" doc:"What came back"`
	CreatedAt    time.Time       `json:"createdAt"`
}

// AIGenerationPage is a page of the log.
type AIGenerationPage struct {
	Items      []AIGeneration `json:"items"`
	NextCursor *string        `json:"nextCursor" nullable:"true"`
}

// Generations lists recent AI requests, newest first.
func (s *Service) Generations(ctx context.Context, cursor string, limit int) (AIGenerationPage, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	p := dbq.AIListGenerationsParams{RowLimit: int32(limit + 1)}
	if cursor != "" {
		at, id, ok := decodeCursor(cursor)
		if !ok {
			return AIGenerationPage{}, &Error{Kind: Invalid, Field: "query.cursor", Message: "is not a cursor from this list; start again from the first page"}
		}
		p.CursorCreatedAt, p.CursorID = &at, &id
	}
	rows, err := s.q.AIListGenerations(ctx, p)
	if err != nil {
		return AIGenerationPage{}, err
	}
	out := AIGenerationPage{Items: []AIGeneration{}}
	if len(rows) > limit {
		rows = rows[:limit]
		c := encodeCursor(rows[len(rows)-1].CreatedAt, rows[len(rows)-1].ID)
		out.NextCursor = &c
	}
	for _, r := range rows {
		out.Items = append(out.Items, AIGeneration{
			ID: r.ID, Feature: r.Feature, Provider: r.Provider, Model: r.Model, Outcome: r.Outcome, Error: r.Error,
			InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, DurationMs: r.DurationMs,
			Request: r.Request, Response: r.Response, CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

func encodeCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

func decodeCursor(s string) (time.Time, uuid.UUID, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	ts, ids, ok := strings.Cut(string(raw), "|")
	if !ok {
		return time.Time{}, uuid.Nil, false
	}
	at, err1 := time.Parse(time.RFC3339Nano, ts)
	id, err2 := uuid.Parse(ids)
	return at, id, err1 == nil && err2 == nil
}

// TestConnection sends a tiny request and reports whether the provider
// answered. It is logged like any other request.
func (s *Service) TestConnection(ctx context.Context) (time.Duration, error) {
	if s.provider == nil {
		return 0, &Error{Kind: NotConfigured, Message: notConfiguredMessage}
	}
	start := time.Now()
	x := s.call(ctx, "connection_test", "This is a connection test. Reply with the single word OK.", nil, ai.Request{
		Messages:  []ai.Message{{Role: ai.RoleUser, Text: "Connection test: reply OK."}},
		MaxTokens: 2000,
	})
	s.record(ctx, x, OutcomeOK, nil, "")
	if x.err != nil {
		return time.Since(start), providerError(x.err)
	}
	return time.Since(start), nil
}
