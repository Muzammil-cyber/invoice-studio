package httpapi

import (
	"context"
	"errors"
	"fmt"
	"invoice-studio/api/internal/templates"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/document"
	"invoice-studio/api/internal/render"
)

type TemplateSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	PageSize    string `json:"pageSize" enum:"a4,letter"`
	HasDark     bool   `json:"hasDark" doc:"Whether the design has a dark variant"`
	Builtin     bool   `json:"builtin" doc:"Built-in templates can't be changed; save a copy instead"`
	BasedOn     string `json:"basedOn,omitempty" doc:"Saved templates: the built-in template it started from"`
	Version     int    `json:"version" doc:"Saved templates: how many times it has been saved"`
}

func templateSummary(t templates.Template) TemplateSummary {
	return TemplateSummary{
		ID: t.ID, Name: t.Name, Description: t.Spec.Description, PageSize: t.Spec.Page.Size,
		HasDark: t.Spec.HasDark(), Builtin: t.Builtin, BasedOn: t.BasedOn, Version: t.Version,
	}
}

type TemplateSaveInput struct {
	Body struct {
		Name string      `json:"name" maxLength:"80" doc:"The name shown in template lists"`
		Spec design.Spec `json:"spec"`
	}
}

type TemplateSummaryOutput struct {
	Body TemplateSummary
}

// templateError maps templates package errors to API problems.
func templateError(err error) error {
	var inv *templates.InvalidError
	switch {
	case errors.As(err, &inv):
		if len(inv.Issues) == 0 {
			return huma.Error422UnprocessableEntity(inv.Message, &huma.ErrorDetail{Location: "body.name", Message: inv.Message})
		}
		errs := []error{}
		for _, is := range inv.Issues {
			if is.Severity == design.SeverityError {
				errs = append(errs, &huma.ErrorDetail{Location: "body.spec." + is.Path, Message: is.Message})
			}
		}
		return huma.Error422UnprocessableEntity(inv.Message, errs...)
	case errors.Is(err, templates.ErrNotFound):
		return huma.Error404NotFound("That template doesn't exist.")
	case errors.Is(err, templates.ErrBuiltin):
		return huma.Error409Conflict("Built-in templates can't be changed. Save your changes as a new template instead.")
	}
	return err
}

type TemplateListOutput struct {
	Body []TemplateSummary
}

type TemplateOutput struct {
	Body design.Spec
}

type RegistryOutput struct {
	Body struct {
		Components []design.ComponentType `json:"components"`
		Fonts      []string               `json:"fonts"`
		Samples    []string               `json:"samples"`
	}
}

type RenderRequest struct {
	Spec    design.Spec `json:"spec"`
	Sample  string      `json:"sample,omitempty" enum:"short,long" default:"short" doc:"Built-in sample document to render with"`
	Variant string      `json:"variant,omitempty" enum:"default,dark" default:"default"`
	// BusinessProfileID picks the business shown in the preview. When omitted the
	// default profile is used; with no profiles the sample business is shown.
	BusinessProfileID *uuid.UUID `json:"businessProfileId,omitempty" format:"uuid" doc:"Business profile to show; defaults to the default profile"`
}

// PreviewBusiness says which business profile a preview shows.
type PreviewBusiness struct {
	ID   uuid.UUID `json:"id" format:"uuid"`
	Name string    `json:"name"`
}

type ValidateInput struct {
	Body struct {
		Spec design.Spec `json:"spec"`
	}
}

type ValidateOutput struct {
	Body struct {
		Valid  bool           `json:"valid"`
		Issues []design.Issue `json:"issues"`
	}
}

type PreviewInput struct {
	Body RenderRequest
}

