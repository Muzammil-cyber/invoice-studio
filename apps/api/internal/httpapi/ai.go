package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/assistant"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/render"
)

// AI rules shown in Settings → AI and enforced in internal/assistant:
//   - AI results are structured proposals the owner reviews; nothing is saved,
//     issued, recorded or sent by AI.
//   - AI never invents financial details or changes agreed quantities, rates
//     or amounts (checked in Go after every generation).
//   - AI is optional: core invoicing never depends on it.
//   - The owner brings their own key or local model (environment only).
var aiRules = []string{
	"AI results are proposals you review. Nothing is saved, issued, recorded or sent by AI.",
	"AI never invents financial details or changes quantities, rates or amounts; the app checks every result.",
	"AI is optional: invoicing works the same with it off.",
	"You bring your own API key or local model. Keys stay in the server's environment and are never stored or shown.",
}

type AIContextControl struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Value       bool   `json:"value"`
}

type AISkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type AIFeatureStatus struct {
	Key         string             `json:"key" enum:"design,invoice_writing,invoice_review,follow_ups,finance_qa,documents,expense_categorization"`
	Label       string             `json:"label"`
	Description string             `json:"description"`
	Enabled     bool               `json:"enabled" doc:"The stored switch. Features only run when AI is also configured."`
	Skills      []AISkillInfo      `json:"skills" doc:"Skills loaded into this feature's instructions"`
	Context     []AIContextControl `json:"context"`
}

type AIStatus struct {
	Configured     bool              `json:"configured"`
	Provider       string            `json:"provider" doc:"anthropic, openai-compatible, mock (tests only), or empty"`
	Model          string            `json:"model"`
	BaseURLHost    string            `json:"baseUrlHost" doc:"Host of AI_BASE_URL only; never the full URL"`
	TimeoutSeconds int               `json:"timeoutSeconds"`
	MaxTokens      int               `json:"maxTokens"`
	Features       []AIFeatureStatus `json:"features"`
	Rules          []string          `json:"rules"`
}

type AIStatusOutput struct{ Body AIStatus }

type AIFeatureUpdate struct {
	Enabled bool            `json:"enabled"`
	Context map[string]bool `json:"context,omitempty" doc:"Context controls to change; others keep their value"`
}

type AIFeatureOutput struct{ Body AIFeatureStatus }

type AITestOutput struct {
	Body struct {
		OK         bool   `json:"ok"`
		DurationMs int64  `json:"durationMs"`
		Message    string `json:"message"`
	}
}

type AIGenerationsOutput struct{ Body assistant.AIGenerationPage }

type AIDesignPreview struct {
	assistant.AIDesignProposal
	Preview  string          `json:"preview,omitempty" doc:"First page as SVG, rendered with sample data"`
	PageSize render.PageSize `json:"pageSize"`
}

type AIDesignGenerateOutput struct {
	Body struct {
		Proposals []AIDesignPreview `json:"proposals"`
	}
}

type AIDesignModifyOutput struct{ Body AIDesignPreview }

type AIDesignCritiqueOutput struct {
	Body assistant.AIDesignCritiqueResult
}

type AIWriteLinesOutput struct{ Body assistant.AIWriteLinesResult }

type AIReviewOutput struct{ Body assistant.AIInvoiceReview }

type AIFollowUpOutput struct{ Body assistant.AIFollowUpDraft }

type AIUsualInvoiceOutput struct {
	Body assistant.AIUsualInvoiceProposal
}

type AIFinanceOutput struct{ Body assistant.AIFinanceAnswer }

type AIDocumentText struct {
	Text string `json:"text" minLength:"1" maxLength:"200000" doc:"The document's text. Only the first 60,000 characters are read."`
}

type AIDocumentOutput struct{ Body assistant.AIDocumentTerms }

type AIDocumentPDFForm struct {
	File huma.FormFile `form:"file" required:"true" doc:"A digital (not scanned) PDF, at most 10 MB and 50 pages"`
}

