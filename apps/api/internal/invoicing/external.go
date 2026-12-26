package invoicing

// Entry points for other features (estimates, work logs, expenses) that create
// or extend invoice drafts. They run inside the caller's transaction, so the
// caller can link its own records to the invoice atomically, and they go
// through the same validation and calculation as the invoice API.

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// CreateDraftTx creates a draft invoice inside tx, exactly as Create does, and
// returns its id. Read it with Get once tx has committed.
func (s *Service) CreateDraftTx(ctx context.Context, tx pgx.Tx, in InvoiceDraftInput) (uuid.UUID, error) {
	return s.CreateDraftFromTx(ctx, tx, in, map[string]any{"source": "work"})
}

// CreateDraftFromTx is CreateDraftTx with the audit entry's data chosen by the
// caller (for example {"source": "recurring", "scheduleId": …}).
func (s *Service) CreateDraftFromTx(ctx context.Context, tx pgx.Tx, in InvoiceDraftInput, auditData map[string]any) (uuid.UUID, error) {
	q := dbq.New(tx)
	d, err := resolve(ctx, q, in, s.today())
	if err != nil {
		return uuid.Nil, err
	}
	inv, err := createDraft(ctx, q, d, nil)
	if err != nil {
		return uuid.Nil, err
	}
	return inv.ID, audit(ctx, q, "invoice.created", inv.ID, auditData)
}

// SourceEdit decides what happens to one line that carries the source being
// edited: return nil to remove the line, or the line to keep in its place.
type SourceEdit func(InvoiceLineInput) *InvoiceLineInput

// SourceEditResult counts what EditSourceLinesTx changed.
type SourceEditResult struct {
	LinesRemoved   int
	LinesUpdated   int
	ChargesRemoved int
}

// Changed reports whether anything on the draft changed.
func (r SourceEditResult) Changed() bool {
	return r.LinesRemoved+r.LinesUpdated+r.ChargesRemoved > 0
}

// EditSourceLinesTx changes the lines (through edit) and removes the charges
// whose source is source, then recalculates the draft, inside tx. Lines and
// charges typed by hand or from other sources are kept as they are. A draft
// may end up with no lines. It returns a *ConflictError when the invoice is no
// longer a draft and ErrNotFound when it doesn't exist.
func (s *Service) EditSourceLinesTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, source string, edit SourceEdit) (SourceEditResult, error) {
	var res SourceEditResult
	if source == "" {
		return res, nil
	}
	q := dbq.New(tx)
	cur, err := q.GetInvoiceForUpdate(ctx, id)
	if err != nil {
		return res, notFound(err)
	}
	if cur.Status != "draft" {
		return res, conflict("invoice %s is %s and can't change", invoiceLabel(cur), cur.Status)
	}
	in, err := storedInput(ctx, q, cur)
	if err != nil {
		return res, err
	}
	lines := in.Lines[:0:0]
	for _, l := range in.Lines {
		if l.Source != source {
			lines = append(lines, l)
			continue
		}
		if repl := edit(l); repl != nil {
			lines = append(lines, *repl)
			res.LinesUpdated++
		} else {
			res.LinesRemoved++
		}
	}
	charges := in.Charges[:0:0]
	for _, c := range in.Charges {
		if c.Source == source {
			res.ChargesRemoved++
			continue
		}
		charges = append(charges, c)
	}
	if !res.Changed() {
		return res, nil
	}
	in.Lines, in.Charges = lines, charges
	if len(in.Lines) == 0 {
		// Nothing left to discount: a fixed discount larger than nothing would not validate.
		in.Discount = nil
	}
	return res, s.rewriteDraft(ctx, q, id, in)
}

// AppendToDraftTx adds lines and charges to the end of an existing draft inside
// tx and recalculates it. It returns a *ConflictError when the invoice is no
// longer a draft and ErrNotFound when it doesn't exist.
func (s *Service) AppendToDraftTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, lines []InvoiceLineInput, charges []InvoiceChargeInput) error {
	q := dbq.New(tx)
	cur, err := q.GetInvoiceForUpdate(ctx, id)
	if err != nil {
		return notFound(err)
	}
	if cur.Status != "draft" {
		return conflict("invoice %s is %s and can't change; choose a draft invoice or create a new one", invoiceLabel(cur), cur.Status)
	}
	in, err := storedInput(ctx, q, cur)
	if err != nil {
		return err
	}
	in.Lines = append(in.Lines, lines...)
	in.Charges = append(in.Charges, charges...)
	return s.rewriteDraft(ctx, q, id, in)
}

