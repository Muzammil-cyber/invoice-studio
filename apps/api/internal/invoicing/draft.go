package invoicing

import (
	"context"
	"errors"
	"fmt"
	"invoice-studio/api/internal/templates"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

const dateLayout = "2006-01-02"

// Limits keep amounts inside NUMERIC(20,4) with room for totals.
var maxAmount = decimal.New(1, 13)

type line struct {
	description, details, unit string
	quantity, unitPrice        decimal.Decimal
	source                     string // see InvoiceLineInput.Source
}

// draft is a validated InvoiceDraftInput with every default applied and amounts calculated.
type draft struct {
	profile    dbq.BusinessProfile
	client     dbq.Client
	currency   money.Currency
	issueDate  time.Time
	dueDate    time.Time
	title      string
	reference  string
	notes      string
	footer     string
	templateID string
	taxBase    money.TaxBase
	discount   *money.Discount
	lines      []line
	taxes      []money.Tax
	charges    []money.Charge
	// chargeSources[i] is where charges[i] came from (empty when typed).
	chargeSources []string
	result        money.Result // zero when there are no lines yet
}

// resolve validates a draft request and fills in defaults from the business
// profile and client. Every problem is reported with its field location.
func resolve(ctx context.Context, q *dbq.Queries, in InvoiceDraftInput, today time.Time) (draft, error) {
	var fe fieldErrors
	var d draft

	// Business profile: the one named, or the default.
	if in.BusinessProfileID == "" {
		p, err := q.InvoiceGetDefaultBusinessProfile(ctx)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			fe.add("body.businessProfileId", "add a business profile in Settings before creating invoices")
		case err != nil:
			return d, err
		default:
			d.profile = p
		}
	} else if id, err := uuid.Parse(in.BusinessProfileID); err != nil {
		fe.add("body.businessProfileId", "must be a valid id")
	} else {
		p, err := q.GetBusinessProfile(ctx, id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			fe.add("body.businessProfileId", "no business profile has this id")
		case err != nil:
			return d, err
		case p.ArchivedAt != nil:
			fe.add("body.businessProfileId", "this business profile is archived; restore it or pick another")
		default:
			d.profile = p
		}
	}

	if id, err := uuid.Parse(in.ClientID); err != nil {
		fe.add("body.clientId", "choose a client")
	} else {
		c, err := q.GetClient(ctx, id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			fe.add("body.clientId", "no client has this id")
		case err != nil:
			return d, err
		case c.ArchivedAt != nil:
			fe.add("body.clientId", "this client is archived; restore it or pick another")
		default:
			d.client = c
		}
	}
	if len(fe) > 0 {
		// Defaults below depend on the profile and client.
		return d, fe.err()
	}

	code := in.Currency
	if code == "" && d.client.DefaultCurrency != nil {
		code = *d.client.DefaultCurrency
	}
	if code == "" {
		code = d.profile.DefaultCurrency
	}
	cur, curErr := money.Lookup(code)
	curOK := curErr == nil
	if !curOK {
		fe.add("body.currency", "%s is not a supported currency", code)
	}
	d.currency = cur

	d.issueDate = today
	if in.IssueDate != "" {
		if t, err := time.Parse(dateLayout, in.IssueDate); err != nil {
			fe.add("body.issueDate", "must be a date like 2027-01-05")
		} else {
			d.issueDate = t
		}
	}
	terms := int(d.profile.DefaultPaymentTerms)
	if d.client.PaymentTerms != nil {
		terms = int(*d.client.PaymentTerms)
	}
	d.dueDate = d.issueDate.AddDate(0, 0, terms)
	if in.DueDate != "" {
		if t, err := time.Parse(dateLayout, in.DueDate); err != nil {
			fe.add("body.dueDate", "must be a date like 2027-01-19")
		} else if t.Before(d.issueDate) {
			fe.add("body.dueDate", "the due date can't be before the issue date")
		} else {
			d.dueDate = t
		}
	}

	d.title = strings.TrimSpace(in.Title)
	if d.title == "" {
		d.title = "Invoice"
	}
	d.reference = strings.TrimSpace(in.Reference)
	d.notes = d.profile.DefaultNotes
	if in.Notes != nil {
		d.notes = *in.Notes
	}
	d.footer = d.profile.DefaultFooter
	if in.Footer != nil {
		d.footer = *in.Footer
	}
	d.templateID = in.TemplateID
	if d.templateID == "" {
		d.templateID = d.profile.DefaultTemplateID
	}
	if _, err := templates.Lookup(ctx, q, d.templateID); err != nil {
		if !errors.Is(err, templates.ErrNotFound) {
			return draft{}, err
		}
		if in.TemplateID == "" {
			d.templateID = "grid" // the profile names a template that no longer exists
		} else {
			fe.add("body.templateId", "no template has this id")
		}
	}

	switch in.TaxBase {
	case "", string(money.TaxAfterDiscount):
		d.taxBase = money.TaxAfterDiscount
	case string(money.TaxBeforeDiscount):
		d.taxBase = money.TaxBeforeDiscount
	default:
		fe.add("body.taxBase", "must be after_discount or before_discount")
	}

	if in.Discount != nil {
		v, ok := parseAmount(&fe, "body.discount.value", in.Discount.Value, 4)
		switch in.Discount.Kind {
		case string(money.DiscountPercent):
			if ok && v.GreaterThan(decimal.NewFromInt(100)) {
				fe.add("body.discount.value", "a percentage discount must be between 0 and 100")
			}
		case string(money.DiscountFixed):
			if ok && curOK && !v.Equal(cur.Round(v)) {
				fe.add("body.discount.value", "%s amounts have at most %d decimal places", cur.Code, cur.MinorUnits)
			}
		default:
			fe.add("body.discount.kind", "must be percent or fixed")
		}
		d.discount = &money.Discount{Kind: money.DiscountKind(in.Discount.Kind), Value: v}
	}

	for i, l := range in.Lines {
		loc := fmt.Sprintf("body.lines[%d]", i)
		ln := line{description: strings.TrimSpace(l.Description), details: strings.TrimSpace(l.Details), unit: strings.TrimSpace(l.Unit), source: cleanSource(l.Source)}
		if ln.description == "" {
			fe.add(loc+".description", "describe the work or product")
		}
		if v, ok := parseAmount(&fe, loc+".quantity", l.Quantity, 4); ok {
			if !v.IsPositive() {
				fe.add(loc+".quantity", "the quantity must be greater than 0")
			}
			ln.quantity = v
		}
		if v, ok := parseAmount(&fe, loc+".unitPrice", l.UnitPrice, 4); ok {
			ln.unitPrice = v
		}
		d.lines = append(d.lines, ln)
	}

	for i, t := range in.Taxes {
		loc := fmt.Sprintf("body.taxes[%d]", i)
		name := strings.TrimSpace(t.Name)
		if name == "" {
			fe.add(loc+".name", "give the tax a name, such as GST or VAT")
		}
		v, ok := parseAmount(&fe, loc+".rate", t.Rate, 4)
		if ok && v.GreaterThan(decimal.NewFromInt(100)) {
			fe.add(loc+".rate", "a tax rate must be between 0 and 100")
		}
		d.taxes = append(d.taxes, money.Tax{Name: name, Rate: v})
	}

	for i, c := range in.Charges {
		loc := fmt.Sprintf("body.charges[%d]", i)
		name := strings.TrimSpace(c.Name)
		if name == "" {
			fe.add(loc+".name", "give the charge a name, such as Courier")
		}
		v, ok := parseAmount(&fe, loc+".amount", c.Amount, 4)
		if ok && curOK && !v.Equal(cur.Round(v)) {
			fe.add(loc+".amount", "%s amounts have at most %d decimal places", cur.Code, cur.MinorUnits)
		}
		d.charges = append(d.charges, money.Charge{Name: name, Amount: v})
		d.chargeSources = append(d.chargeSources, cleanSource(c.Source))
	}

	if len(fe) > 0 {
		return d, fe.err()
	}
	if len(d.lines) > 0 {
		res, err := money.Calculate(d.calcInput(nil))
		if err != nil {
			if strings.Contains(err.Error(), "discount cannot be more than the subtotal") {
				fe.add("body.discount.value", "the discount can't be more than the subtotal")
				return d, fe.err()
			}
			return d, &ValidationError{Message: err.Error()}
		}
		d.result = res
	}
	return d, nil
}

