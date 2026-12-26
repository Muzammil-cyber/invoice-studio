package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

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
	}
}

type PDFOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

func registerDesign(api huma.API, d Deps) {
	tags := []string{"Design"}

	huma.Register(api, huma.Operation{
		OperationID: "listTemplates",
		Method:      http.MethodGet,
		Path:        "/api/v1/design/templates",
		Summary:     "List built-in templates",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*TemplateListOutput, error) {
		out := &TemplateListOutput{Body: []TemplateSummary{}}
		for _, s := range design.Builtins() {
			out.Body = append(out.Body, TemplateSummary{ID: s.ID, Name: s.Name, Description: s.Description, PageSize: s.Page.Size, HasDark: s.HasDark()})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getTemplate",
		Method:      http.MethodGet,
		Path:        "/api/v1/design/templates/{id}",
		Summary:     "Get a built-in template's design spec",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*TemplateOutput, error) {
		s, ok := design.Builtin(in.ID)
		if !ok {
			return nil, huma.Error404NotFound("template not found")
		}
		return &TemplateOutput{Body: s}, nil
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
		res, err := renderWith(ctx, d, doc, spec, render.FormatPDF)
		if err != nil {
			return nil, err
		}
		return &PDFOutput{ContentType: "application/pdf", ContentDisposition: `inline; filename="preview.pdf"`, Body: res.PDF}, nil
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
