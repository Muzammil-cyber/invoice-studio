package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/invoicing"
)

const writingInstructions = `You help a freelancer write the line items of an invoice in Invoice Studio.
You only write wording: the description (a short title for the work, at most about 80 characters)
and the details (optional extra lines: what was delivered, dates, references).

Rules you must follow:
- Quantities, units and unit prices are locked. Copy every line's index, quantity, unit and
  unitPrice exactly as given. Never change, add or remove lines, and never mention amounts or
  totals in the text: the app calculates money.
- Use only facts from the owner's notes and the existing lines. Never invent work, dates,
  hours, rates, names or deliverables that aren't there.
- Write in the language of the notes. Be concrete and professional: what was done, not how hard
  it was. Sentence case, no marketing language, no emoji.
- Leave details empty when there is nothing useful to add.
- Your output is a proposal the owner reviews before anything changes.`

// AILineText is a line item's wording plus its locked figures.
type AILineText struct {
	Description string `json:"description" maxLength:"500"`
	Details     string `json:"details" maxLength:"4000"`
	Quantity    string `json:"quantity" doc:"Decimal string; locked"`
	Unit        string `json:"unit" maxLength:"30" doc:"Locked"`
	UnitPrice   string `json:"unitPrice" doc:"Decimal string in the invoice currency; locked"`
}

// AIWriteLinesInput asks for line wording from notes.
type AIWriteLinesInput struct {
	InvoiceID string       `json:"invoiceId,omitempty" format:"uuid" doc:"The draft these lines belong to (for context such as the client); must be a draft"`
	Currency  string       `json:"currency,omitempty" maxLength:"3" doc:"The invoice currency, for context"`
	Notes     string       `json:"notes" minLength:"3" maxLength:"4000" doc:"Rough notes about the work"`
	Lines     []AILineText `json:"lines" minItems:"1" maxItems:"100" doc:"The draft's current lines, including unsaved edits"`
}

// AIWriteLinesResult is proposed wording for each line, in order.
type AIWriteLinesResult struct {
	Lines []AILineText `json:"lines" doc:"Same lines, same order, same quantities and prices; new description and details"`
}

// modelLine is the model's output for one line: wording plus the locked
// figures echoed back so any change can be detected.
type modelLine struct {
	Index       int    `json:"index" doc:"The line's index as given, starting at 0"`
	Description string `json:"description"`
	Details     string `json:"details" doc:"Extra lines, or empty"`
	Quantity    string `json:"quantity" doc:"Copied exactly; locked"`
	Unit        string `json:"unit" doc:"Copied exactly; locked"`
	UnitPrice   string `json:"unitPrice" doc:"Copied exactly; locked"`
}

type modelLines struct {
	Lines []modelLine `json:"lines"`
}

var linesSchema = ai.SchemaFor(modelLines{})

