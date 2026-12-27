// Package invoicing is the invoice domain: drafts, calculation (through
// internal/money), numbering, issuing, voiding, and turning an invoice into a
// printable document.
//
// Rules: drafts can change freely; issued invoices never change (only void);
// numbers are assigned at issue, gap-free per business profile; an issued
// invoice prints only from the snapshots frozen when it was issued.
package invoicing

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/document"
	"invoice-studio/api/internal/money"
	"invoice-studio/api/internal/platform/database"
	"invoice-studio/api/internal/platform/storage"
	"invoice-studio/api/internal/render"
)

// Service runs invoice operations against the database.
type Service struct {
	pool     *pgxpool.Pool
	store    storage.Storage
	renderer *render.Renderer
	// Now returns the current time; tests may replace it.
	Now func() time.Time
}

// New returns a Service. renderer may be nil (previews and PDFs then fail).
func New(pool *pgxpool.Pool, store storage.Storage, renderer *render.Renderer) *Service {
	return &Service{pool: pool, store: store, renderer: renderer, Now: time.Now}
}

// today is the current calendar date (server local time) at UTC midnight,
// matching how DATE columns come back from the database.
func (s *Service) today() time.Time {
	y, m, d := s.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *Service) tx(ctx context.Context, fn func(q *dbq.Queries) error) error {
	return database.InTx(ctx, s.pool, func(tx pgx.Tx) error { return fn(dbq.New(tx)) })
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Create saves a new draft.
func (s *Service) Create(ctx context.Context, in InvoiceDraftInput) (Invoice, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(q *dbq.Queries) error {
		d, err := resolve(ctx, q, in, s.today())
		if err != nil {
			return err
		}
		inv, err := createDraft(ctx, q, d, nil)
		id = inv.ID
		return err
	})
	if err != nil {
		return Invoice{}, err
	}
	return s.Get(ctx, id)
}

func createDraft(ctx context.Context, q *dbq.Queries, d draft, replaces *uuid.UUID) (dbq.Invoice, error) {
	kind, value := d.discountColumns()
	issue, due := d.issueDate, d.dueDate
	inv, err := q.CreateInvoice(ctx, dbq.CreateInvoiceParams{
		BusinessProfileID: d.profile.ID, ClientID: d.client.ID, Title: d.title, Currency: d.currency.Code,
		IssueDate: &issue, DueDate: &due, Reference: d.reference, Notes: d.notes, Footer: d.footer,
		TaxBase: string(d.taxBase), DiscountKind: kind, DiscountValue: value, TemplateID: d.templateID,
		Subtotal: d.result.Subtotal, DiscountTotal: d.result.Discount, TaxTotal: d.result.TaxTotal,
		ChargeTotal: d.result.ChargeTotal, Total: d.result.Total, ReplacesInvoiceID: replaces,
	})
	if err != nil {
		return inv, err
	}
	return inv, writeChildren(ctx, q, inv.ID, d)
}

// Update replaces a draft wholesale. Issued and void invoices can't change.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in InvoiceDraftInput) (Invoice, error) {
	err := s.tx(ctx, func(q *dbq.Queries) error {
		cur, err := q.GetInvoiceForUpdate(ctx, id)
		if err != nil {
			return notFound(err)
		}
		if cur.Status != "draft" {
			return conflict("this invoice is %s and can't be edited; duplicate it to make a new draft", cur.Status)
		}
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
		if err := releaseRemoved(ctx, q, id, d); err != nil {
			return err
		}
		return writeChildren(ctx, q, id, d)
	})
	if err != nil {
		return Invoice{}, err
	}
	return s.Get(ctx, id)
}

// Delete removes a draft. Issued invoices are voided instead.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(q *dbq.Queries) error {
		cur, err := q.GetInvoiceForUpdate(ctx, id)
		if err != nil {
			return notFound(err)
		}
		if cur.Status != "draft" {
			return conflict("only drafts can be deleted; void an issued invoice instead")
		}
		_, err = q.DeleteInvoiceDraft(ctx, id)
		return err
	})
}