// registerAI registers the AI endpoints (docs/PLAN.md §8). Every feature is
// off until AI is configured in the environment and switched on in
// Settings → AI.
func registerAI(api huma.API, d Deps) {
	tags := []string{"AI"}
	svc, err := assistant.New(d.AI, d.DB, invoicing.New(d.DB, d.Storage, d.Renderer), d.Log)
	if err != nil {
		panic(err) // embedded skills are broken: a build problem, caught by tests
	}
	if d.AIConfigure != nil {
		d.AIConfigure(svc)
	}
	errs := []int{http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusPaymentRequired, http.StatusTooManyRequests, http.StatusServiceUnavailable}

	huma.Register(api, huma.Operation{
		OperationID: "getAIStatus",
		Method:      http.MethodGet,
		Path:        "/api/v1/ai/status",
		Summary:     "AI configuration and feature switches",
		Description: "Read-only provider details (never the key) and each feature's switch, skills and context controls.",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*AIStatusOutput, error) {
		st := AIStatus{Features: []AIFeatureStatus{}, Rules: aiRules}
		if p := svc.Provider(); p != nil {
			info := p.Info()
			st.Configured = true
			st.Provider, st.Model, st.BaseURLHost = info.Provider, info.Model, info.BaseURLHost
			st.TimeoutSeconds, st.MaxTokens = int(info.Timeout.Seconds()), info.MaxTokens
		}
		for _, f := range assistant.Features {
			fs, err := featureStatus(ctx, svc, f.Key)
			if err != nil {
				return nil, aiErr(err)
			}
			st.Features = append(st.Features, fs)
		}
		return &AIStatusOutput{Body: st}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateAIFeature",
		Method:      http.MethodPut,
		Path:        "/api/v1/ai/features/{id}",
		Summary:     "Turn an AI feature on or off and set its context controls",
		Description: "Turning a feature on needs AI to be configured (409 otherwise).",
		Tags:        tags,
		Errors:      []int{http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" enum:"design,invoice_writing,invoice_review,follow_ups,finance_qa,documents,expense_categorization"`
		Body AIFeatureUpdate
	}) (*AIFeatureOutput, error) {
		if _, err := svc.UpdateSettings(ctx, in.ID, in.Body.Enabled, in.Body.Context); err != nil {
			return nil, aiErr(err)
		}
		if d.Queries != nil {
			raw, _ := json.Marshal(map[string]any{"feature": in.ID, "enabled": in.Body.Enabled, "context": in.Body.Context})
			if err := d.Queries.InsertAudit(ctx, dbq.InsertAuditParams{Action: "ai.feature_updated", EntityType: "ai_feature", Data: raw}); err != nil && d.Log != nil {
				d.Log.Warn("ai: audit failed", "err", err)
			}
		}
		fs, err := featureStatus(ctx, svc, in.ID)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIFeatureOutput{Body: fs}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "testAIConnection",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/test",
		Summary:     "Send a tiny request to check the AI provider works",
		Description: "Always returns 200 with ok and a message; 409 when AI isn't configured.",
		Tags:        tags,
		Errors:      []int{http.StatusConflict},
	}, func(ctx context.Context, _ *struct{}) (*AITestOutput, error) {
		dur, err := svc.TestConnection(ctx)
		out := &AITestOutput{}
		out.Body.DurationMs = dur.Milliseconds()
		var ae *assistant.Error
		switch {
		case err == nil:
			out.Body.OK, out.Body.Message = true, "Connected. The model replied."
		case errors.As(err, &ae) && ae.Kind == assistant.NotConfigured:
			return nil, aiErr(err)
		case errors.As(err, &ae):
			out.Body.Message = ae.Message
		default:
			return nil, err
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listAIGenerations",
		Method:      http.MethodGet,
		Path:        "/api/v1/ai/generations",
		Summary:     "Recent AI requests",
		Description: "Every request sent to the AI provider, newest first: what was sent (no secrets), what came back, tokens, outcome and timing.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		Cursor string `query:"cursor"`
		Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	}) (*AIGenerationsOutput, error) {
		page, err := svc.Generations(ctx, in.Cursor, in.Limit)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIGenerationsOutput{Body: page}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "generateAIDesigns",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/design/generate",
		Summary:     "Generate invoice designs from a description",
		Description: "Returns 1–3 validated designs with SVG previews. Nothing is saved: load one into Design Studio and save it there.",
		Tags:        tags,
		Errors:      errs,
	}, func(ctx context.Context, in *struct {
		Body assistant.AIDesignGenerateInput
	}) (*AIDesignGenerateOutput, error) {
		ps, err := svc.GenerateDesigns(ctx, in.Body)
		if err != nil {
			return nil, aiErr(err)
		}
		out := &AIDesignGenerateOutput{}
		out.Body.Proposals = []AIDesignPreview{}
		for _, p := range ps {
			out.Body.Proposals = append(out.Body.Proposals, previewDesign(ctx, d, p))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "modifyAIDesign",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/design/modify",
		Summary:     "Change the current design from an instruction",
		Description: "Returns the whole changed design, validated, with a preview. Apply it in Design Studio only if you like it.",
		Tags:        tags,
		Errors:      errs,
	}, func(ctx context.Context, in *struct{ Body assistant.AIDesignModifyInput }) (*AIDesignModifyOutput, error) {
		p, err := svc.ModifyDesign(ctx, in.Body)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIDesignModifyOutput{Body: previewDesign(ctx, d, p)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "critiqueAIDesign",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/design/critique",
		Summary:     "Critique the current design",
		Tags:        tags,
		Errors:      errs,
	}, func(ctx context.Context, in *struct {
		Body struct {
			Spec design.Spec `json:"spec"`
		}
	}) (*AIDesignCritiqueOutput, error) {
		res, err := svc.CritiqueDesign(ctx, in.Body.Spec)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIDesignCritiqueOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "writeAIInvoiceLines",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/invoice-lines",
		Summary:     "Write line descriptions from notes",
		Description: "Proposes descriptions and details for the given lines. Quantities, units and prices are locked: a result that changes them is rejected (422).",
		Tags:        tags,
		Errors:      append([]int{http.StatusNotFound}, errs...),
	}, func(ctx context.Context, in *struct{ Body assistant.AIWriteLinesInput }) (*AIWriteLinesOutput, error) {
		res, err := svc.WriteLines(ctx, in.Body)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIWriteLinesOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reviewAIInvoice",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/invoices/{id}/review",
		Summary:     "Review a draft for missing or unclear information",
		Description: "The app's own checks plus AI wording suggestions. Never edits the invoice.",
		Tags:        tags,
		Errors:      append([]int{http.StatusNotFound}, errs...),
	}, func(ctx context.Context, in *invoiceIDInput) (*AIReviewOutput, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		res, err := svc.ReviewInvoice(ctx, id)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIReviewOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "draftAIFollowUp",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/invoices/{id}/follow-up",
		Summary:     "Draft a reminder, thank-you or confirmation",
		Description: "Returns text to copy. Nothing is sent.",
		Tags:        tags,
		Errors:      append([]int{http.StatusNotFound}, errs...),
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body assistant.AIFollowUpInput
	}) (*AIFollowUpOutput, error) {
		id, err := parseInvoiceID(in.ID)
		if err != nil {
			return nil, err
		}
		res, err := svc.DraftFollowUp(ctx, id, in.Body)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIFollowUpOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "prepareAIUsualInvoice",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/clients/{id}/usual-invoice",
		Summary:     "Prepare the client's usual invoice",
		Description: "Proposes a new draft from the client's most recent issued invoice: same lines, rates, currency, taxes and terms, with periods in descriptions moved forward. Nothing is saved: create the draft with createInvoice after review.",
		Tags:        tags,
		Errors:      append([]int{http.StatusNotFound}, errs...),
	}, func(ctx context.Context, in *struct {
		ID uuid.UUID `path:"id" format:"uuid"`
	}) (*AIUsualInvoiceOutput, error) {
		res, err := svc.PrepareUsualInvoice(ctx, in.ID)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIUsualInvoiceOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "askAIFinance",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/finance/ask",
		Summary:     "Ask a question about your invoices, payments, accounts, expenses, projects and time",
		Description: "Answered with fixed read-only lookups; amounts in different currencies are never added together. Figures are marked verified when they match a lookup result exactly.",
		Tags:        tags,
		Errors:      errs,
	}, func(ctx context.Context, in *struct{ Body assistant.AIFinanceQuestion }) (*AIFinanceOutput, error) {
		res, err := svc.AskFinance(ctx, in.Body)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIFinanceOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "extractAIDocumentTerms",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/documents/extract",
		Summary:     "Propose terms from pasted document text",
		Description: "Returns proposed parties, rate, currency, payment terms, dates and billing frequency, each with the excerpt it came from. Nothing is saved.",
		Tags:        tags,
		Errors:      errs,
	}, func(ctx context.Context, in *struct{ Body AIDocumentText }) (*AIDocumentOutput, error) {
		res, err := svc.ExtractTerms(ctx, in.Body.Text, "text", 0)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIDocumentOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:  "extractAIDocumentTermsFromPDF",
		Method:       http.MethodPost,
		Path:         "/api/v1/ai/documents/extract-pdf",
		Summary:      "Propose terms from a text PDF",
		Description:  "Reads the PDF's text (no OCR: scanned documents aren't supported), then proposes terms like the text endpoint. At most 10 MB and 50 pages.",
		Tags:         tags,
		MaxBodyBytes: assistant.MaxDocumentBytes + 1<<20,
		RequestBody: &huma.RequestBody{
			Required: true,
			Content: map[string]*huma.MediaType{"multipart/form-data": {
				Schema: &huma.Schema{
					Type:     "object",
					Required: []string{"file"},
					Properties: map[string]*huma.Schema{"file": {
						Type: "string", Format: "binary",
						Description: "A digital (not scanned) PDF, at most 10 MB and 50 pages",
					}},
				},
				Encoding: map[string]*huma.Encoding{"file": {ContentType: "application/pdf,application/octet-stream"}}, // the content is checked for %PDF- anyway
			}},
		},
		Errors: append([]int{http.StatusRequestEntityTooLarge}, errs...),
	}, func(ctx context.Context, in *struct {
		RawBody huma.MultipartFormFiles[AIDocumentPDFForm]
	}) (*AIDocumentOutput, error) {
		// Check the feature first so a disabled feature never reads the file.
		if err := svc.Check(ctx, assistant.FeatureDocuments); err != nil {
			return nil, aiErr(err)
		}
		form := in.RawBody.Data()
		if form == nil || !form.File.IsSet {
			return nil, huma.Error422UnprocessableEntity("Choose a PDF to upload.", &huma.ErrorDetail{Location: "body.file", Message: "Choose a PDF to upload."})
		}
		data, err := io.ReadAll(io.LimitReader(form.File, assistant.MaxDocumentBytes+1))
		if err != nil {
			return nil, err
		}
		text, pages, err := assistant.PDFText(ctx, data)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error(), &huma.ErrorDetail{Location: "body.file", Message: err.Error()})
		}
		res, err := svc.ExtractTerms(ctx, text, "pdf", pages)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIDocumentOutput{Body: res}, nil
	})

	registerAIWork(api, d, svc) // ai_work.go: expense categories, contract terms
}