// rewriteDraft validates in and stores it as draft id (already locked).
func (s *Service) rewriteDraft(ctx context.Context, q *dbq.Queries, id uuid.UUID, in InvoiceDraftInput) error {
	d, err := resolve(ctx, q, in, s.today())
	if err != nil {
		return err
	}
	kind, value := d.discountColumns()
	issue, due := d.issueDate, d.dueDate
	if _, err := q.UpdateInvoiceDraft(ctx, dbq.UpdateInvoiceDraftParams{
		ID: id, BusinessProfileID: d.profile.ID, ClientID: d.client.ID, Title: d.title, Currency: d.currency.Code,
		IssueDate: &issue, DueDate: &due, Reference: d.reference, Notes: d.notes, Footer: d.footer,
		TaxBase: string(d.taxBase), DiscountKind: kind, DiscountValue: value, TemplateID: d.templateID,
		Subtotal: d.result.Subtotal, DiscountTotal: d.result.Discount, TaxTotal: d.result.TaxTotal,
		ChargeTotal: d.result.ChargeTotal, Total: d.result.Total,
	}); err != nil {
		return err
	}
	return writeChildren(ctx, q, id, d)
}

func invoiceLabel(inv dbq.Invoice) string {
	if inv.Number != nil {
		return *inv.Number
	}
	return "draft"
}

// storedInput rebuilds the draft request that would recreate a stored draft.
func storedInput(ctx context.Context, q *dbq.Queries, inv dbq.Invoice) (InvoiceDraftInput, error) {
	lines, err := q.ListInvoiceLineItems(ctx, inv.ID)
	if err != nil {
		return InvoiceDraftInput{}, err
	}
	taxes, err := q.ListInvoiceTaxes(ctx, inv.ID)
	if err != nil {
		return InvoiceDraftInput{}, err
	}
	charges, err := q.ListInvoiceCharges(ctx, inv.ID)
	if err != nil {
		return InvoiceDraftInput{}, err
	}
	notes, footer := inv.Notes, inv.Footer
	in := InvoiceDraftInput{
		BusinessProfileID: inv.BusinessProfileID.String(), ClientID: inv.ClientID.String(), Currency: inv.Currency,
		Title: inv.Title, Reference: inv.Reference, Notes: &notes, Footer: &footer, TemplateID: inv.TemplateID,
		TaxBase: inv.TaxBase,
	}
	if inv.IssueDate != nil {
		in.IssueDate = inv.IssueDate.Format(dateLayout)
	}
	if inv.DueDate != nil {
		in.DueDate = inv.DueDate.Format(dateLayout)
	}
	if inv.DiscountKind != nil && inv.DiscountValue != nil {
		in.Discount = &InvoiceDiscount{Kind: *inv.DiscountKind, Value: inv.DiscountValue.String()}
	}
	for _, l := range lines {
		in.Lines = append(in.Lines, InvoiceLineInput{
			Description: l.Description, Details: l.Details, Quantity: l.Quantity.String(), Unit: l.Unit, UnitPrice: l.UnitPrice.String(),
			Source: l.Source,
		})
	}
	for _, t := range taxes {
		in.Taxes = append(in.Taxes, InvoiceTaxInput{Name: t.Name, Rate: t.Rate.String()})
	}
	for _, c := range charges {
		in.Charges = append(in.Charges, InvoiceChargeInput{Name: c.Name, Amount: c.Amount.String(), Source: c.Source})
	}
	return in, nil
}

// CheckedDraft is a draft request validated and calculated with the invoice
// rules (defaults applied, every amount from internal/money). Estimates use it
// so quotes and invoices can never calculate differently.
type CheckedDraft struct {
	Profile    dbq.BusinessProfile
	Client     dbq.Client
	Currency   money.Currency
	IssueDate  time.Time
	DueDate    time.Time
	Title      string
	Reference  string
	Notes      string
	Footer     string
	TemplateID string
	TaxBase    money.TaxBase
	Discount   *money.Discount
	Lines      []CheckedLine
	Taxes      []money.Tax
	Charges    []money.Charge
	Result     money.Result // zero when there are no lines
}

// CheckedLine is one validated line item.
type CheckedLine struct {
	Description, Details, Unit string
	Quantity, UnitPrice        decimal.Decimal
}

// CheckDraft validates a draft request without saving anything. Errors are
// *ValidationError with the same field locations as the invoice API.
func CheckDraft(ctx context.Context, q *dbq.Queries, in InvoiceDraftInput, today time.Time) (CheckedDraft, error) {
	d, err := resolve(ctx, q, in, today)
	if err != nil {
		return CheckedDraft{}, err
	}
	out := CheckedDraft{
		Profile: d.profile, Client: d.client, Currency: d.currency, IssueDate: d.issueDate, DueDate: d.dueDate,
		Title: d.title, Reference: d.reference, Notes: d.notes, Footer: d.footer, TemplateID: d.templateID,
		TaxBase: d.taxBase, Discount: d.discount, Taxes: d.taxes, Charges: d.charges, Result: d.result,
	}
	for _, l := range d.lines {
		out.Lines = append(out.Lines, CheckedLine{Description: l.description, Details: l.details, Unit: l.unit, Quantity: l.quantity, UnitPrice: l.unitPrice})
	}
	return out, nil
}

// FormatUnitPrice formats a unit price for printing the way invoices do,
// keeping sub-cent precision when a price has it.
func FormatUnitPrice(cur money.Currency, d decimal.Decimal) string { return formatPrice(cur, d) }

// UnitPriceString is a unit price for the API: at least the currency's minor
// units, up to the 4 places it is stored with.
func UnitPriceString(d decimal.Decimal, minor int32) string { return priceString(d, minor) }