// Duplicate copies any invoice into a new draft dated today.
func (s *Service) Duplicate(ctx context.Context, id uuid.UUID) (Invoice, error) {
	var newID uuid.UUID
	err := s.tx(ctx, func(q *dbq.Queries) error {
		inv, err := duplicate(ctx, q, id, s.today(), nil)
		newID = inv.ID
		return err
	})
	if err != nil {
		return Invoice{}, err
	}
	return s.Get(ctx, newID)
}

func duplicate(ctx context.Context, q *dbq.Queries, id uuid.UUID, today time.Time, replaces *uuid.UUID) (dbq.Invoice, error) {
	src, err := q.GetInvoice(ctx, id)
	if err != nil {
		return src, notFound(err)
	}
	lines, err := q.ListInvoiceLineItems(ctx, id)
	if err != nil {
		return src, err
	}
	taxes, err := q.ListInvoiceTaxes(ctx, id)
	if err != nil {
		return src, err
	}
	charges, err := q.ListInvoiceCharges(ctx, id)
	if err != nil {
		return src, err
	}
	d, err := fromStored(src, lines, taxes, charges)
	if err != nil {
		return src, err
	}
	d = d.withoutSources()
	d.profile = dbq.BusinessProfile{ID: src.BusinessProfileID}
	d.client = dbq.Client{ID: src.ClientID}
	d.title, d.reference, d.notes, d.footer, d.templateID = src.Title, src.Reference, src.Notes, src.Footer, src.TemplateID
	d.issueDate = today
	d.dueDate = today
	if src.IssueDate != nil && src.DueDate != nil {
		d.dueDate = today.Add(src.DueDate.Sub(*src.IssueDate)) // keep the same terms
	}
	if len(d.lines) > 0 {
		if d.result, err = money.Calculate(d.calcInput(nil)); err != nil {
			return src, err
		}
	}
	return createDraft(ctx, q, d, replaces)
}

// Get returns an invoice with its lines, taxes, charges and totals.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Invoice, error) {
	q := dbq.New(s.pool)
	inv, err := q.GetInvoice(ctx, id)
	if err != nil {
		return Invoice{}, notFound(err)
	}
	lines, err := q.ListInvoiceLineItems(ctx, id)
	if err != nil {
		return Invoice{}, err
	}
	taxes, err := q.ListInvoiceTaxes(ctx, id)
	if err != nil {
		return Invoice{}, err
	}
	charges, err := q.ListInvoiceCharges(ctx, id)
	if err != nil {
		return Invoice{}, err
	}
	businessName, clientName, err := partyNames(ctx, q, inv)
	if err != nil {
		return Invoice{}, err
	}
	return toAPI(inv, lines, taxes, charges, businessName, clientName, s.today())
}

// partyNames returns the names printed on the invoice: frozen for issued
// invoices, live for drafts.
func partyNames(ctx context.Context, q *dbq.Queries, inv dbq.Invoice) (string, string, error) {
	if inv.Status != "draft" {
		var b document.BusinessSnapshot
		var c document.ClientSnapshot
		if json.Unmarshal(inv.BusinessSnapshot, &b) == nil && json.Unmarshal(inv.ClientSnapshot, &c) == nil {
			return b.Name, c.Name, nil
		}
	}
	p, err := q.GetBusinessProfile(ctx, inv.BusinessProfileID)
	if err != nil {
		return "", "", err
	}
	c, err := q.GetClient(ctx, inv.ClientID)
	if err != nil {
		return "", "", err
	}
	return p.Name, c.Name, nil
}