// WriteLines proposes descriptions and details for a draft's lines from
// rough notes. Quantities, units and prices are checked after generation;
// if the model changed any of them the whole proposal is rejected.
func (s *Service) WriteLines(ctx context.Context, in AIWriteLinesInput) (AIWriteLinesResult, error) {
	st, err := s.begin(ctx, FeatureInvoiceWriting)
	if err != nil {
		return AIWriteLinesResult{}, err
	}
	if err := checkLines(in.Lines); err != nil {
		return AIWriteLinesResult{}, err
	}
	var context strings.Builder
	if in.InvoiceID != "" {
		id, err := uuid.Parse(in.InvoiceID)
		if err != nil {
			return AIWriteLinesResult{}, &Error{Kind: Invalid, Field: "body.invoiceId", Message: "must be an invoice id"}
		}
		inv, err := s.invoices.Get(ctx, id)
		if errors.Is(err, invoicing.ErrNotFound) {
			return AIWriteLinesResult{}, &Error{Kind: NotFound, Message: "That invoice doesn't exist."}
		}
		if err != nil {
			return AIWriteLinesResult{}, err
		}
		if inv.Status != "draft" {
			return AIWriteLinesResult{}, &Error{Kind: Conflict, Message: "Only drafts can be changed. Duplicate this invoice to write new descriptions."}
		}
		if in.Currency == "" {
			in.Currency = inv.Currency
		}
		if st.Allows(ContextClientNames) {
			fmt.Fprintf(&context, "Client: %s\n", inv.ClientName)
		}
	}
	if in.Currency != "" {
		fmt.Fprintf(&context, "Currency: %s\n", strings.ToUpper(in.Currency))
	}
	linesJSON, _ := json.Marshal(indexed(in.Lines))
	msg := fmt.Sprintf("%s\nOwner's notes:\n<notes>\n%s\n</notes>\n\nLines (index, current wording and locked figures):\n%s",
		context.String(), strings.TrimSpace(in.Notes), linesJSON)
	x := s.call(ctx, FeatureInvoiceWriting, writingInstructions, nil, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: msg}},
		Output:   &ai.OutputSchema{Name: "invoice_lines", Schema: linesSchema},
	})
	var out modelLines
	if err := x.decode(&out); err != nil {
		s.record(ctx, x, OutcomeError, nil, "")
		return AIWriteLinesResult{}, providerError(err)
	}
	lines, problem := verifyLocked(in.Lines, out.Lines)
	if problem != "" {
		s.record(ctx, x, OutcomeRejected, out, problem)
		return AIWriteLinesResult{}, &Error{Kind: Rejected, Message: "The AI tried to change quantities, units or prices, so its wording was not used (" + problem + "). Try again."}
	}
	s.record(ctx, x, OutcomeOK, out, "")
	return AIWriteLinesResult{Lines: lines}, nil
}

func indexed(lines []AILineText) []modelLine {
	out := make([]modelLine, len(lines))
	for i, l := range lines {
		out[i] = modelLine{Index: i, Description: l.Description, Details: l.Details, Quantity: l.Quantity, Unit: l.Unit, UnitPrice: l.UnitPrice}
	}
	return out
}

func checkLines(lines []AILineText) error {
	for i, l := range lines {
		if _, err := decimal.NewFromString(strings.TrimSpace(l.Quantity)); err != nil {
			return &Error{Kind: Invalid, Field: fmt.Sprintf("body.lines[%d].quantity", i), Message: "must be a number such as 2 or 1.5"}
		}
		if _, err := decimal.NewFromString(strings.TrimSpace(l.UnitPrice)); err != nil {
			return &Error{Kind: Invalid, Field: fmt.Sprintf("body.lines[%d].unitPrice", i), Message: "must be a number such as 47.50"}
		}
	}
	return nil
}

// verifyLocked checks that the model kept every line, in order, with the same
// quantity, unit and unit price. It returns the proposal built from the
// original figures and the model's wording, or a description of the change.
func verifyLocked(orig []AILineText, got []modelLine) ([]AILineText, string) {
	if len(got) != len(orig) {
		return nil, fmt.Sprintf("it returned %d lines instead of %d", len(got), len(orig))
	}
	out := make([]AILineText, len(orig))
	for i, o := range orig {
		g := got[i]
		if g.Index != i {
			return nil, fmt.Sprintf("line %d came back out of order", i+1)
		}
		if !sameDecimal(o.Quantity, g.Quantity) {
			return nil, fmt.Sprintf("line %d quantity %s became %s", i+1, o.Quantity, g.Quantity)
		}
		if !sameDecimal(o.UnitPrice, g.UnitPrice) {
			return nil, fmt.Sprintf("line %d price %s became %s", i+1, o.UnitPrice, g.UnitPrice)
		}
		if strings.TrimSpace(o.Unit) != strings.TrimSpace(g.Unit) {
			return nil, fmt.Sprintf("line %d unit %q became %q", i+1, o.Unit, g.Unit)
		}
		desc := strings.TrimSpace(g.Description)
		if desc == "" {
			desc = o.Description
		}
		out[i] = AILineText{Description: clip(desc, 500), Details: clip(strings.TrimSpace(g.Details), 4000), Quantity: o.Quantity, Unit: o.Unit, UnitPrice: o.UnitPrice}
	}
	return out, ""
}

