package work

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/money"
)

// Estimates are numbered per business profile with the profile's estimate
// prefix and format (Settings → Business profiles), from a gap-free sequence
// separate from invoices.
const (
	// DefaultValidDays is how long an estimate is valid when no date is given.
	DefaultValidDays = 30
)

// EstimateInput is the full state of an estimate. PUT replaces it wholesale.
// Lines, taxes, charges and the discount follow the invoice rules exactly.
type EstimateInput struct {
	BusinessProfileID string                         `json:"businessProfileId,omitempty" format:"uuid" doc:"Defaults to the default business profile. Can't change after creation (the number belongs to it)"`
	ClientID          string                         `json:"clientId" format:"uuid"`
	ProjectID         string                         `json:"projectId,omitempty" format:"uuid" doc:"Optional; must belong to the same client"`
	Currency          string                         `json:"currency,omitempty" minLength:"3" maxLength:"3" doc:"Defaults to the project's currency, then the client's, then the profile's"`
	IssueDate         string                         `json:"issueDate,omitempty" format:"date" doc:"Defaults to today"`
	ValidUntil        string                         `json:"validUntil,omitempty" format:"date" doc:"Defaults to 30 days after the issue date"`
	Title             string                         `json:"title,omitempty" maxLength:"100" doc:"Defaults to \"Estimate\""`
	Reference         string                         `json:"reference,omitempty" maxLength:"200"`
	Notes             string                         `json:"notes,omitempty" maxLength:"4000" doc:"Printed under the line items, e.g. scope and assumptions"`
	Footer            *string                        `json:"footer,omitempty" maxLength:"1000" doc:"Defaults to the profile's footer"`
	TemplateID        string                         `json:"templateId,omitempty" maxLength:"100" doc:"Defaults to the profile's template"`
	Discount          *invoicing.InvoiceDiscount     `json:"discount,omitempty"`
	TaxBase           string                         `json:"taxBase,omitempty" enum:"after_discount,before_discount"`
	Lines             []invoicing.InvoiceLineInput   `json:"lines" maxItems:"500"`
	Taxes             []invoicing.InvoiceTaxInput    `json:"taxes,omitempty" maxItems:"10"`
	Charges           []invoicing.InvoiceChargeInput `json:"charges,omitempty" maxItems:"20"`
}

// Estimate is a quote, as returned by the API.
type Estimate struct {
	ID                     string                     `json:"id" format:"uuid"`
	BusinessProfileID      string                     `json:"businessProfileId" format:"uuid"`
	BusinessName           string                     `json:"businessName"`
	ClientID               string                     `json:"clientId" format:"uuid"`
	ClientName             string                     `json:"clientName"`
	ProjectID              *string                    `json:"projectId" nullable:"true" format:"uuid"`
	ProjectName            *string                    `json:"projectName" nullable:"true"`
	Status                 string                     `json:"status" enum:"draft,sent,accepted,declined,expired"`
	DisplayStatus          string                     `json:"displayStatus" enum:"draft,sent,accepted,declined,expired" doc:"Like status, but a sent estimate past its valid-until date shows as expired"`
	Number                 string                     `json:"number" example:"EST-2027-001"`
	Title                  string                     `json:"title"`
	Currency               string                     `json:"currency"`
	IssueDate              string                     `json:"issueDate" format:"date"`
	ValidUntil             string                     `json:"validUntil" format:"date"`
	Reference              string                     `json:"reference"`
	Notes                  string                     `json:"notes"`
	Footer                 string                     `json:"footer"`
	TemplateID             string                     `json:"templateId"`
	TaxBase                string                     `json:"taxBase" enum:"after_discount,before_discount"`
	Discount               *invoicing.InvoiceDiscount `json:"discount,omitempty"`
	Lines                  []invoicing.InvoiceLine    `json:"lines"`
	Taxes                  []invoicing.InvoiceTax     `json:"taxes"`
	Charges                []invoicing.InvoiceCharge  `json:"charges"`
	Subtotal               string                     `json:"subtotal"`
	DiscountTotal          string                     `json:"discountTotal"`
	Taxable                string                     `json:"taxable"`
	TaxTotal               string                     `json:"taxTotal"`
	ChargeTotal            string                     `json:"chargeTotal"`
	Total                  string                     `json:"total"`
	Editable               bool                       `json:"editable" doc:"Drafts and sent estimates can still be changed"`
	SentAt                 *time.Time                 `json:"sentAt" nullable:"true"`
	DecidedAt              *time.Time                 `json:"decidedAt" nullable:"true" doc:"When it was accepted, declined or marked expired"`
	ConvertedInvoiceID     *string                    `json:"convertedInvoiceId" nullable:"true" format:"uuid"`
	ConvertedInvoiceNumber *string                    `json:"convertedInvoiceNumber" nullable:"true" doc:"Null while the invoice is a draft"`
	ConvertedAt            *time.Time                 `json:"convertedAt" nullable:"true"`
	ArchivedAt             *time.Time                 `json:"archivedAt" nullable:"true"`
	CreatedAt              time.Time                  `json:"createdAt"`
	UpdatedAt              time.Time                  `json:"updatedAt"`
}

