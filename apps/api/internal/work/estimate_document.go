package work

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/clients"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/document"
	"invoice-studio/api/internal/files"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/money"
	"invoice-studio/api/internal/render"
	"invoice-studio/api/internal/templates"
)

// ErrNoRenderer means previews and PDFs can't be made (Typst isn't installed).
var ErrNoRenderer = errors.New("renderer is not available")

// EstimateDocument builds what the renderer prints for an estimate, with the
// live business profile, client and template (estimates are never frozen).
// Document.Kind is "estimate", so the design prints "Estimate", "Valid until"
// and "Estimate total" instead of the invoice wording.
func (s *Service) EstimateDocument(ctx context.Context, id uuid.UUID) (document.Data, design.Spec, error) {
	q := dbq.New(s.pool)
	e, err := q.EstimateGet(ctx, id)
	if err != nil {
		return document.Data{}, design.Spec{}, notFound("estimate", err)
	}
	lines, err := q.EstimateLineItems(ctx, id)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	taxes, err := q.EstimateTaxes(ctx, id)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	charges, err := q.EstimateCharges(ctx, id)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	p, err := q.GetBusinessProfile(ctx, e.BusinessProfileID)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	c, err := q.GetClient(ctx, e.ClientID)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	var spec design.Spec
	t, err := templates.Lookup(ctx, q, e.TemplateID)
	switch {
	case err == nil:
		spec = t.Spec
	case errors.Is(err, templates.ErrNotFound):
		spec, _ = design.Builtin("grid")
	default:
		return document.Data{}, design.Spec{}, err
	}
	biz, err := business.Snapshot(ctx, q, p)
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	doc, err := buildEstimateDocument(e, lines, taxes, charges, biz, clients.Snapshot(c))
	if err != nil {
		return document.Data{}, design.Spec{}, err
	}
	if biz.LogoFileID != nil && s.store != nil {
		if f, data, err := files.Load(ctx, q, s.store, *biz.LogoFileID); err == nil {
			name := "logo.png"
			if f.ContentType == "image/jpeg" {
				name = "logo.jpg"
			}
			doc.Business.Logo = &name
			doc.Assets = map[string][]byte{name: data}
		}
	}
	return doc, design.Resolve(spec, design.VariantDefault), nil
}

// buildEstimateDocument formats an estimate for printing. Every amount was
// calculated by the money package and stored; this only formats.
func buildEstimateDocument(e dbq.Estimate, lines []dbq.EstimateLineItem, taxes []dbq.EstimateTax, charges []dbq.EstimateCharge, biz document.BusinessSnapshot, cli document.ClientSnapshot) (document.Data, error) {
	cur, err := money.Lookup(e.Currency)
	if err != nil {
		return document.Data{}, err
	}
	doc := document.Data{
		Document: document.Info{Kind: "estimate", Title: e.Title, Number: e.Number, Currency: cur.Code, Lang: "en"},
		Labels: document.Labels{
			From: "From", BilledTo: "Prepared for", Description: "Description", Quantity: "Qty",
			UnitPrice: "Rate", Amount: "Amount", Notes: "Notes", PageOf: "Page {n} of {total}",
		},
		Business: biz.Party(""),
		Client:   cli.Party(),
		Meta: []document.KeyValue{
			{Label: "Date", Value: e.IssueDate.Format(printDate)},
			{Label: "Valid until", Value: e.ValidUntil.Format(printDate)},
		},
		Items:  []document.Item{},
		Notes:  strings.TrimSpace(e.Notes),
		Footer: strings.TrimSpace(e.Footer),
	}
	if e.Reference != "" {
		doc.Meta = append(doc.Meta, document.KeyValue{Label: "Reference", Value: e.Reference})
	}
	doc.Meta = append(doc.Meta, document.KeyValue{Label: "Currency", Value: cur.Code})

	for _, l := range lines {
		doc.Items = append(doc.Items, document.Item{
			Description: l.Description, Detail: l.Details, Quantity: l.Quantity.String(), Unit: l.Unit,
			UnitPrice: invoicing.FormatUnitPrice(cur, l.UnitPrice), Amount: cur.Format(l.Amount),
		})
	}
	rows := []document.KeyValue{{Label: "Subtotal", Value: cur.Format(e.Subtotal)}}
	if e.DiscountKind != nil && e.DiscountValue != nil {
		label := "Discount"
		if *e.DiscountKind == string(money.DiscountPercent) {
			label = fmt.Sprintf("Discount (%s%%)", e.DiscountValue.String())
		}
		rows = append(rows, document.KeyValue{Label: label, Value: cur.Format(e.DiscountTotal.Neg())})
	}
	beforeDiscount := e.TaxBase == string(money.TaxBeforeDiscount) && e.DiscountTotal.IsPositive()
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
	doc.Totals = document.Totals{Rows: rows, Total: document.KeyValue{Label: "Estimate total", Value: cur.Format(e.Total)}}
	doc.AmountDue = document.AmountDue{Label: "Estimate total", Value: cur.Format(e.Total), Note: "Valid until " + e.ValidUntil.Format(printDate)}
	switch e.Status {
	case "accepted":
		doc.AmountDue.Note = "Accepted, thank you"
	case "declined":
		doc.AmountDue.Note = "This estimate was declined"
	case "expired":
		doc.AmountDue.Note = "This estimate has expired"
	}
	// Payment details belong on invoices, not quotes.
	return doc, nil
}

// EstimatePreview renders an estimate as SVG pages.
func (s *Service) EstimatePreview(ctx context.Context, id uuid.UUID) (*render.Output, error) {
	if s.renderer == nil {
		return nil, ErrNoRenderer
	}
	doc, spec, err := s.EstimateDocument(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.renderer.Render(ctx, doc, spec, render.FormatSVG)
}

// EstimatePDF renders an estimate as a PDF and returns a download file name.
func (s *Service) EstimatePDF(ctx context.Context, id uuid.UUID) (string, []byte, error) {
	e, err := dbq.New(s.pool).EstimateGet(ctx, id)
	if err != nil {
		return "", nil, notFound("estimate", err)
	}
	if s.renderer == nil {
		return "", nil, ErrNoRenderer
	}
	doc, spec, err := s.EstimateDocument(ctx, id)
	if err != nil {
		return "", nil, err
	}
	out, err := s.renderer.Render(ctx, doc, spec, render.FormatPDF)
	if err != nil {
		return "", nil, err
	}
	return estimateFilename(e.Number), out.PDF, nil
}

var unsafeFilename = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func estimateFilename(number string) string {
	n := strings.Trim(unsafeFilename.ReplaceAllString(number, "-"), "-.")
	if n == "" {
		n = "estimate"
	}
	return n + ".pdf"
}
