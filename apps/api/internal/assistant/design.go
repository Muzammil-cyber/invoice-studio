package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/design"
)

const designInstructions = `You design invoices for Invoice Studio, a self-hosted invoicing app for freelancers.
You return one complete invoice design in the JSON format given by the output schema; the
designspec-authoring skill explains every field and how it maps to the app's DesignSpec.

Rules:
- Use only the component types, variants, props and fonts the skills list. Never invent fields.
- Every design needs a visible lineItems component and a visible totals component, placed once each.
- Text colours must reach at least 4.5:1 contrast on the colours they sit on.
- A design is layout and style only. Never put invoice content (names, amounts, dates, addresses)
  into the design: the app fills those in from real data.
- Your output is a proposal. The owner previews it and decides whether to use it; nothing is saved
  or sent by you.`

// AIDesignProposal is one generated or changed design.
type AIDesignProposal struct {
	Spec      *design.Spec   `json:"spec,omitempty" doc:"The design, valid and ready to preview. Absent when this variation failed."`
	Rationale string         `json:"rationale" doc:"The model's short explanation of the direction"`
	Warnings  []design.Issue `json:"warnings" doc:"Non-blocking design warnings"`
	Error     string         `json:"error,omitempty" doc:"Why this variation failed, if it did"`
}

// AIDesignGenerateInput asks for new designs from a brief.
type AIDesignGenerateInput struct {
	Prompt     string `json:"prompt" minLength:"3" maxLength:"2000" doc:"What the design should look like"`
	Variations int    `json:"variations,omitempty" minimum:"1" maximum:"3" default:"1" doc:"How many different designs to propose"`
	PageSize   string `json:"pageSize,omitempty" enum:"a4,letter" doc:"Defaults to A4"`
}

var variationDirections = []string{
	"Follow the brief closely and conservatively.",
	"Take a bolder reading of the brief: a different layout structure and type pairing from a conservative take.",
	"Take a quieter, more minimal reading of the brief, again with a different layout from the other two.",
}

// GenerateDesigns returns up to three designs for a brief, generated in
// parallel. Each is validated; an invalid one is retried once with its
// problems, then reported as failed.
func (s *Service) GenerateDesigns(ctx context.Context, in AIDesignGenerateInput) ([]AIDesignProposal, error) {
	if _, err := s.begin(ctx, FeatureDesign); err != nil {
		return nil, err
	}
	n := in.Variations
	if n < 1 {
		n = 1
	}
	if n > 3 {
		n = 3
	}
	size := in.PageSize
	if size == "" {
		size = "a4"
	}
	out := make([]AIDesignProposal, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			msg := fmt.Sprintf("Design brief from the owner:\n<brief>\n%s\n</brief>\n\nPage size: %s.", strings.TrimSpace(in.Prompt), size)
			if n > 1 {
				msg += fmt.Sprintf("\n\nThis is variation %d of %d. %s", i+1, n, variationDirections[i])
			}
			out[i] = s.designRound(ctx, msg)
		})
	}
	wg.Wait()
	return out, allFailed(out)
}

// AIDesignModifyInput asks for a change to the current design.
type AIDesignModifyInput struct {
	Spec        design.Spec `json:"spec" doc:"The design being edited, including unsaved changes"`
	Instruction string      `json:"instruction" minLength:"3" maxLength:"2000" doc:"The change, e.g. \"more minimal, navy blue accent\""`
}

// ModifyDesign applies an instruction to the current design and returns the
// changed design as a proposal.
func (s *Service) ModifyDesign(ctx context.Context, in AIDesignModifyInput) (AIDesignProposal, error) {
	st, err := s.begin(ctx, FeatureDesign)
	if err != nil {
		return AIDesignProposal{}, err
	}
	if !st.Allows(ContextCurrentDesign) {
		return AIDesignProposal{}, &Error{Kind: Conflict, Message: "Changing a design needs it to be sent to the AI. Turn on \"Send the design you're editing\" in Settings → AI."}
	}
	current, err := json.Marshal(SpecToDraft(in.Spec))
	if err != nil {
		return AIDesignProposal{}, err
	}
	msg := fmt.Sprintf(`Here is the design the owner is editing, in the output format:
<current-design>
%s
</current-design>

Change it as the owner asks:
<change>
%s
</change>

Return the whole design. Change only what the request needs; keep component ids, the layout and
every other value the same unless the change requires otherwise. Explain the change in rationale.`, current, strings.TrimSpace(in.Instruction))
	p := s.designRound(ctx, msg)
	if p.Spec == nil {
		return p, &Error{Kind: Rejected, Message: p.Error}
	}
	if in.Spec.ID != "" {
		p.Spec.ID = in.Spec.ID
	}
	return p, nil
}

