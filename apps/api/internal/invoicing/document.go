package invoicing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/clients"
	"invoice-studio/api/internal/templates"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/document"
	"invoice-studio/api/internal/files"
	"invoice-studio/api/internal/money"
	"invoice-studio/api/internal/render"
)

// ErrNoRenderer means previews and PDFs can't be made (Typst isn't installed).
var ErrNoRenderer = errors.New("renderer is not available")

const printDate = "2 Jan 2006"

// Document builds what the renderer prints for an invoice, and the design to
// print it with. Drafts use the live business profile, client and template;
// issued and void invoices use only the snapshots frozen when they were issued.
func (s *Service) Document(ctx context.Context, id uuid.UUID) (document.Data, design.Spec, error) {
	q := dbq.New(s.pool)
	inv, err := q.GetInvoice(ctx, id)
	if err != nil {
		return document.Data{}, design.Spec{}, notFound(err)
	}
	lines, err := q.ListInvoiceLineItems(ctx, id)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	taxes, err := q.ListInvoiceTaxes(ctx, id)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	charges, err := q.ListInvoiceCharges(ctx, id)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}

	var biz document.BusinessSnapshot
	var cli document.ClientSnapshot
	var spec design.Spec
	if inv.Status == "draft" {
		p, err := q.GetBusinessProfile(ctx, inv.BusinessProfileID)
		if err != nil {
			return document.Data{}, design.Spec{}, err
		}
		c, err := q.GetClient(ctx, inv.ClientID)
		if err != nil {
			return document.Data{}, design.Spec{}, err
		}
		if biz, err = business.Snapshot(ctx, q, p); err != nil {
			return document.Data{}, design.Spec{}, err
		}
		cli = clients.Snapshot(c)
		t, err := templates.Lookup(ctx, q, inv.TemplateID)
		switch {
		case err == nil:
			spec = t.Spec
		case errors.Is(err, templates.ErrNotFound):
			spec, _ = design.Builtin("grid")
		default:
			return document.Data{}, design.Spec{}, err
		}
	} else {
		if err := json.Unmarshal(inv.BusinessSnapshot, &biz); err != nil {
			return document.Data{}, design.Spec{}, fmt.Errorf("business snapshot: %w", err)
		}
		if err := json.Unmarshal(inv.ClientSnapshot, &cli); err != nil {
			return document.Data{}, design.Spec{}, fmt.Errorf("client snapshot: %w", err)
		}
		if err := json.Unmarshal(inv.DesignSnapshot, &spec); err != nil {
			return document.Data{}, design.Spec{}, fmt.Errorf("design snapshot: %w", err)
		}
	}

	doc, err := buildDocument(inv, lines, taxes, charges, biz, cli)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	if biz.LogoFileID != nil && s.store != nil {
		if f, data, err := files.Load(ctx, q, s.store, *biz.LogoFileID); err == nil {
			name := "logo" + logoExt(f.ContentType)
			doc.Business.Logo = &name
			doc.Assets = map[string][]byte{name: data}
		}
	}
	return doc, design.Resolve(spec, design.VariantDefault), nil
}

func logoExt(contentType string) string {
	switch contentType {
	case "image/jpeg":
		return ".jpg"
	case "image/svg+xml":
		return ".svg"
	default:
		return ".png"
	}
}