type PreviewOutput struct {
	Body struct {
		Pages    []string         `json:"pages" doc:"One SVG document per page"`
		Elements []render.Element `json:"elements" doc:"Component boxes, for selection on the canvas"`
		PageSize render.PageSize  `json:"pageSize"`
		Variant  string           `json:"variant" doc:"The variant actually rendered; 'default' when the design has no dark variant"`
		Issues   []design.Issue   `json:"issues"`
		Business *PreviewBusiness `json:"business,omitempty" doc:"The business profile shown; absent when the sample business is shown"`
	}
}

type PDFOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	BusinessProfileID  string `header:"X-Business-Profile-Id" doc:"The business profile shown, if any"`
	Body               []byte
}

func registerDesign(api huma.API, d Deps) {
	tags := []string{"Design"}

	huma.Register(api, huma.Operation{
		OperationID: "listTemplates",
		Method:      http.MethodGet,
		Path:        "/api/v1/design/templates",
		Summary:     "List templates: built-in ones first, then your saved ones by name",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*TemplateListOutput, error) {
		list, err := templates.List(ctx, d.Queries)
		if err != nil {
			return nil, err
		}
		out := &TemplateListOutput{Body: []TemplateSummary{}}
		for _, t := range list {
			out.Body = append(out.Body, templateSummary(t))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "createTemplate",
		Method:        http.MethodPost,
		Path:          "/api/v1/design/templates",
		Summary:       "Save a design as a new template",
		Description:   "Usually a built-in template with your changes. The spec's id and name are set by the server.",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *TemplateSaveInput) (*TemplateSummaryOutput, error) {
		t, err := templates.Create(ctx, d.DB, in.Body.Name, in.Body.Spec)
		if err != nil {
			return nil, templateError(err)
		}
		_ = audit(ctx, d.Queries, "template.created", "template", uuid.MustParse(t.ID), map[string]any{"name": t.Name, "basedOn": t.BasedOn})
		return &TemplateSummaryOutput{Body: templateSummary(t)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "saveTemplate",
		Method:      http.MethodPut,
		Path:        "/api/v1/design/templates/{id}",
		Summary:     "Save a new version of one of your templates",
		Description: "Invoices already issued keep the design they were issued with.",
		Tags:        tags,
		Errors:      []int{http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
		TemplateSaveInput
	}) (*TemplateSummaryOutput, error) {
		t, err := templates.Save(ctx, d.DB, in.ID, in.Body.Name, in.Body.Spec)
		if err != nil {
			return nil, templateError(err)
		}
		_ = audit(ctx, d.Queries, "template.saved", "template", uuid.MustParse(t.ID), map[string]any{"version": t.Version})
		return &TemplateSummaryOutput{Body: templateSummary(t)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "deleteTemplate",
		Method:        http.MethodDelete,
		Path:          "/api/v1/design/templates/{id}",
		Summary:       "Remove one of your templates from the lists",
		Description:   "Drafts that use it keep it until you pick another; issued invoices are unaffected.",
		Tags:          tags,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct{}, error) {
		if err := templates.Archive(ctx, d.Queries, in.ID); err != nil {
			return nil, templateError(err)
		}
		_ = audit(ctx, d.Queries, "template.archived", "template", uuid.MustParse(in.ID), nil)
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getTemplate",
		Method:      http.MethodGet,
		Path:        "/api/v1/design/templates/{id}",
		Summary:     "Get a template's current design spec",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*TemplateOutput, error) {
		t, err := templates.Lookup(ctx, d.Queries, in.ID)
		if err != nil {
			return nil, templateError(err)
		}
		return &TemplateOutput{Body: t.Spec}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getDesignRegistry",
		Method:      http.MethodGet,
		Path:        "/api/v1/design/registry",
		Summary:     "Components, fonts and sample documents available to designs",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*RegistryOutput, error) {
		out := &RegistryOutput{}
		out.Body.Components = design.Registry()
		out.Body.Fonts = design.BundledFonts
		out.Body.Samples = document.SampleNames
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "validateDesign",
		Method:      http.MethodPost,
		Path:        "/api/v1/design/validate",
		Summary:     "Check a design spec",
		Tags:        tags,
	}, func(ctx context.Context, in *ValidateInput) (*ValidateOutput, error) {
		out := &ValidateOutput{}
		out.Body.Issues = nonNil(design.Validate(in.Body.Spec))
		out.Body.Valid = !design.HasErrors(out.Body.Issues)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "previewDesign",
		Method:      http.MethodPost,
		Path:        "/api/v1/design/preview",
		Summary:     "Render a design as SVG pages",
		Description: "Renders with the same engine and code path as the PDF, so the preview matches the download.",
		Tags:        tags,
	}, func(ctx context.Context, in *PreviewInput) (*PreviewOutput, error) {
		spec, doc, issues, variant, err := prepare(in.Body)
		if err != nil {
			return nil, err
		}
		used, err := useBusiness(ctx, d, &doc, in.Body.BusinessProfileID)
		if err != nil {
			return nil, err
		}
		res, err := renderWith(ctx, d, doc, spec, render.FormatSVG)
		if err != nil {
			return nil, err
		}
		out := &PreviewOutput{}
		out.Body.Pages = make([]string, len(res.Pages))
		for i, p := range res.Pages {
			out.Body.Pages[i] = string(p)
		}
		out.Body.Elements = nonNilEls(res.Elements)
		out.Body.PageSize = res.PageSize
		out.Body.Variant = variant
		out.Body.Issues = issues
		out.Body.Business = used
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "designPDF",
		Method:      http.MethodPost,
		Path:        "/api/v1/design/pdf",
		Summary:     "Render a design as a PDF",
		Tags:        tags,
		Responses: map[string]*huma.Response{
			"200": {Description: "PDF document", Content: map[string]*huma.MediaType{"application/pdf": {}}},
		},
	}, func(ctx context.Context, in *PreviewInput) (*PDFOutput, error) {
		spec, doc, _, _, err := prepare(in.Body)
		if err != nil {
			return nil, err
		}
		used, err := useBusiness(ctx, d, &doc, in.Body.BusinessProfileID)
		if err != nil {
			return nil, err
		}
		res, err := renderWith(ctx, d, doc, spec, render.FormatPDF)
		if err != nil {
			return nil, err
		}
		out := &PDFOutput{ContentType: "application/pdf", ContentDisposition: `inline; filename="preview.pdf"`, Body: res.PDF}
		if used != nil {
			out.BusinessProfileID = used.ID.String()
		}
		return out, nil
	})
}

// prepare validates the spec, applies the variant and loads the sample.
func prepare(req RenderRequest) (design.Spec, document.Data, []design.Issue, string, error) {
	issues := nonNil(design.Validate(req.Spec))
	if design.HasErrors(issues) {
		errs := make([]error, 0, len(issues))
		for _, is := range issues {
			if is.Severity == design.SeverityError {
				errs = append(errs, &huma.ErrorDetail{Location: "body.spec." + is.Path, Message: is.Message})
			}
		}
		return design.Spec{}, document.Data{}, nil, "", huma.Error422UnprocessableEntity("the design has problems", errs...)
	}
	sample := req.Sample
	if sample == "" {
		sample = "short"
	}
	doc, err := document.Sample(sample)
	if err != nil {
		return design.Spec{}, document.Data{}, nil, "", huma.Error400BadRequest(err.Error())
	}
	variant := "default"
	if req.Variant == "dark" && req.Spec.HasDark() {
		variant = "dark"
	}
	return design.Resolve(req.Spec, design.Variant(variant)), doc, issues, variant, nil
}

// useBusiness replaces the sample business with a real profile: the one asked
// for, else the default. Client and line items stay sample data. It returns
// nil when the sample business is kept (no profiles yet, or no database).
func useBusiness(ctx context.Context, d Deps, doc *document.Data, id *uuid.UUID) (*PreviewBusiness, error) {
	if d.Queries == nil {
		return nil, nil
	}
	var (
		p   dbq.BusinessProfile
		err error
	)
	if id != nil {
		p, err = d.Queries.GetBusinessProfile(ctx, *id)
		if errors.Is(err, pgx.ErrNoRows) {
			msg := "That business profile doesn't exist. Pick another one."
			return nil, huma.Error422UnprocessableEntity(msg, &huma.ErrorDetail{Location: "body.businessProfileId", Message: msg, Value: id.String()})
		}
	} else {
		p, err = business.Default(ctx, d.Queries)
		if errors.Is(err, business.ErrNoDefault) {
			// Setup always creates the first profile and the default can't be
			// archived, so this only happens on a half-set-up install.
			return nil, huma.Error409Conflict("There's no business profile yet. Finish setup or add one in Settings → Business profiles.")
		}
	}
	if err != nil {
		return nil, err
	}

	logo := ""
	doc.Assets = nil
	if p.LogoFileID != nil {
		name, data, err := business.LogoAsset(ctx, d.Queries, d.Storage, *p.LogoFileID)
		if err != nil {
			return nil, err
		}
		logo = name
		doc.Assets = map[string][]byte{name: data}
	}
	snap, err := business.Snapshot(ctx, d.Queries, p)
	if err != nil {
		return nil, err
	}
	doc.Business = snap.Party(logo)

	doc.Payment = nil
	if len(snap.PaymentDetails) > 0 {
		doc.Payment = &document.Payment{Title: "Payment details", Lines: snap.PaymentDetails}
	}
	if p.DefaultNotes != "" {
		doc.Notes = p.DefaultNotes
	}
	if p.DefaultFooter != "" {
		doc.Footer = p.DefaultFooter
	}
	applyPaymentTerms(doc, int(p.DefaultPaymentTerms))
	now := time.Now()
	if seq, err := business.NextSequence(ctx, d.Queries, p, now.Year()); err == nil {
		doc.Document.Number = business.FormatNumber(p.InvoiceNumberFormat, p.InvoicePrefix, now.Year(), seq)
	}
	return &PreviewBusiness{ID: p.ID, Name: p.Name}, nil
}

func renderWith(ctx context.Context, d Deps, doc document.Data, spec design.Spec, f render.Format) (*render.Output, error) {
	if d.Renderer == nil {
		return nil, huma.Error503ServiceUnavailable("renderer is not available")
	}
	res, err := d.Renderer.Render(ctx, doc, spec, f)
	if errors.Is(err, render.ErrRender) {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

func nonNil(is []design.Issue) []design.Issue {
	if is == nil {
		return []design.Issue{}
	}
	return is
}

func nonNilEls(es []render.Element) []render.Element {
	if es == nil {
		return []render.Element{}
	}
	return es
}

// applyPaymentTerms sets the sample's Terms, its Due date (the issue date plus
// the terms) and the "Due …" note under the amount due, as an invoice from
// this profile would print them.
func applyPaymentTerms(doc *document.Data, days int) {
	const printDate = "2 Jan 2006"
	terms := fmt.Sprintf("Net %d", days)
	if days == 0 {
		terms = "Due on receipt"
	}
	var issued time.Time
	for _, kv := range doc.Meta {
		if kv.Label == "Issued" {
			issued, _ = time.Parse(printDate, kv.Value)
		}
	}
	due := ""
	if !issued.IsZero() {
		due = issued.AddDate(0, 0, days).Format(printDate)
	}
	for i, kv := range doc.Meta {
		switch {
		case kv.Label == "Terms":
			doc.Meta[i].Value = terms
		case kv.Label == "Due" && due != "":
			doc.Meta[i].Value = due
		}
	}
	if due != "" && strings.HasPrefix(doc.AmountDue.Note, "Due ") {
		doc.AmountDue.Note = "Due " + due
	}
}
