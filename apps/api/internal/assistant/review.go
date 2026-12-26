package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/invoicing"
)

// AIReviewItem is one finding about a draft.
type AIReviewItem struct {
	Severity string `json:"severity" enum:"problem,warning,tip" doc:"problem: fix before issuing; warning: likely missing; tip: optional improvement"`
	Field    string `json:"field" doc:"What it is about, e.g. client.address, lines[2].description, profile.paymentDetails"`
	Message  string `json:"message" doc:"What is wrong and how to fix it"`
	Source   string `json:"source" enum:"check,ai" doc:"check: the app's own rule; ai: a suggestion from the AI"`
}

// AIWordingSuggestion is a proposed clearer description for a line.
type AIWordingSuggestion struct {
	LineIndex int    `json:"lineIndex"`
	Current   string `json:"current"`
	Suggested string `json:"suggested"`
	Reason    string `json:"reason"`
}

// AIInvoiceReview lists what's missing or questionable on a draft. It never
// edits the invoice.
type AIInvoiceReview struct {
	Items       []AIReviewItem        `json:"items"`
	Suggestions []AIWordingSuggestion `json:"suggestions" doc:"Optional clearer wording for line descriptions; apply them yourself if you agree"`
	Summary     string                `json:"summary"`
	AIError     string                `json:"aiError,omitempty" doc:"Set when the app's checks ran but the AI part failed"`
}

var vagueWords = regexp.MustCompile(`(?i)^(work|services?|misc(ellaneous)?|stuff|items?|consulting|development|design|hours|fee|fees|task|tasks|project|other|n/?a|tbd|-+|\.+)$`)

// ReviewChecks runs the app's own checks on a draft. They need no AI.
func (s *Service) ReviewChecks(ctx context.Context, inv invoicing.Invoice) ([]AIReviewItem, error) {
	items := []AIReviewItem{}
	add := func(sev, field, format string, args ...any) {
		items = append(items, AIReviewItem{Severity: sev, Field: field, Message: fmt.Sprintf(format, args...), Source: "check"})
	}
	clientID, _ := uuid.Parse(inv.ClientID)
	client, err := s.q.GetClient(ctx, clientID)
	if err != nil {
		return nil, err
	}
	profileID, _ := uuid.Parse(inv.BusinessProfileID)
	profile, err := s.q.GetBusinessProfile(ctx, profileID)
	if err != nil {
		return nil, err
	}

	if len(inv.Lines) == 0 {
		add("problem", "lines", "The invoice has no line items. Add at least one line with a quantity and rate.")
	}
	for i, l := range inv.Lines {
		d := strings.TrimSpace(l.Description)
		switch {
		case d == "":
			add("problem", fmt.Sprintf("lines[%d].description", i), "Line %d has no description. Say what the work or product was.", i+1)
		case len([]rune(d)) < 4 || vagueWords.MatchString(d):
			add("warning", fmt.Sprintf("lines[%d].description", i), "Line %d's description (%q) is vague. Name the work, deliverable or period so the client's accounts team can match it.", i+1, d)
		}
		if p, err := decimal.NewFromString(l.UnitPrice); err == nil && p.IsZero() {
			add("warning", fmt.Sprintf("lines[%d].unitPrice", i), "Line %d has a rate of 0. Check the rate, or remove the line if it isn't billed.", i+1)
		}
	}
	if inv.DueDate == nil {
		add("problem", "dueDate", "There is no due date. Set one so the client knows when to pay.")
	} else if inv.IssueDate != nil && *inv.DueDate < *inv.IssueDate {
		add("problem", "dueDate", "The due date is before the issue date. Move it to on or after %s.", *inv.IssueDate)
	}
	if inv.IssueDate != nil {
		if d, err := time.Parse(time.DateOnly, *inv.IssueDate); err == nil && d.Before(s.today().AddDate(0, 0, -30)) {
			add("warning", "issueDate", "The issue date (%s) is more than 30 days ago. Issuing sets today's date unless you meant to backdate it.", *inv.IssueDate)
		}
	}
	if strings.TrimSpace(client.Address) == "" {
		add("warning", "client.address", "%s has no address. Many clients need their billing address on the invoice; add it on the client's page.", clientLabel(client.Name))
	}
	if strings.TrimSpace(client.Email) == "" {
		add("tip", "client.email", "The client has no email address. Add one so you can send the invoice and follow-ups.")
	}
	if len(inv.Taxes) > 0 {
		if strings.TrimSpace(profile.TaxID) == "" {
			add("warning", "profile.taxId", "This invoice charges %s but your business profile has no tax ID. Tax invoices usually need it; add it in Settings → Business profiles.", inv.Taxes[0].Name)
		}
		if strings.TrimSpace(client.TaxID) == "" && client.Country != nil && profile.Country != nil && *client.Country != *profile.Country {
			add("tip", "client.taxId", "The client is in another country and has no tax ID. Cross-border invoices often need the client's VAT or tax number.")
		}
	}
	var details []map[string]string
	_ = json.Unmarshal(profile.PaymentDetails, &details)
	if len(details) == 0 {
		add("warning", "profile.paymentDetails", "Your business profile has no payment details, so the invoice doesn't say how to pay. Add bank or payment details in Settings → Business profiles.")
	}
	if strings.TrimSpace(profile.Email) == "" && strings.TrimSpace(profile.Phone) == "" {
		add("tip", "profile.email", "Your business profile has no email or phone, so the client can't easily ask questions about the invoice.")
	}
	if strings.TrimSpace(profile.Address) == "" {
		add("tip", "profile.address", "Your business profile has no address. Some clients require the supplier's address on invoices.")
	}
	if total, err := decimal.NewFromString(inv.Total); err == nil && total.IsZero() && len(inv.Lines) > 0 {
		add("problem", "total", "The total is 0. Check quantities, rates and discounts.")
	}
	return items, nil
}

