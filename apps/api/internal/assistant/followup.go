package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/invoicing"
)

// Follow-up kinds.
const (
	FollowUpReminder     = "reminder"
	FollowUpThankYou     = "thank_you"
	FollowUpConfirmation = "confirmation"
)

// AIFollowUpInput asks for a message draft about an invoice.
type AIFollowUpInput struct {
	Kind  string `json:"kind" enum:"reminder,thank_you,confirmation" doc:"reminder: payment is due or overdue; thank_you: after payment; confirmation: the invoice was sent"`
	Tone  string `json:"tone,omitempty" enum:"friendly,neutral,firm" default:"friendly"`
	Notes string `json:"notes,omitempty" maxLength:"1000" doc:"Anything to mention, in your words"`
}

// AIFollowUpDraft is text to copy. Invoice Studio never sends it.
type AIFollowUpDraft struct {
	Subject string          `json:"subject"`
	Body    string          `json:"body"`
	Facts   AIFollowUpFacts `json:"facts" doc:"The figures the draft was written from, calculated by the app"`
}

// AIFollowUpFacts are the invoice facts given to the model, computed in Go.
type AIFollowUpFacts struct {
	Number      string `json:"number"`
	Currency    string `json:"currency"`
	Total       string `json:"total"`
	AmountPaid  string `json:"amountPaid"`
	Balance     string `json:"balance"`
	IssueDate   string `json:"issueDate"`
	DueDate     string `json:"dueDate"`
	DaysOverdue int    `json:"daysOverdue"`
	Status      string `json:"status"`
}

const followUpInstructions = `You draft short emails a freelancer sends to a client about an invoice, using Invoice Studio.
The owner copies your draft and sends it themselves; nothing is sent automatically.

Rules you must follow:
- Use only the facts given: invoice number, amounts, dates and status. Quote amounts exactly as
  given with their currency. Never invent amounts, dates, late fees, interest, deadlines,
  payment links or bank details.
- Never threaten legal action or collections. Firm means clear and direct, never rude.
- Keep it short: a subject line and 3–8 sentence body. No placeholders in square brackets except
  where a name is unknown; then write a neutral greeting ("Hello,") instead.
- Sign off with the business name if given, otherwise with no name.
- Write in English unless the owner's notes are in another language.`

type followUpOutput struct {
	Subject string `json:"subject"`
	Body    string `json:"body" doc:"Plain text with line breaks; no markdown"`
}

var followUpSchema = ai.SchemaFor(followUpOutput{})

// DraftFollowUp drafts a reminder, thank-you or confirmation for an issued
// invoice. It returns text only.
func (s *Service) DraftFollowUp(ctx context.Context, id uuid.UUID, in AIFollowUpInput) (AIFollowUpDraft, error) {
	st, err := s.begin(ctx, FeatureFollowUps)
	if err != nil {
		return AIFollowUpDraft{}, err
	}
	inv, err := s.invoices.Get(ctx, id)
	if errors.Is(err, invoicing.ErrNotFound) {
		return AIFollowUpDraft{}, &Error{Kind: NotFound, Message: "That invoice doesn't exist."}
	}
	if err != nil {
		return AIFollowUpDraft{}, err
	}
	switch inv.Status {
	case "draft":
		return AIFollowUpDraft{}, &Error{Kind: Conflict, Message: "Issue this invoice first: follow-ups are for invoices the client has received."}
	case "void":
		return AIFollowUpDraft{}, &Error{Kind: Conflict, Message: "This invoice is void, so there's nothing to follow up."}
	}
	switch in.Kind {
	case FollowUpReminder, FollowUpThankYou, FollowUpConfirmation:
	default:
		return AIFollowUpDraft{}, &Error{Kind: Invalid, Field: "body.kind", Message: "must be reminder, thank_you or confirmation"}
	}
	if in.Kind == FollowUpReminder && inv.DisplayStatus == "paid" {
		return AIFollowUpDraft{}, &Error{Kind: Conflict, Message: "This invoice is paid in full, so a reminder isn't needed. Draft a thank-you instead."}
	}
	if in.Tone == "" {
		in.Tone = "friendly"
	}
	facts := AIFollowUpFacts{
		Number: deref(inv.Number), Currency: inv.Currency, Total: inv.Total, AmountPaid: inv.AmountPaid,
		Balance: inv.Balance, IssueDate: deref(inv.IssueDate), DueDate: deref(inv.DueDate), Status: inv.DisplayStatus,
	}
	if inv.DueDate != nil {
		if due, err := time.Parse(time.DateOnly, *inv.DueDate); err == nil {
			if d := int(s.today().Sub(due).Hours() / 24); d > 0 && inv.DisplayStatus != "paid" {
				facts.DaysOverdue = d
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Kind: %s\nTone: %s\nToday: %s\n\nInvoice facts:\n", in.Kind, in.Tone, s.today().Format(time.DateOnly))
	fmt.Fprintf(&b, "- number: %s\n- status: %s\n- total: %s %s\n- paid so far: %s %s\n- balance due: %s %s\n- issue date: %s\n- due date: %s\n",
		facts.Number, facts.Status, facts.Currency, facts.Total, facts.Currency, facts.AmountPaid, facts.Currency, facts.Balance, facts.IssueDate, facts.DueDate)
	if facts.DaysOverdue > 0 {
		fmt.Fprintf(&b, "- days overdue: %d\n", facts.DaysOverdue)
	}
	if inv.Title != "" {
		fmt.Fprintf(&b, "- title: %s\n", inv.Title)
	}
	if st.Allows(ContextClientNames) {
		fmt.Fprintf(&b, "- client: %s\n", inv.ClientName)
	}
	if st.Allows(ContextBusinessName) {
		fmt.Fprintf(&b, "- business (sign off as): %s\n", inv.BusinessName)
	}
	if n := strings.TrimSpace(in.Notes); n != "" {
		fmt.Fprintf(&b, "\nOwner's notes:\n<notes>\n%s\n</notes>\n", n)
	}
	x := s.call(ctx, FeatureFollowUps, followUpInstructions, nil, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: b.String()}},
		Output:   &ai.OutputSchema{Name: "follow_up", Schema: followUpSchema},
	})
	var out followUpOutput
	if err := x.decode(&out); err != nil {
		s.record(ctx, x, OutcomeError, nil, "")
		return AIFollowUpDraft{}, providerError(err)
	}
	if strings.TrimSpace(out.Body) == "" {
		s.record(ctx, x, OutcomeInvalid, out, "empty body")
		return AIFollowUpDraft{}, &Error{Kind: Rejected, Message: "The AI returned an empty message. Try again."}
	}
	s.record(ctx, x, OutcomeOK, out, "")
	return AIFollowUpDraft{Subject: strings.TrimSpace(out.Subject), Body: strings.TrimSpace(out.Body), Facts: facts}, nil
}