// EstimateListItem is one row of the estimate list.
type EstimateListItem struct {
	ID                 string  `json:"id" format:"uuid"`
	Number             string  `json:"number"`
	Status             string  `json:"status" enum:"draft,sent,accepted,declined,expired"`
	DisplayStatus      string  `json:"displayStatus" enum:"draft,sent,accepted,declined,expired"`
	ClientID           string  `json:"clientId" format:"uuid"`
	ClientName         string  `json:"clientName"`
	ProjectID          *string `json:"projectId" nullable:"true" format:"uuid"`
	ProjectName        *string `json:"projectName" nullable:"true"`
	Title              string  `json:"title"`
	Currency           string  `json:"currency"`
	IssueDate          string  `json:"issueDate" format:"date"`
	ValidUntil         string  `json:"validUntil" format:"date"`
	Total              string  `json:"total"`
	ConvertedInvoiceID *string `json:"convertedInvoiceId" nullable:"true" format:"uuid"`
}

// EstimateListFilter narrows the estimate list.
type EstimateListFilter struct {
	ClientID  string `query:"client" format:"uuid"`
	ProjectID string `query:"project" format:"uuid"`
	Status    string `query:"status" enum:"draft,sent,accepted,declined,expired" doc:"expired includes sent estimates past their valid-until date"`
	Archived  bool   `query:"archived" doc:"Include archived estimates"`
	Search    string `query:"q" maxLength:"100" doc:"Matches the number, title or client name"`
	Cursor    string `query:"cursor"`
	Limit     int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

// EstimateListResult is a page of estimates, newest first.
type EstimateListResult struct {
	Items      []EstimateListItem `json:"items"`
	NextCursor *string            `json:"nextCursor" nullable:"true"`
}

// EstimateConvertResult is the estimate and the invoice draft made from it.
type EstimateConvertResult struct {
	Estimate Estimate          `json:"estimate"`
	Invoice  invoicing.Invoice `json:"invoice"`
}

var estimateStatuses = map[string]bool{"draft": true, "sent": true, "accepted": true, "declined": true, "expired": true}

type checkedEstimate struct {
	invoicing.CheckedDraft
	projectID *uuid.UUID
}

// checkEstimate validates an estimate with the invoice rules. Field locations
// for the valid-until date read body.validUntil.
func (s *Service) checkEstimate(ctx context.Context, q *dbq.Queries, in EstimateInput, profileID *uuid.UUID) (checkedEstimate, error) {
	var fe fieldErrors
	var out checkedEstimate
	var project *dbq.ProjectGetRow
	if pid := parseOptionalID(&fe, "body.projectId", in.ProjectID); pid != nil {
		p, err := q.ProjectGet(ctx, *pid)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			fe.add("body.projectId", "no project has this id")
		case err != nil:
			return out, err
		case !sameID(p.ClientID, in.ClientID):
			fe.add("body.projectId", "this project belongs to %s; pick one of this client's projects", p.ClientName)
		default:
			project = &p
			out.projectID = pid
		}
	}

	today := s.today()
	issue := today
	if in.IssueDate != "" {
		if t, ok := parseDate(&fe, "body.issueDate", in.IssueDate); ok {
			issue = t
		}
	}
	valid := issue.AddDate(0, 0, DefaultValidDays)
	if in.ValidUntil != "" {
		if t, ok := parseDate(&fe, "body.validUntil", in.ValidUntil); ok {
			if t.Before(issue) {
				fe.add("body.validUntil", "the valid-until date can't be before the estimate date")
			}
			valid = t
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "Estimate"
	}
	notes := in.Notes
	draft := invoicing.InvoiceDraftInput{
		ClientID: in.ClientID, Currency: in.Currency, IssueDate: issue.Format(dateLayout), DueDate: valid.Format(dateLayout),
		Title: title, Reference: in.Reference, Notes: &notes, Footer: in.Footer, TemplateID: in.TemplateID,
		Discount: in.Discount, TaxBase: in.TaxBase, Lines: in.Lines, Taxes: in.Taxes, Charges: in.Charges,
		BusinessProfileID: in.BusinessProfileID,
	}
	if profileID != nil {
		draft.BusinessProfileID = profileID.String()
	}
	if draft.Currency == "" && project != nil {
		draft.Currency = project.Currency
	}
	if draft.Lines == nil {
		draft.Lines = []invoicing.InvoiceLineInput{}
	}
	checked, err := invoicing.CheckDraft(ctx, q, draft, today)
	var ve *invoicing.ValidationError
	switch {
	case errors.As(err, &ve):
		for _, f := range ve.Fields {
			loc := f.Location
			switch loc {
			case "body.dueDate":
				loc = "body.validUntil"
			case "body.businessProfileId":
				if profileID != nil {
					continue
				}
			}
			fe.add(loc, "%s", strings.ReplaceAll(strings.ReplaceAll(f.Message, "invoices", "estimates"), "the due date", "the valid-until date"))
		}
		if len(ve.Fields) == 0 {
			fe.add("body.lines", "%s", ve.Message)
		}
	case err != nil:
		return out, err
	}
	if err := fe.err("the estimate has problems"); err != nil {
		return out, err
	}
	out.CheckedDraft = checked
	return out, nil
}

// allocateEstimateNumber takes the next estimate number for a profile, using
// its estimate prefix and format. The sequence row stays locked until the
// transaction ends, so concurrent creations take turns, numbers are never
// shared, and a rolled-back creation gives its number back (no gaps). A number
// already used (after the format was changed) is skipped.
func allocateEstimateNumber(ctx context.Context, q *dbq.Queries, profile dbq.BusinessProfile, issue time.Time) (string, error) {
	profileID := profile.ID
	format, prefix := profile.EstimateNumberFormat, profile.EstimatePrefix
	if business.ValidateNumberFormat(format) != nil {
		format = business.DefaultNumberFormat
	}
	year := issue.Year()
	period := business.Period(format, year)
	if err := q.EstimateEnsureSequence(ctx, dbq.EstimateEnsureSequenceParams{BusinessProfileID: profileID, Period: period}); err != nil {
		return "", err
	}
	for range 1000 {
		seq, err := q.EstimateLockSequence(ctx, dbq.EstimateLockSequenceParams{BusinessProfileID: profileID, Period: period})
		if err != nil {
			return "", err
		}
		if err := q.EstimateAdvanceSequence(ctx, dbq.EstimateAdvanceSequenceParams{BusinessProfileID: profileID, Period: period}); err != nil {
			return "", err
		}
		number := business.FormatNumber(format, prefix, year, seq)
		taken, err := q.EstimateNumberTaken(ctx, dbq.EstimateNumberTakenParams{BusinessProfileID: profileID, Number: number})
		if err != nil {
			return "", err
		}
		if !taken {
			return number, nil
		}
	}
	return "", conflict("could not find a free estimate number; contact support")
}

func discountColumns(d *money.Discount) (*string, *decimal.Decimal) {
	if d == nil {
		return nil, nil
	}
	k, v := string(d.Kind), d.Value
	return &k, &v
}

func writeEstimateChildren(ctx context.Context, q *dbq.Queries, id uuid.UUID, c invoicing.CheckedDraft) error {
	if err := q.EstimateDeleteLineItems(ctx, id); err != nil {
		return err
	}
	if err := q.EstimateDeleteTaxes(ctx, id); err != nil {
		return err
	}
	if err := q.EstimateDeleteCharges(ctx, id); err != nil {
		return err
	}
	for i, l := range c.Lines {
		if err := q.EstimateCreateLineItem(ctx, dbq.EstimateCreateLineItemParams{
			EstimateID: id, Position: int32(i), Description: l.Description, Details: l.Details,
			Quantity: l.Quantity, Unit: l.Unit, UnitPrice: l.UnitPrice, Amount: c.Result.Lines[i],
		}); err != nil {
			return err
		}
	}
	for i, t := range c.Taxes {
		amount := decimal.Zero
		if len(c.Result.Taxes) > i {
			amount = c.Result.Taxes[i].Amount
		}
		if err := q.EstimateCreateTax(ctx, dbq.EstimateCreateTaxParams{EstimateID: id, Position: int32(i), Name: t.Name, Rate: t.Rate, Amount: amount}); err != nil {
			return err
		}
	}
	for i, ch := range c.Charges {
		if err := q.EstimateCreateCharge(ctx, dbq.EstimateCreateChargeParams{EstimateID: id, Position: int32(i), Name: ch.Name, Amount: ch.Amount}); err != nil {
			return err
		}
	}
	return nil
}

// CreateEstimate saves a new draft estimate with the next estimate number.
func (s *Service) CreateEstimate(ctx context.Context, in EstimateInput) (Estimate, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		c, err := s.checkEstimate(ctx, q, in, nil)
		if err != nil {
			return err
		}
		number, err := allocateEstimateNumber(ctx, q, c.Profile, c.IssueDate)
		if err != nil {
			return err
		}
		kind, value := discountColumns(c.Discount)
		e, err := q.EstimateCreate(ctx, dbq.EstimateCreateParams{
			BusinessProfileID: c.Profile.ID, ClientID: c.Client.ID, ProjectID: c.projectID, Number: number, Title: c.Title,
			Currency: c.Currency.Code, IssueDate: c.IssueDate, ValidUntil: c.DueDate, Reference: c.Reference, Notes: c.Notes,
			Footer: c.Footer, TaxBase: string(c.TaxBase), DiscountKind: kind, DiscountValue: value, TemplateID: c.TemplateID,
			Subtotal: c.Result.Subtotal, DiscountTotal: c.Result.Discount, TaxTotal: c.Result.TaxTotal,
			ChargeTotal: c.Result.ChargeTotal, Total: c.Result.Total,
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return conflict("the number %s is already used by another estimate; try again", number)
			}
			return err
		}
		id = e.ID
		if err := writeEstimateChildren(ctx, q, e.ID, c.CheckedDraft); err != nil {
			return err
		}
		return audit(ctx, q, "estimate.created", "estimate", e.ID, map[string]any{"number": number})
	})
	if err != nil {
		return Estimate{}, err
	}
	return s.GetEstimate(ctx, id)
}