func (s *Service) designRound(ctx context.Context, msg string) AIDesignProposal {
	req := ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: msg}},
		Output:   &ai.OutputSchema{Name: "invoice_design", Schema: designSchema, Loose: true}, // too large for strict enforcement; validated below
	}
	x := s.call(ctx, FeatureDesign, designInstructions, designSkills, req)
	var d DesignDraft
	if err := x.decode(&d); err != nil {
		s.record(ctx, x, OutcomeError, nil, "")
		return AIDesignProposal{Error: providerError(err).Message, Warnings: []design.Issue{}}
	}
	spec := DraftToSpec(d)
	issues := CheckSpec(spec)
	if !design.HasErrors(issues) {
		s.record(ctx, x, OutcomeOK, d, "")
		return proposal(spec, d.Rationale, issues)
	}
	s.record(ctx, x, OutcomeInvalid, d, "design had problems: "+strings.TrimSpace(issueList(issues)))

	// One retry with the problems listed.
	retry := ai.Request{
		Messages: append(x.tr.Messages, ai.Message{Role: ai.RoleUser, Text: "That design has problems the app can't render:\n" + issueList(issues) +
			"\nFix every problem and return the whole corrected design."}),
		Output: req.Output,
	}
	x2 := s.call(ctx, FeatureDesign, designInstructions, designSkills, retry)
	var d2 DesignDraft
	if err := x2.decode(&d2); err != nil {
		s.record(ctx, x2, OutcomeError, nil, "")
		return AIDesignProposal{Error: providerError(err).Message, Warnings: []design.Issue{}}
	}
	spec2 := DraftToSpec(d2)
	issues2 := CheckSpec(spec2)
	if design.HasErrors(issues2) {
		s.record(ctx, x2, OutcomeInvalid, d2, "design still had problems: "+strings.TrimSpace(issueList(issues2)))
		return AIDesignProposal{Error: "The AI's design still had problems after a retry: " + firstError(issues2) + ". Try again or rephrase the request.", Warnings: []design.Issue{}}
	}
	s.record(ctx, x2, OutcomeOK, d2, "")
	return proposal(spec2, d2.Rationale, issues2)
}

func proposal(s design.Spec, rationale string, issues []design.Issue) AIDesignProposal {
	warnings := []design.Issue{}
	for _, is := range issues {
		if is.Severity == design.SeverityWarning {
			warnings = append(warnings, is)
		}
	}
	return AIDesignProposal{Spec: &s, Rationale: strings.TrimSpace(rationale), Warnings: warnings}
}

func firstError(issues []design.Issue) string {
	for _, is := range issues {
		if is.Severity == design.SeverityError {
			if is.Path != "" {
				return is.Path + ": " + is.Message
			}
			return is.Message
		}
	}
	return ""
}

func allFailed(ps []AIDesignProposal) error {
	for _, p := range ps {
		if p.Spec != nil {
			return nil
		}
	}
	msg := "The AI couldn't produce a usable design."
	if len(ps) > 0 && ps[0].Error != "" {
		msg = ps[0].Error
	}
	return &Error{Kind: Rejected, Message: msg}
}

var designSchema = ai.SchemaFor(DesignDraft{})

// AIDesignCritique is the model's review of a design.
type AIDesignCritique struct {
	Summary string            `json:"summary" doc:"Two or three sentences: the overall impression and the most important fix"`
	Points  []AICritiquePoint `json:"points" doc:"Three to eight points, most important first"`
}

// AICritiquePoint is one observation.
type AICritiquePoint struct {
	Kind    string `json:"kind" enum:"strength,issue,suggestion"`
	Area    string `json:"area" enum:"hierarchy,typography,color,layout,spacing,print"`
	Message string `json:"message" doc:"One or two plain sentences: what you see and what to change"`
	Path    string `json:"path" doc:"Where in the design, e.g. theme.colors.accent or components.totals, or empty"`
}

// AIDesignCritiqueResult is a critique plus the app's own checks.
type AIDesignCritiqueResult struct {
	Critique AIDesignCritique `json:"critique"`
	Checks   []design.Issue   `json:"checks" doc:"The app's own rule checks (contrast, layout), run before the AI"`
}

const critiqueInstructions = `You review invoice designs for Invoice Studio. Read the design (in the format the
designspec-authoring skill describes) and critique it using the design-critique skill.
Be specific and practical: name the component or token, say what to change and why. Do not rewrite
the design. The app's own rule checks are listed for you; don't repeat them, build on them.`

// CritiqueDesign reviews a design.
func (s *Service) CritiqueDesign(ctx context.Context, spec design.Spec) (AIDesignCritiqueResult, error) {
	st, err := s.begin(ctx, FeatureDesign)
	if err != nil {
		return AIDesignCritiqueResult{}, err
	}
	if !st.Allows(ContextCurrentDesign) {
		return AIDesignCritiqueResult{}, &Error{Kind: Conflict, Message: "A critique needs the design to be sent to the AI. Turn on \"Send the design you're editing\" in Settings → AI."}
	}
	checks := nonNilIssues(CheckSpec(spec))
	draft, err := json.Marshal(SpecToDraft(spec))
	if err != nil {
		return AIDesignCritiqueResult{}, err
	}
	var rules strings.Builder
	for _, c := range checks {
		fmt.Fprintf(&rules, "- %s %s: %s\n", c.Severity, c.Path, c.Message)
	}
	if rules.Len() == 0 {
		rules.WriteString("- none\n")
	}
	x := s.call(ctx, FeatureDesign, critiqueInstructions, critiqueSkills, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: fmt.Sprintf("<design>\n%s\n</design>\n\nApp checks:\n%s", draft, rules.String())}},
		Output:   &ai.OutputSchema{Name: "design_critique", Schema: critiqueSchema},
	})
	var c AIDesignCritique
	if err := x.decode(&c); err != nil {
		s.record(ctx, x, OutcomeError, nil, "")
		return AIDesignCritiqueResult{}, providerError(err)
	}
	if c.Points == nil {
		c.Points = []AICritiquePoint{}
	}
	s.record(ctx, x, OutcomeOK, c, "")
	return AIDesignCritiqueResult{Critique: c, Checks: checks}, nil
}

var critiqueSchema = ai.SchemaFor(AIDesignCritique{})

func nonNilIssues(is []design.Issue) []design.Issue {
	if is == nil {
		return []design.Issue{}
	}
	return is
}