func toAPI(inv dbq.Invoice, lines []dbq.InvoiceLineItem, taxes []dbq.InvoiceTax, charges []dbq.InvoiceCharge, businessName, clientName string, today time.Time) (Invoice, error) {
	cur, err := money.Lookup(inv.Currency)
	if err != nil {
		return Invoice{}, err
	}
	amt := func(d decimal.Decimal) string { return d.StringFixed(cur.MinorUnits) }

	// Taxable amount and balance come from the money package, using the stored inputs.
	taxable, balance := decimal.Zero, decimal.Zero
	if len(lines) > 0 {
		d, err := fromStored(inv, lines, taxes, charges)
		if err != nil {
			return Invoice{}, err
		}
		var paid []decimal.Decimal
		if inv.AmountPaid.IsPositive() {
			paid = []decimal.Decimal{inv.AmountPaid}
		}
		if res, err := money.Calculate(d.calcInput(paid)); err == nil {
			taxable, balance = res.Taxable, res.Balance
		}
	}

	out := Invoice{
		ID: inv.ID.String(), BusinessProfileID: inv.BusinessProfileID.String(), BusinessName: businessName,
		ClientID: inv.ClientID.String(), ClientName: clientName, Status: inv.Status,
		DisplayStatus: displayStatus(inv.Status, inv.Total, inv.AmountPaid, inv.DueDate, today),
		Number:        inv.Number, Title: inv.Title, Currency: inv.Currency,
		IssueDate: dateString(inv.IssueDate), DueDate: dateString(inv.DueDate),
		Reference: inv.Reference, Notes: inv.Notes, Footer: inv.Footer, TemplateID: inv.TemplateID, TaxBase: inv.TaxBase,
		Lines: []InvoiceLine{}, Taxes: []InvoiceTax{}, Charges: []InvoiceCharge{},
		Subtotal: amt(inv.Subtotal), DiscountTotal: amt(inv.DiscountTotal), Taxable: amt(taxable),
		TaxTotal: amt(inv.TaxTotal), ChargeTotal: amt(inv.ChargeTotal), Total: amt(inv.Total),
		AmountPaid: amt(inv.AmountPaid), Balance: amt(balance),
		IssuedAt: inv.IssuedAt, VoidedAt: inv.VoidedAt, VoidReason: inv.VoidReason,
		CreatedAt: inv.CreatedAt, UpdatedAt: inv.UpdatedAt,
	}
	if inv.ReplacesInvoiceID != nil {
		r := inv.ReplacesInvoiceID.String()
		out.ReplacesInvoiceID = &r
	}
	if inv.DiscountKind != nil && inv.DiscountValue != nil {
		v := inv.DiscountValue.String()
		if *inv.DiscountKind == string(money.DiscountFixed) {
			v = amt(*inv.DiscountValue)
		}
		out.Discount = &InvoiceDiscount{Kind: *inv.DiscountKind, Value: v}
	}
	for _, l := range lines {
		out.Lines = append(out.Lines, InvoiceLine{
			Description: l.Description, Details: l.Details, Quantity: l.Quantity.String(), Unit: l.Unit,
			UnitPrice: priceString(l.UnitPrice, cur.MinorUnits), Amount: amt(l.Amount), Source: l.Source,
		})
	}
	for _, t := range taxes {
		out.Taxes = append(out.Taxes, InvoiceTax{Name: t.Name, Rate: t.Rate.String(), Amount: amt(t.Amount)})
	}
	for _, c := range charges {
		out.Charges = append(out.Charges, InvoiceCharge{Name: c.Name, Amount: amt(c.Amount), Source: c.Source})
	}
	return out, nil
}

// displayStatus combines the stored status with payment state.
func displayStatus(status string, total, paid decimal.Decimal, due *time.Time, today time.Time) string {
	switch {
	case status != "issued":
		return status
	case paid.GreaterThanOrEqual(total):
		return "paid"
	case due != nil && due.Before(today):
		return "overdue"
	case paid.IsPositive():
		return "partial"
	default:
		return "unpaid"
	}
}

func dateString(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

// priceString shows a unit price with at least the currency's minor units and
// up to the 4 places it is stored with: 47.5 → "47.50", 0.125 → "0.125".
func priceString(d decimal.Decimal, minor int32) string {
	s := d.String()
	places := int32(0)
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			places = int32(len(s) - 1 - i)
			break
		}
	}
	if places < minor {
		return d.StringFixed(minor)
	}
	return s
}