// UpdateEstimate replaces a draft or sent estimate. Accepted, declined and
// expired estimates are final.
func (s *Service) UpdateEstimate(ctx context.Context, id uuid.UUID, in EstimateInput) (Estimate, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		cur, err := q.EstimateGetForUpdate(ctx, id)
		if err != nil {
			return notFound("estimate", err)
		}
		if cur.Status != "draft" && cur.Status != "sent" {
			return conflict("this estimate is %s and can't be edited; create a new estimate instead", cur.Status)
		}
		if cur.ArchivedAt != nil {
			return conflict("this estimate is archived; restore it before editing")
		}
		if in.BusinessProfileID != "" && in.BusinessProfileID != cur.BusinessProfileID.String() {
			return &ValidationError{Message: "the estimate has problems", Fields: []FieldError{{
				Location: "body.businessProfileId", Message: "an estimate keeps the business profile it was numbered for; create a new estimate for another profile",
			}}}
		}
		c, err := s.checkEstimate(ctx, q, in, &cur.BusinessProfileID)
		if err != nil {
			return err
		}
		kind, value := discountColumns(c.Discount)
		if _, err := q.EstimateUpdate(ctx, dbq.EstimateUpdateParams{
			ID: id, ClientID: c.Client.ID, ProjectID: c.projectID, Title: c.Title, Currency: c.Currency.Code,
			IssueDate: c.IssueDate, ValidUntil: c.DueDate, Reference: c.Reference, Notes: c.Notes, Footer: c.Footer,
			TaxBase: string(c.TaxBase), DiscountKind: kind, DiscountValue: value, TemplateID: c.TemplateID,
			Subtotal: c.Result.Subtotal, DiscountTotal: c.Result.Discount, TaxTotal: c.Result.TaxTotal,
			ChargeTotal: c.Result.ChargeTotal, Total: c.Result.Total,
		}); err != nil {
			return err
		}
		if err := writeEstimateChildren(ctx, q, id, c.CheckedDraft); err != nil {
			return err
		}
		return audit(ctx, q, "estimate.updated", "estimate", id, nil)
	})
	if err != nil {
		return Estimate{}, err
	}
	return s.GetEstimate(ctx, id)
}