func featureStatus(ctx context.Context, svc *assistant.Service, key string) (AIFeatureStatus, error) {
	f, ok := assistant.Feature(key)
	if !ok {
		return AIFeatureStatus{}, &assistant.Error{Kind: assistant.NotFound, Message: "There is no AI feature called " + key + "."}
	}
	st, err := svc.Settings(ctx, key)
	if err != nil {
		return AIFeatureStatus{}, err
	}
	fs := AIFeatureStatus{Key: f.Key, Label: f.Label, Description: f.Description, Enabled: st.Enabled, Skills: []AISkillInfo{}, Context: []AIContextControl{}}
	skills := svc.Skills()
	names := append([]string{}, f.Skills...)
	sort.Strings(names)
	for _, n := range names {
		if sk, ok := skills[n]; ok {
			fs.Skills = append(fs.Skills, AISkillInfo{Name: sk.Name, Description: sk.Description})
		}
	}
	for _, o := range f.Context {
		fs.Context = append(fs.Context, AIContextControl{Key: o.Key, Label: o.Label, Description: o.Description, Value: st.Context[o.Key]})
	}
	return fs, nil
}

// previewDesign renders the first page of a proposal with sample data and
// the default business profile.
func previewDesign(ctx context.Context, d Deps, p assistant.AIDesignProposal) AIDesignPreview {
	out := AIDesignPreview{AIDesignProposal: p}
	if p.Spec == nil {
		return out
	}
	spec, doc, _, _, err := prepare(RenderRequest{Spec: *p.Spec})
	if err != nil {
		return out
	}
	if _, err := useBusiness(ctx, d, &doc, nil); err != nil {
		return out
	}
	res, err := renderWith(ctx, d, doc, spec, render.FormatSVG)
	if err != nil || len(res.Pages) == 0 {
		if d.Log != nil && err != nil {
			d.Log.Warn("ai: design preview failed", "err", err)
		}
		return out
	}
	out.Preview = string(res.Pages[0])
	out.PageSize = res.PageSize
	return out
}