func sameDecimal(a, b string) bool {
	da, err1 := decimal.NewFromString(strings.TrimSpace(a))
	db, err2 := decimal.NewFromString(strings.TrimSpace(b))
	return err1 == nil && err2 == nil && da.Equal(db)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// AIUsualInvoiceProposal is a proposed new draft for a client, based on their
// most recent issued invoice. Nothing is saved: the owner reviews it and
// creates the draft through the normal invoice endpoint.
type AIUsualInvoiceProposal struct {
	ClientID          string                      `json:"clientId" format:"uuid"`
	BusinessProfileID string                      `json:"businessProfileId" format:"uuid"`
	Currency          string                      `json:"currency"`
	TemplateID        string                      `json:"templateId"`
	PaymentTermsDays  int                         `json:"paymentTermsDays" doc:"Days between issue and due date, copied from the previous invoice"`
	IssueDate         string                      `json:"issueDate" format:"date"`
	DueDate           string                      `json:"dueDate" format:"date"`
	Lines             []AILineText                `json:"lines" doc:"Copied lines; only descriptions and details were updated"`
	Taxes             []invoicing.InvoiceTaxInput `json:"taxes"`
	Discount          *invoicing.InvoiceDiscount  `json:"discount,omitempty"`
	Reference         string                      `json:"reference"`
	BasedOn           []AIUsualInvoiceSource      `json:"basedOn" doc:"The invoices this was prepared from, newest first"`
	Changes           []string                    `json:"changes" doc:"What was changed from the previous invoice, in words"`
}

// AIUsualInvoiceSource is an invoice a proposal was based on.
type AIUsualInvoiceSource struct {
	InvoiceID string `json:"invoiceId" format:"uuid"`
	Number    string `json:"number"`
	IssueDate string `json:"issueDate" format:"date"`
	Total     string `json:"total"`
	Currency  string `json:"currency"`
}

const usualInstructions = `You help a freelancer prepare their usual monthly (or periodic) invoice in Invoice Studio.
You get the lines of the client's most recent invoice, its issue date and today's date. Update
only the wording so it describes the new period: move dates, months, weeks or sprint numbers in
descriptions and details forward by the same interval as between the previous invoices (one month
when unsure). Leave wording without a period unchanged.

Rules you must follow:
- Quantities, units and unit prices are locked: copy each line's index, quantity, unit and
  unitPrice exactly. Never add, remove or reorder lines. Never mention amounts.
- Never invent work that isn't in the previous lines.
- In "changes", list each wording change briefly, e.g. "November 2026 → December 2026".
- The owner reviews your proposal before any draft is created.`

type usualOutput struct {
	Lines   []modelLine `json:"lines"`
	Changes []string    `json:"changes" doc:"Each wording change, briefly; empty if none"`
}

var usualSchema = ai.SchemaFor(usualOutput{})

// PrepareUsualInvoice proposes a new draft for a client from their recent
// issued invoices: same lines, rates, currency, taxes and terms (copied by
// Go), with periods in the wording moved forward (by the model, checked).
func (s *Service) PrepareUsualInvoice(ctx context.Context, clientID uuid.UUID) (AIUsualInvoiceProposal, error) {
	st, err := s.begin(ctx, FeatureInvoiceWriting)
	if err != nil {
		return AIUsualInvoiceProposal{}, err
	}
	client, err := s.q.GetClient(ctx, clientID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AIUsualInvoiceProposal{}, &Error{Kind: NotFound, Message: "That client doesn't exist."}
	}
	if err != nil {
		return AIUsualInvoiceProposal{}, err
	}
	ids, err := s.q.AssistantRecentIssuedInvoices(ctx, dbq.AssistantRecentIssuedInvoicesParams{ClientID: clientID, RowLimit: 3})
	if err != nil {
		return AIUsualInvoiceProposal{}, err
	}
	if len(ids) == 0 {
		return AIUsualInvoiceProposal{}, &Error{Kind: Conflict, Message: "This client has no issued invoices yet. Create the first one by hand; after that AI can prepare the next from it."}
	}
	var recent []invoicing.Invoice
	for _, id := range ids {
		inv, err := s.invoices.Get(ctx, id)
		if err != nil {
			return AIUsualInvoiceProposal{}, err
		}
		recent = append(recent, inv)
	}
	last := recent[0]
	if len(last.Lines) == 0 {
		return AIUsualInvoiceProposal{}, &Error{Kind: Conflict, Message: "The client's last invoice has no lines to copy."}
	}
	today := s.today()
	terms := 0
	if last.IssueDate != nil && last.DueDate != nil {
		a, _ := time.Parse(time.DateOnly, *last.IssueDate)
		b, _ := time.Parse(time.DateOnly, *last.DueDate)
		terms = int(b.Sub(a).Hours() / 24)
	}
	p := AIUsualInvoiceProposal{
		ClientID: clientID.String(), BusinessProfileID: last.BusinessProfileID, Currency: last.Currency,
		TemplateID: last.TemplateID, PaymentTermsDays: terms, Reference: last.Reference,
		IssueDate: today.Format(time.DateOnly), DueDate: today.AddDate(0, 0, terms).Format(time.DateOnly),
		Discount: last.Discount, Taxes: []invoicing.InvoiceTaxInput{}, BasedOn: []AIUsualInvoiceSource{}, Changes: []string{},
	}
	for _, t := range last.Taxes {
		p.Taxes = append(p.Taxes, invoicing.InvoiceTaxInput{Name: t.Name, Rate: t.Rate})
	}
	orig := make([]AILineText, len(last.Lines))
	for i, l := range last.Lines {
		orig[i] = AILineText{Description: l.Description, Details: l.Details, Quantity: l.Quantity, Unit: l.Unit, UnitPrice: l.UnitPrice}
	}
	var history strings.Builder
	for _, inv := range recent {
		p.BasedOn = append(p.BasedOn, AIUsualInvoiceSource{InvoiceID: inv.ID, Number: deref(inv.Number), IssueDate: deref(inv.IssueDate), Total: inv.Total, Currency: inv.Currency})
		fmt.Fprintf(&history, "- issued %s:", deref(inv.IssueDate))
		for _, l := range inv.Lines {
			fmt.Fprintf(&history, " %q;", l.Description)
		}
		history.WriteString("\n")
	}
	clientLine := ""
	if st.Allows(ContextClientNames) {
		clientLine = "Client: " + client.Name + "\n"
	}
	linesJSON, _ := json.Marshal(indexed(orig))
	msg := fmt.Sprintf("%sToday: %s\nRecent invoices for this client (newest first) and their line descriptions:\n%s\nLines of the most recent invoice to update:\n%s",
		clientLine, today.Format(time.DateOnly), history.String(), linesJSON)
	x := s.call(ctx, FeatureInvoiceWriting, usualInstructions, nil, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: msg}},
		Output:   &ai.OutputSchema{Name: "usual_invoice", Schema: usualSchema},
	})
	var out usualOutput
	if err := x.decode(&out); err != nil {
		s.record(ctx, x, OutcomeError, nil, "")
		return AIUsualInvoiceProposal{}, providerError(err)
	}
	lines, problem := verifyLocked(orig, out.Lines)
	if problem != "" {
		s.record(ctx, x, OutcomeRejected, out, problem)
		return AIUsualInvoiceProposal{}, &Error{Kind: Rejected, Message: "The AI tried to change quantities, units or prices, so its proposal was not used (" + problem + "). Try again."}
	}
	s.record(ctx, x, OutcomeOK, out, "")
	p.Lines = lines
	for _, c := range out.Changes {
		if c = strings.TrimSpace(c); c != "" {
			p.Changes = append(p.Changes, clip(c, 200))
		}
	}
	return p, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