// cleanSource keeps a line source short and printable; sources are internal
// references, never shown on documents.
func cleanSource(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 200 {
		return ""
	}
	return s
}

// parseAmount parses a non-negative decimal string with at most places decimals.
func parseAmount(fe *fieldErrors, loc, s string, places int32) (decimal.Decimal, bool) {
	v, err := decimal.NewFromString(strings.TrimSpace(s))
	switch {
	case err != nil:
		fe.add(loc, "must be a number, like 12.50")
	case v.IsNegative():
		fe.add(loc, "can't be negative")
	case !v.Equal(v.Round(places)):
		fe.add(loc, "use at most %d decimal places", places)
	case v.GreaterThanOrEqual(maxAmount):
		fe.add(loc, "is too large")
	default:
		return v, true
	}
	return decimal.Zero, false
}

func (d draft) calcInput(payments []decimal.Decimal) money.Input {
	in := money.Input{Currency: d.currency, Discount: d.discount, TaxBase: d.taxBase, Taxes: d.taxes, Charges: d.charges, Payments: payments}
	for _, l := range d.lines {
		in.Lines = append(in.Lines, money.Line{Quantity: l.quantity, UnitPrice: l.unitPrice})
	}
	return in
}

func (d draft) discountColumns() (*string, *decimal.Decimal) {
	if d.discount == nil {
		return nil, nil
	}
	k, v := string(d.discount.Kind), d.discount.Value
	return &k, &v
}