// buildDocument formats an invoice for printing. Every amount was calculated by
// the money package and stored; this only formats.
func buildDocument(inv dbq.Invoice, lines []dbq.InvoiceLineItem, taxes []dbq.InvoiceTax, charges []dbq.InvoiceCharge, biz document.BusinessSnapshot, cli document.ClientSnapshot) (document.Data, error) {
	cur, err := money.Lookup(inv.Currency)
	if err != nil {
		return document.Data{}, err
	}
	number := "Draft"
	if inv.Number != nil {
		number = *inv.Number
	}
	doc := document.Data{
		Document: document.Info{Kind: "invoice", Title: inv.Title, Number: number, Currency: cur.Code, Lang: "en"},
		Labels: document.Labels{
			From: "From", BilledTo: "Billed to", Description: "Description", Quantity: "Qty",
			UnitPrice: "Rate", Amount: "Amount", Notes: "Notes", PageOf: "Page {n} of {total}",
		},
		Business: biz.Party(""),
		Client:   cli.Party(),
		Meta:     []document.KeyValue{},
		Items:    []document.Item{},
		Notes:    strings.TrimSpace(inv.Notes),
		Footer:   strings.TrimSpace(inv.Footer),
	}

	if inv.IssueDate != nil {
		doc.Meta = append(doc.Meta, document.KeyValue{Label: "Issued", Value: inv.IssueDate.Format(printDate)})
	}
	if inv.DueDate != nil {
		doc.Meta = append(doc.Meta, document.KeyValue{Label: "Due", Value: inv.DueDate.Format(printDate)})
	}
	if inv.Reference != "" {
		doc.Meta = append(doc.Meta, document.KeyValue{Label: "Reference", Value: inv.Reference})
	}
	doc.Meta = append(doc.Meta, document.KeyValue{Label: "Currency", Value: cur.Code})
	if inv.IssueDate != nil && inv.DueDate != nil {
		days := int(inv.DueDate.Sub(*inv.IssueDate).Hours() / 24)
		terms := fmt.Sprintf("Net %d", days)
		if days == 0 {
			terms = "Due on receipt"
		}
		doc.Meta = append(doc.Meta, document.KeyValue{Label: "Terms", Value: terms})
	}

	for _, l := range lines {
		doc.Items = append(doc.Items, document.Item{
			Description: l.Description, Detail: l.Details, Quantity: l.Quantity.String(), Unit: l.Unit,
			UnitPrice: formatPrice(cur, l.UnitPrice), Amount: cur.Format(l.Amount),
		})
	}

	rows := []document.KeyValue{{Label: "Subtotal", Value: cur.Format(inv.Subtotal)}}
	if inv.DiscountKind != nil && inv.DiscountValue != nil {
		label := "Discount"
		if *inv.DiscountKind == string(money.DiscountPercent) {
			label = fmt.Sprintf("Discount (%s%%)", inv.DiscountValue.String())
		}
		rows = append(rows, document.KeyValue{Label: label, Value: cur.Format(inv.DiscountTotal.Neg())})
	}
	beforeDiscount := inv.TaxBase == string(money.TaxBeforeDiscount) && inv.DiscountTotal.IsPositive()
	for _, t := range taxes {
		label := fmt.Sprintf("%s (%s%%)", t.Name, t.Rate.String())
		if beforeDiscount {
			label = fmt.Sprintf("%s (%s%% before discount)", t.Name, t.Rate.String())
		}
		rows = append(rows, document.KeyValue{Label: label, Value: cur.Format(t.Amount)})
	}
	for _, c := range charges {
		rows = append(rows, document.KeyValue{Label: c.Name, Value: cur.Format(c.Amount)})
	}

	balance := inv.Total.Sub(inv.AmountPaid) // both stored; allocations never exceed the total
	if inv.AmountPaid.IsPositive() {
		rows = append(rows,
			document.KeyValue{Label: "Total", Value: cur.Format(inv.Total)},
			document.KeyValue{Label: "Paid", Value: cur.Format(inv.AmountPaid.Neg())})
		doc.Totals = document.Totals{Rows: rows, Total: document.KeyValue{Label: "Balance due", Value: cur.Format(balance)}}
	} else {
		doc.Totals = document.Totals{Rows: rows, Total: document.KeyValue{Label: "Total", Value: cur.Format(inv.Total)}}
	}

	doc.AmountDue = document.AmountDue{Label: "Amount due", Value: cur.Format(balance)}
	switch {
	case inv.Status == "void":
		doc.AmountDue.Note = "This invoice is void"
	case inv.Status == "issued" && !balance.IsPositive():
		doc.AmountDue.Note = "Paid in full, thank you"
	case inv.DueDate != nil:
		doc.AmountDue.Note = "Due " + inv.DueDate.Format(printDate)
	}

	if len(biz.PaymentDetails) > 0 {
		pay := &document.Payment{Title: "Payment details", Lines: append([]document.KeyValue{}, biz.PaymentDetails...)}
		if inv.Number != nil && !hasLabel(pay.Lines, "Reference") {
			pay.Lines = append(pay.Lines, document.KeyValue{Label: "Reference", Value: *inv.Number})
		}
		doc.Payment = pay
	}
	return doc, nil
}