// estimateDisplayStatus shows sent estimates past their date as expired.
func estimateDisplayStatus(status string, validUntil, today time.Time) string {
	if status == "sent" && validUntil.Before(today) {
		return "expired"
	}
	return status
}

// SetEstimateStatus moves an estimate along draft → sent → accepted /
// declined / expired. Allowed moves:
//
//	draft    → sent
//	sent     → accepted (only while valid), declined, expired, draft
//	expired  → sent (after moving valid-until forward)
//	declined → sent
func (s *Service) SetEstimateStatus(ctx context.Context, id uuid.UUID, to string) (Estimate, error) {
	if !estimateStatuses[to] {
		return Estimate{}, &ValidationError{Message: "unknown status " + to}
	}
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		e, err := q.EstimateGetForUpdate(ctx, id)
		if err != nil {
			return notFound("estimate", err)
		}
		if e.ArchivedAt != nil {
			return conflict("this estimate is archived; restore it first")
		}
		if e.ConvertedInvoiceID != nil {
			return conflict("this estimate is already on an invoice; its status can't change")
		}
		today := s.today()
		from := e.Status
		ok := false
		switch {
		case from == "draft" && to == "sent":
			if !hasLines(ctx, q, id) {
				return conflict("add at least one line item before sending the estimate")
			}
			ok = true
		case from == "sent" && to == "accepted":
			if e.ValidUntil.Before(today) {
				return conflict("this estimate expired on %s; move its valid-until date forward, then mark it accepted", e.ValidUntil.Format(printDate))
			}
			ok = true
		case from == "sent" && (to == "declined" || to == "expired" || to == "draft"):
			ok = true
		case (from == "expired" || from == "declined") && to == "sent":
			if e.ValidUntil.Before(today) {
				return conflict("this estimate's valid-until date has passed; it can't be sent again as it is. Duplicate it into a new estimate")
			}
			ok = true
		}
		if !ok {
			return conflict("a %s estimate can't be marked %s", from, to)
		}
		if _, err := q.EstimateSetStatus(ctx, dbq.EstimateSetStatusParams{ID: id, Status: to}); err != nil {
			return err
		}
		return audit(ctx, q, "estimate."+to, "estimate", id, map[string]any{"from": from})
	})
	if err != nil {
		return Estimate{}, err
	}
	return s.GetEstimate(ctx, id)
}