func clientLabel(name string) string {
	if name == "" {
		return "The client"
	}
	return name
}

const reviewInstructions = `You review a draft invoice in Invoice Studio before the freelancer issues it.
The app has already run its own checks (listed). Your job is to suggest clearer wording for line
descriptions that are vague or hard for a client's accounts team to match, and to point out
anything else unclear in the text (title, reference, notes).

Rules:
- You never change the invoice; you suggest. Quantities, rates, amounts, taxes and dates are not
  yours to change or comment on numerically.
- Use only what the invoice says. Don't invent work, dates or references; when something is
  missing, say what kind of detail would help instead of making it up.
- Don't repeat the app's checks. At most 5 suggestions and 4 extra findings. Plain, short sentences.`

type reviewOutput struct {
	Summary     string `json:"summary" doc:"One sentence on overall readiness"`
	Suggestions []struct {
		LineIndex int    `json:"lineIndex"`
		Suggested string `json:"suggested" doc:"A clearer description using only facts on the invoice"`
		Reason    string `json:"reason"`
	} `json:"suggestions"`
	Findings []struct {
		Field   string `json:"field" doc:"title, reference, notes or lines[n].details"`
		Message string `json:"message"`
	} `json:"findings"`
}

var reviewSchema = ai.SchemaFor(reviewOutput{})

// ReviewInvoice reviews a draft: the app's checks first, then AI wording
// suggestions. If the AI part fails, the checks are still returned.
func (s *Service) ReviewInvoice(ctx context.Context, id uuid.UUID) (AIInvoiceReview, error) {
	st, err := s.begin(ctx, FeatureInvoiceReview)
	if err != nil {
		return AIInvoiceReview{}, err
	}
	inv, err := s.invoices.Get(ctx, id)
	if errors.Is(err, invoicing.ErrNotFound) {
		return AIInvoiceReview{}, &Error{Kind: NotFound, Message: "That invoice doesn't exist."}
	}
	if err != nil {
		return AIInvoiceReview{}, err
	}
	if inv.Status != "draft" {
		return AIInvoiceReview{}, &Error{Kind: Conflict, Message: "Only drafts are reviewed: this invoice is already " + inv.Status + "."}
	}
	items, err := s.ReviewChecks(ctx, inv)
	if err != nil {
		return AIInvoiceReview{}, err
	}
	out := AIInvoiceReview{Items: items, Suggestions: []AIWordingSuggestion{}}

	var b strings.Builder
	fmt.Fprintf(&b, "Title: %s\nReference: %s\nCurrency: %s\n", inv.Title, inv.Reference, inv.Currency)
	if st.Allows(ContextClientNames) {
		fmt.Fprintf(&b, "Client: %s\n", inv.ClientName)
	}
	b.WriteString("Lines:\n")
	for i, l := range inv.Lines {
		fmt.Fprintf(&b, "%d. description=%q details=%q quantity=%s unit=%q\n", i, l.Description, l.Details, l.Quantity, l.Unit)
	}
	fmt.Fprintf(&b, "Notes: %q\n\nApp checks already reported:\n", inv.Notes)
	for _, it := range items {
		fmt.Fprintf(&b, "- %s %s: %s\n", it.Severity, it.Field, it.Message)
	}
	x := s.call(ctx, FeatureInvoiceReview, reviewInstructions, nil, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: b.String()}},
		Output:   &ai.OutputSchema{Name: "invoice_review", Schema: reviewSchema},
	})
	var ro reviewOutput
	if err := x.decode(&ro); err != nil {
		s.record(ctx, x, OutcomeError, nil, "")
		out.AIError = providerError(err).Message
		out.Summary = summarize(items)
		return out, nil
	}
	s.record(ctx, x, OutcomeOK, ro, "")
	for _, sg := range ro.Suggestions {
		if sg.LineIndex < 0 || sg.LineIndex >= len(inv.Lines) || strings.TrimSpace(sg.Suggested) == "" {
			continue
		}
		out.Suggestions = append(out.Suggestions, AIWordingSuggestion{
			LineIndex: sg.LineIndex, Current: inv.Lines[sg.LineIndex].Description,
			Suggested: clip(strings.TrimSpace(sg.Suggested), 500), Reason: strings.TrimSpace(sg.Reason),
		})
	}
	for _, f := range ro.Findings {
		if strings.TrimSpace(f.Message) != "" {
			out.Items = append(out.Items, AIReviewItem{Severity: "tip", Field: f.Field, Message: strings.TrimSpace(f.Message), Source: "ai"})
		}
	}
	out.Summary = strings.TrimSpace(ro.Summary)
	if out.Summary == "" {
		out.Summary = summarize(items)
	}
	return out, nil
}

func summarize(items []AIReviewItem) string {
	problems, warnings := 0, 0
	for _, it := range items {
		switch it.Severity {
		case "problem":
			problems++
		case "warning":
			warnings++
		}
	}
	switch {
	case problems > 0:
		return fmt.Sprintf("%d problem(s) to fix before issuing, %d warning(s).", problems, warnings)
	case warnings > 0:
		return fmt.Sprintf("No blocking problems; %d warning(s) worth checking.", warnings)
	default:
		return "Nothing missing found."
	}
}