func hasLabel(kvs []document.KeyValue, label string) bool {
	for _, kv := range kvs {
		if strings.EqualFold(kv.Label, label) {
			return true
		}
	}
	return false
}

// formatPrice formats a unit price, keeping sub-cent precision when it has it
// (0.125 → "$0.125") but otherwise using the currency's normal format.
func formatPrice(cur money.Currency, d decimal.Decimal) string {
	if d.Equal(cur.Round(d)) {
		return cur.Format(d)
	}
	extra := cur
	extra.MinorUnits = 4
	for extra.MinorUnits > cur.MinorUnits && d.Equal(d.Round(extra.MinorUnits-1)) {
		extra.MinorUnits--
	}
	return extra.Format(d)
}

// Preview renders the invoice as SVG pages.
func (s *Service) Preview(ctx context.Context, id uuid.UUID) (*render.Output, error) {
	if s.renderer == nil {
		return nil, ErrNoRenderer
	}
	doc, spec, err := s.Document(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.renderer.Render(ctx, doc, spec, render.FormatSVG)
}

// PDF returns the invoice as a PDF and a file name for downloading it. PDFs of
// issued invoices are stored and served again until the invoice changes
// (payments or voiding bump its updated_at).
func (s *Service) PDF(ctx context.Context, id uuid.UUID) (string, []byte, error) {
	q := dbq.New(s.pool)
	inv, err := q.GetInvoice(ctx, id)
	if err != nil {
		return "", nil, notFound(err)
	}
	name := PDFFilename(inv)
	if inv.Status != "draft" && s.store != nil {
		cached, err := q.GetInvoicePDF(ctx, id)
		switch {
		case err == nil:
			if _, data, err := files.Load(ctx, q, s.store, cached.ID); err == nil {
				return name, data, nil
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return "", nil, err
		}
	}
	if s.renderer == nil {
		return "", nil, ErrNoRenderer
	}
	doc, spec, err := s.Document(ctx, id)
	if err != nil {
		return "", nil, err
	}
	out, err := s.renderer.Render(ctx, doc, spec, render.FormatPDF)
	if err != nil {
		return "", nil, err
	}
	if inv.Status != "draft" && s.store != nil {
		err := s.tx(ctx, func(q *dbq.Queries) error {
			f, err := files.Save(ctx, q, s.store, files.KindInvoicePDF, name, "application/pdf", ".pdf", out.PDF)
			if err != nil {
				return err
			}
			return q.CreateInvoiceDocument(ctx, dbq.CreateInvoiceDocumentParams{InvoiceID: id, FileID: f.ID})
		})
		if err != nil {
			return "", nil, err
		}
	}
	return name, out.PDF, nil
}

var unsafeFilename = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// PDFFilename is the download name: the invoice number ("INV-2027-001.pdf"),
// or "draft-<short id>.pdf" for drafts.
func PDFFilename(inv dbq.Invoice) string {
	if inv.Number == nil {
		return "draft-" + inv.ID.String()[:8] + ".pdf"
	}
	n := strings.Trim(unsafeFilename.ReplaceAllString(*inv.Number, "-"), "-.")
	if n == "" {
		n = "invoice"
	}
	return n + ".pdf"
}