func hasLines(ctx context.Context, q *dbq.Queries, id uuid.UUID) bool {
	lines, err := q.EstimateLineItems(ctx, id)
	return err == nil && len(lines) > 0
}

// DeleteEstimate deletes a draft estimate that was never sent. Anything a client
// may have seen stays: archive it instead. Its number is not reused.
func (s *Service) DeleteEstimate(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		number, err := q.EstimateDeleteDraft(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			if _, err := q.EstimateGetForUpdate(ctx, id); err != nil {
				return notFound("estimate", err)
			}
			return conflict("only drafts that were never sent can be deleted; archive this estimate instead")
		}
		if err != nil {
			return err
		}
		return audit(ctx, q, "estimate.deleted", "estimate", id, map[string]any{"number": number})
	})
}

// SetEstimateArchived archives or restores an estimate.
func (s *Service) SetEstimateArchived(ctx context.Context, id uuid.UUID, archived bool) (Estimate, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		if _, err := q.EstimateSetArchived(ctx, dbq.EstimateSetArchivedParams{ID: id, Archived: archived}); err != nil {
			return notFound("estimate", err)
		}
		action := "estimate.restored"
		if archived {
			action = "estimate.archived"
		}
		return audit(ctx, q, action, "estimate", id, nil)
	})
	if err != nil {
		return Estimate{}, err
	}
	return s.GetEstimate(ctx, id)
}