// aiErr maps assistant errors to HTTP errors.
func aiErr(err error) error {
	var ae *assistant.Error
	if !errors.As(err, &ae) {
		var pe *ai.Error
		if errors.As(err, &pe) {
			return providerStatus(pe.Kind, pe.Message)
		}
		return err
	}
	var details []error
	if ae.Field != "" {
		details = append(details, &huma.ErrorDetail{Location: ae.Field, Message: ae.Message})
	}
	for _, dt := range ae.Details {
		details = append(details, &huma.ErrorDetail{Location: dt.Location, Message: dt.Message})
	}
	switch ae.Kind {
	case assistant.NotConfigured:
		return huma.Error409Conflict(ae.Message)
	case assistant.Disabled:
		return huma.Error403Forbidden(ae.Message)
	case assistant.NotFound:
		return huma.Error404NotFound(ae.Message)
	case assistant.Conflict:
		return huma.Error409Conflict(ae.Message)
	case assistant.Invalid, assistant.Rejected:
		return huma.Error422UnprocessableEntity(ae.Message, details...)
	case assistant.Provider:
		return providerStatus(ae.Cause, ae.Message)
	}
	return err
}

// providerStatus is the status for a failed call to the AI provider. It never
// answers 502 or 504: proxies such as Cloudflare replace those with their own
// page, and the message is lost.
func providerStatus(kind ai.ErrorKind, message string) error {
	switch kind {
	case ai.ErrBilling:
		return huma.NewError(http.StatusPaymentRequired, message)
	case ai.ErrRateLimit:
		return huma.Error429TooManyRequests(message)
	case ai.ErrRefused, ai.ErrBadOutput:
		return huma.Error422UnprocessableEntity(message)
	default: // timeout, unreachable, or this server's AI settings are wrong
		return huma.Error503ServiceUnavailable(message)
	}
}