// writeChildren replaces an invoice's lines, taxes and charges.
func writeChildren(ctx context.Context, q *dbq.Queries, id uuid.UUID, d draft) error {
	if err := q.DeleteInvoiceLineItems(ctx, id); err != nil {
		return err
	}
	if err := q.DeleteInvoiceTaxes(ctx, id); err != nil {
		return err
	}
	if err := q.DeleteInvoiceCharges(ctx, id); err != nil {
		return err
	}
	for i, l := range d.lines {
		if err := q.CreateInvoiceLineItem(ctx, dbq.CreateInvoiceLineItemParams{
			InvoiceID: id, Position: int32(i), Description: l.description, Details: l.details,
			Quantity: l.quantity, Unit: l.unit, UnitPrice: l.unitPrice, Amount: d.result.Lines[i], Source: l.source,
		}); err != nil {
			return err
		}
	}
	for i, t := range d.taxes {
		amount := decimal.Zero
		if len(d.result.Taxes) > i {
			amount = d.result.Taxes[i].Amount
		}
		if err := q.CreateInvoiceTax(ctx, dbq.CreateInvoiceTaxParams{InvoiceID: id, Position: int32(i), Name: t.Name, Rate: t.Rate, Amount: amount}); err != nil {
			return err
		}
	}
	for i, c := range d.charges {
		source := ""
		if i < len(d.chargeSources) {
			source = d.chargeSources[i]
		}
		if err := q.CreateInvoiceCharge(ctx, dbq.CreateInvoiceChargeParams{InvoiceID: id, Position: int32(i), Name: c.Name, Amount: c.Amount, Source: source}); err != nil {
			return err
		}
	}
	return nil
}

// fromStored rebuilds a draft's calculable parts from stored rows (for
// duplicating and for checking an invoice before it is issued).
func fromStored(inv dbq.Invoice, lines []dbq.InvoiceLineItem, taxes []dbq.InvoiceTax, charges []dbq.InvoiceCharge) (draft, error) {
	cur, err := money.Lookup(inv.Currency)
	if err != nil {
		return draft{}, err
	}
	d := draft{currency: cur, taxBase: money.TaxBase(inv.TaxBase)}
	if inv.DiscountKind != nil && inv.DiscountValue != nil {
		d.discount = &money.Discount{Kind: money.DiscountKind(*inv.DiscountKind), Value: *inv.DiscountValue}
	}
	for _, l := range lines {
		d.lines = append(d.lines, line{description: l.Description, details: l.Details, unit: l.Unit, quantity: l.Quantity, unitPrice: l.UnitPrice, source: l.Source})
	}
	for _, t := range taxes {
		d.taxes = append(d.taxes, money.Tax{Name: t.Name, Rate: t.Rate})
	}
	for _, c := range charges {
		d.charges = append(d.charges, money.Charge{Name: c.Name, Amount: c.Amount})
		d.chargeSources = append(d.chargeSources, c.Source)
	}
	return d, nil
}

// withoutSources drops where lines and charges came from: a copy of an
// invoice is not billed from the original's work or expenses.
func (d draft) withoutSources() draft {
	lines := make([]line, len(d.lines))
	for i, l := range d.lines {
		l.source = ""
		lines[i] = l
	}
	d.lines = lines
	d.chargeSources = nil
	return d
}