// ConvertEstimate creates an invoice draft from an accepted estimate through
// internal/invoicing and links the two. An estimate converts once; if that
// invoice draft is deleted, the link clears and it can be converted again.
func (s *Service) ConvertEstimate(ctx context.Context, id uuid.UUID) (EstimateConvertResult, error) {
	var invoiceID uuid.UUID
	err := s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		e, err := q.EstimateGetForUpdate(ctx, id)
		if err != nil {
			return notFound("estimate", err)
		}
		if e.ConvertedInvoiceID != nil {
			return conflict("this estimate is already on an invoice; open that invoice instead")
		}
		if e.Status != "accepted" {
			return conflict("only accepted estimates can be converted; mark it accepted first")
		}
		in, err := estimateInvoiceInput(ctx, q, e)
		if err != nil {
			return err
		}
		invoiceID, err = s.invoices.CreateDraftTx(ctx, tx, in)
		if err != nil {
			return err
		}
		if _, err := q.EstimateSetConverted(ctx, dbq.EstimateSetConvertedParams{ID: id, InvoiceID: &invoiceID}); err != nil {
			return err
		}
		return audit(ctx, q, "estimate.converted", "estimate", id, map[string]any{"invoiceId": invoiceID.String()})
	})
	if err != nil {
		return EstimateConvertResult{}, err
	}
	est, err := s.GetEstimate(ctx, id)
	if err != nil {
		return EstimateConvertResult{}, err
	}
	inv, err := s.invoices.Get(ctx, invoiceID)
	if err != nil {
		return EstimateConvertResult{}, err
	}
	return EstimateConvertResult{Estimate: est, Invoice: inv}, nil
}

// estimateInvoiceInput is the invoice draft request for an estimate: the same
// parties, currency, design, lines, taxes, discount and charges. Dates, notes
// and footer come from the usual invoice defaults.
func estimateInvoiceInput(ctx context.Context, q *dbq.Queries, e dbq.Estimate) (invoicing.InvoiceDraftInput, error) {
	lines, err := q.EstimateLineItems(ctx, e.ID)
	if err != nil {
		return invoicing.InvoiceDraftInput{}, err
	}
	taxes, err := q.EstimateTaxes(ctx, e.ID)
	if err != nil {
		return invoicing.InvoiceDraftInput{}, err
	}
	charges, err := q.EstimateCharges(ctx, e.ID)
	if err != nil {
		return invoicing.InvoiceDraftInput{}, err
	}
	ref := e.Reference
	if ref == "" {
		ref = e.Number
	}
	in := invoicing.InvoiceDraftInput{
		BusinessProfileID: e.BusinessProfileID.String(), ClientID: e.ClientID.String(), Currency: e.Currency,
		Reference: ref, TemplateID: e.TemplateID, TaxBase: e.TaxBase, Lines: []invoicing.InvoiceLineInput{},
	}
	if e.DiscountKind != nil && e.DiscountValue != nil {
		in.Discount = &invoicing.InvoiceDiscount{Kind: *e.DiscountKind, Value: e.DiscountValue.String()}
	}
	for _, l := range lines {
		in.Lines = append(in.Lines, invoicing.InvoiceLineInput{
			Description: l.Description, Details: l.Details, Quantity: l.Quantity.String(), Unit: l.Unit, UnitPrice: l.UnitPrice.String(),
		})
	}
	for _, t := range taxes {
		in.Taxes = append(in.Taxes, invoicing.InvoiceTaxInput{Name: t.Name, Rate: t.Rate.String()})
	}
	for _, c := range charges {
		in.Charges = append(in.Charges, invoicing.InvoiceChargeInput{Name: c.Name, Amount: c.Amount.String()})
	}
	return in, nil
}

