package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/render"
)

type invoiceIDInput struct {
	ID string `path:"id" format:"uuid"`
}

type InvoiceOutput struct {
	Body invoicing.Invoice
}

type InvoiceListOutput struct {
	Body invoicing.InvoiceListResult
}

type InvoiceSummaryOutput struct {
	Body invoicing.InvoiceSummary
}

type InvoiceVoidOutput struct {
	Body struct {
		Invoice     invoicing.Invoice  `json:"invoice"`
		Replacement *invoicing.Invoice `json:"replacement,omitempty" doc:"The corrected draft, when replace was asked for"`
	}
}

type InvoicePreviewOutput struct {
	Body struct {
		Pages    []string         `json:"pages" doc:"One SVG document per page"`
		Elements []render.Element `json:"elements" doc:"Component boxes"`
		PageSize render.PageSize  `json:"pageSize"`
		Variant  string           `json:"variant" doc:"Always 'default': invoices print the design's primary variant"`
	}
}

// registerInvoices registers: Invoices: drafts, line items, calculation, numbering, issue, void, PDF.
func registerInvoices(api huma.API, d Deps) {
	tags := []string{"Invoices"}
	svc := invoicing.New(d.DB, d.Storage, d.Renderer)

	huma.Register(api, huma.Operation{
		OperationID: "listInvoices",
		Method:      http.MethodGet,
		Path:        "/api/v1/invoices",
		Summary:     "List invoices",
		Description: "Newest first, with cursor pagination. totals sums the whole filtered set per currency.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct{ invoicing.InvoiceListFilter }) (*InvoiceListOutput, error) {
		res, err := svc.List(ctx, in.InvoiceListFilter)
		if err != nil {
			return nil, invoiceErr(err)
		}
		return &InvoiceListOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "createInvoice",
		Method:        http.MethodPost,
		Path:          "/api/v1/invoices",
		Summary:       "Create a draft invoice",
		Description:   "Fields left out are filled from the business profile and client: currency, due date (payment terms), notes, footer and template.",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body invoicing.InvoiceDraftInput }) (*InvoiceOutput, error) {
		inv, err := svc.Create(ctx, in.Body)
		if err != nil {
			return nil, invoiceErr(err)
		}
		return &InvoiceOutput{Body: inv}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getInvoiceSummary",
		Method:      http.MethodGet,
		Path:        "/api/v1/invoices/summary",
		Summary:     "Dashboard figures per currency",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*InvoiceSummaryOutput, error) {
		res, err := svc.Summary(ctx)
		if err != nil {
			return nil, invoiceErr(err)
		}
		return &InvoiceSummaryOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getInvoice",
		Method:      http.MethodGet,
		Path:        "/api/v1/invoices/{id}",
		Summary:     "Get an invoice",
		Tags:        tags,
	}, func(ctx context.Context, in *invoiceIDInput) (*InvoiceOutput, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		inv, err := svc.Get(ctx, id)
		if err != nil {
			return nil, invoiceErr(err)
		}
		return &InvoiceOutput{Body: inv}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateInvoice",
		Method:      http.MethodPut,
		Path:        "/api/v1/invoices/{id}",
		Summary:     "Replace a draft invoice",
		Description: "Replaces the draft wholesale, including its lines, taxes and charges. Issued and void invoices can't be changed (409).",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body invoicing.InvoiceDraftInput
	}) (*InvoiceOutput, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		inv, err := svc.Update(ctx, id, in.Body)
		if err != nil {
			return nil, invoiceErr(err)
		}
		return &InvoiceOutput{Body: inv}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "deleteInvoice",
		Method:        http.MethodDelete,
		Path:          "/api/v1/invoices/{id}",
		Summary:       "Delete a draft invoice",
		Description:   "Only drafts can be deleted. Void an issued invoice instead.",
		Tags:          tags,
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *invoiceIDInput) (*struct{}, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		if err := svc.Delete(ctx, id); err != nil {
			return nil, invoiceErr(err)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "duplicateInvoice",
		Method:        http.MethodPost,
		Path:          "/api/v1/invoices/{id}/duplicate",
		Summary:       "Copy an invoice into a new draft",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *invoiceIDInput) (*InvoiceOutput, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		inv, err := svc.Duplicate(ctx, id)
		if err != nil {
			return nil, invoiceErr(err)
		}
		return &InvoiceOutput{Body: inv}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "issueInvoice",
		Method:      http.MethodPost,
		Path:        "/api/v1/invoices/{id}/issue",
		Summary:     "Issue a draft invoice",
		Description: "Assigns the next number, freezes the business, client and design, and makes the invoice read-only. " +
			"Send an Idempotency-Key header so a retried request returns the same result.",
		Tags: tags,
	}, func(ctx context.Context, in *struct {
		ID             string                       `path:"id" format:"uuid"`
		IdempotencyKey string                       `header:"Idempotency-Key" maxLength:"200"`
		Body           *invoicing.InvoiceIssueInput `required:"false"`
	}) (*InvoiceOutput, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		var body invoicing.InvoiceIssueInput
		if in.Body != nil {
			body = *in.Body
		}
		inv, err := svc.Issue(ctx, id, body, in.IdempotencyKey)
		if err != nil {
			return nil, invoiceErr(err)
		}
		return &InvoiceOutput{Body: inv}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "voidInvoice",
		Method:      http.MethodPost,
		Path:        "/api/v1/invoices/{id}/void",
		Summary:     "Void an issued invoice",
		Description: "Only issued invoices without payments applied can be voided. With replace, a corrected draft copy is created too.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body invoicing.InvoiceVoidInput
	}) (*InvoiceVoidOutput, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		inv, repl, err := svc.Void(ctx, id, in.Body)
		if err != nil {
			return nil, invoiceErr(err)
		}
		out := &InvoiceVoidOutput{}
		out.Body.Invoice, out.Body.Replacement = inv, repl
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "previewInvoice",
		Method:      http.MethodGet,
		Path:        "/api/v1/invoices/{id}/preview",
		Summary:     "Render an invoice as SVG pages",
		Tags:        tags,
	}, func(ctx context.Context, in *invoiceIDInput) (*InvoicePreviewOutput, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		res, err := svc.Preview(ctx, id)
		if err != nil {
			return nil, invoiceErr(err)
		}
		out := &InvoicePreviewOutput{}
		out.Body.Pages = make([]string, len(res.Pages))
		for i, p := range res.Pages {
			out.Body.Pages[i] = string(p)
		}
		out.Body.Elements = nonNilEls(res.Elements)
		out.Body.PageSize = res.PageSize
		out.Body.Variant = "default"
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "invoicePDF",
		Method:      http.MethodGet,
		Path:        "/api/v1/invoices/{id}/pdf",
		Summary:     "Download an invoice as a PDF",
		Tags:        tags,
		Responses: map[string]*huma.Response{
			"200": {Description: "PDF document", Content: map[string]*huma.MediaType{"application/pdf": {}}},
		},
	}, func(ctx context.Context, in *struct {
		ID       string `path:"id" format:"uuid"`
		Download bool   `query:"download" doc:"Send as an attachment instead of inline"`
	}) (*PDFOutput, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		name, data, err := svc.PDF(ctx, id)
		if err != nil {
			return nil, invoiceErr(err)
		}
		disp := "inline"
		if in.Download {
			disp = "attachment"
		}
		return &PDFOutput{ContentType: "application/pdf", ContentDisposition: disp + `; filename="` + name + `"`, Body: data}, nil
	})
}

func parseInvoiceID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, huma.Error404NotFound("invoice not found")
	}
	return id, nil
}

// invoiceErr turns invoicing errors into problem responses.
func invoiceErr(err error) error {
	var ve *invoicing.ValidationError
	var ce *invoicing.ConflictError
	switch {
	case errors.Is(err, invoicing.ErrNotFound):
		return huma.Error404NotFound("invoice not found")
	case errors.As(err, &ve):
		details := make([]error, 0, len(ve.Fields))
		for _, f := range ve.Fields {
			details = append(details, &huma.ErrorDetail{Location: f.Location, Message: f.Message})
		}
		return huma.Error422UnprocessableEntity(ve.Message, details...)
	case errors.As(err, &ce):
		return huma.Error409Conflict(ce.Message)
	case errors.Is(err, invoicing.ErrNoRenderer):
		return huma.Error503ServiceUnavailable("the PDF renderer isn't available on this server")
	case errors.Is(err, render.ErrRender):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return err
}