// GetEstimate returns an estimate with its lines, taxes, charges and totals.
func (s *Service) GetEstimate(ctx context.Context, id uuid.UUID) (Estimate, error) {
	q := dbq.New(s.pool)
	e, err := q.EstimateGet(ctx, id)
	if err != nil {
		return Estimate{}, notFound("estimate", err)
	}
	lines, err := q.EstimateLineItems(ctx, id)
	if err != nil {
		return Estimate{}, err
	}
	taxes, err := q.EstimateTaxes(ctx, id)
	if err != nil {
		return Estimate{}, err
	}
	charges, err := q.EstimateCharges(ctx, id)
	if err != nil {
		return Estimate{}, err
	}
	profile, err := q.GetBusinessProfile(ctx, e.BusinessProfileID)
	if err != nil {
		return Estimate{}, err
	}
	client, err := q.GetClient(ctx, e.ClientID)
	if err != nil {
		return Estimate{}, err
	}
	cur := mustCurrency(e.Currency)
	amt := func(d decimal.Decimal) string { return d.StringFixed(cur.MinorUnits) }

	// The taxable amount comes from the money package, using the stored inputs.
	taxable := decimal.Zero
	if len(lines) > 0 {
		in := money.Input{Currency: cur, TaxBase: money.TaxBase(e.TaxBase)}
		if e.DiscountKind != nil && e.DiscountValue != nil {
			in.Discount = &money.Discount{Kind: money.DiscountKind(*e.DiscountKind), Value: *e.DiscountValue}
		}
		for _, l := range lines {
			in.Lines = append(in.Lines, money.Line{Quantity: l.Quantity, UnitPrice: l.UnitPrice})
		}
		for _, t := range taxes {
			in.Taxes = append(in.Taxes, money.Tax{Name: t.Name, Rate: t.Rate})
		}
		if res, err := money.Calculate(in); err == nil {
			taxable = res.Taxable
		}
	}

	out := Estimate{
		ID: e.ID.String(), BusinessProfileID: e.BusinessProfileID.String(), BusinessName: profile.Name,
		ClientID: e.ClientID.String(), ClientName: client.Name, ProjectID: idString(e.ProjectID), Status: e.Status,
		DisplayStatus: estimateDisplayStatus(e.Status, e.ValidUntil, s.today()), Number: e.Number, Title: e.Title,
		Currency: e.Currency, IssueDate: e.IssueDate.Format(dateLayout), ValidUntil: e.ValidUntil.Format(dateLayout),
		Reference: e.Reference, Notes: e.Notes, Footer: e.Footer, TemplateID: e.TemplateID, TaxBase: e.TaxBase,
		Lines: []invoicing.InvoiceLine{}, Taxes: []invoicing.InvoiceTax{}, Charges: []invoicing.InvoiceCharge{},
		Subtotal: amt(e.Subtotal), DiscountTotal: amt(e.DiscountTotal), Taxable: amt(taxable), TaxTotal: amt(e.TaxTotal),
		ChargeTotal: amt(e.ChargeTotal), Total: amt(e.Total),
		Editable: (e.Status == "draft" || e.Status == "sent") && e.ArchivedAt == nil && e.ConvertedInvoiceID == nil,
		SentAt:   e.SentAt, DecidedAt: e.DecidedAt, ConvertedInvoiceID: idString(e.ConvertedInvoiceID),
		ConvertedAt: e.ConvertedAt, ArchivedAt: e.ArchivedAt, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
	if e.ProjectID != nil {
		if p, err := q.ProjectGet(ctx, *e.ProjectID); err == nil {
			out.ProjectName = &p.Name
		}
	}
	if e.ConvertedInvoiceID != nil {
		if inv, err := q.WorkGetInvoice(ctx, *e.ConvertedInvoiceID); err == nil {
			out.ConvertedInvoiceNumber = inv.Number
		}
	}
	if e.DiscountKind != nil && e.DiscountValue != nil {
		v := e.DiscountValue.String()
		if *e.DiscountKind == string(money.DiscountFixed) {
			v = amt(*e.DiscountValue)
		}
		out.Discount = &invoicing.InvoiceDiscount{Kind: *e.DiscountKind, Value: v}
	}
	for _, l := range lines {
		out.Lines = append(out.Lines, invoicing.InvoiceLine{
			Description: l.Description, Details: l.Details, Quantity: l.Quantity.String(), Unit: l.Unit,
			UnitPrice: invoicing.UnitPriceString(l.UnitPrice, cur.MinorUnits), Amount: amt(l.Amount),
		})
	}
	for _, t := range taxes {
		out.Taxes = append(out.Taxes, invoicing.InvoiceTax{Name: t.Name, Rate: t.Rate.String(), Amount: amt(t.Amount)})
	}
	for _, c := range charges {
		out.Charges = append(out.Charges, invoicing.InvoiceCharge{Name: c.Name, Amount: amt(c.Amount)})
	}
	return out, nil
}

// ListEstimates returns a page of estimates, newest first.
func (s *Service) ListEstimates(ctx context.Context, f EstimateListFilter) (EstimateListResult, error) {
	var fe fieldErrors
	today := s.today()
	p := dbq.EstimateListParams{IncludeArchived: f.Archived, Status: f.Status, Today: today, Q: likePattern(f.Search)}
	p.ClientID = parseOptionalID(&fe, "query.client", f.ClientID)
	p.ProjectID = parseOptionalID(&fe, "query.project", f.ProjectID)
	if f.Status != "" && !estimateStatuses[f.Status] {
		fe.add("query.status", "must be draft, sent, accepted, declined or expired")
	}
	if f.Cursor != "" {
		p.AfterAt, p.AfterID = cursorTimeID(&fe, f.Cursor)
		p.HasCursor = true
	}
	if err := fe.err("the filter has problems"); err != nil {
		return EstimateListResult{}, err
	}
	limit := pageLimit(f.Limit)
	p.Lim = int32(limit + 1)
	rows, err := dbq.New(s.pool).EstimateList(ctx, p)
	if err != nil {
		return EstimateListResult{}, err
	}
	out := EstimateListResult{Items: []EstimateListItem{}}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		c := timeCursor(last.CreatedAt, last.ID)
		out.NextCursor = &c
	}
	for _, r := range rows {
		cur := mustCurrency(r.Currency)
		out.Items = append(out.Items, EstimateListItem{
			ID: r.ID.String(), Number: r.Number, Status: r.Status, DisplayStatus: estimateDisplayStatus(r.Status, r.ValidUntil, today),
			ClientID: r.ClientID.String(), ClientName: r.ClientName, ProjectID: idString(r.ProjectID), ProjectName: r.ProjectName,
			Title: r.Title, Currency: r.Currency, IssueDate: r.IssueDate.Format(dateLayout), ValidUntil: r.ValidUntil.Format(dateLayout),
			Total: r.Total.StringFixed(cur.MinorUnits), ConvertedInvoiceID: idString(r.ConvertedInvoiceID),
		})
	}
	return out, nil
}

func sameID(id uuid.UUID, raw string) bool {
	other, err := uuid.Parse(strings.TrimSpace(raw))
	return err == nil && other == id
}
