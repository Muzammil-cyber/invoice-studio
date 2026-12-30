package httpapi

import (
	"context"
	"net/http"
	"path"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"invoice-studio/api/internal/assistant"
	"invoice-studio/api/internal/files"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/work"
)

// AI on work records (docs/PLAN.md §8, wave 2): expense categorization and
// reading a contract's terms to apply them to the contract or a project.
// Suggestions are proposals; the apply endpoints save only what the owner
// confirmed, and log each change in the audit log.

type AICategorizeOutput struct{ Body assistant.AICategorizeResult }

type AIApplyCategoriesOutput struct {
	Body assistant.AIApplyCategoriesResult
}

type AIContractTermsInput struct {
	Text   string `json:"text,omitempty" maxLength:"200000" doc:"The contract's text. Leave out to read the contract's attached PDF instead."`
	FileID string `json:"fileId,omitempty" format:"uuid" doc:"Which attached PDF to read; defaults to the first PDF attached to the contract"`
}

type AIContractTerms struct {
	Terms    assistant.AIDocumentTerms `json:"terms"`
	FileName string                    `json:"fileName" doc:"The attached PDF that was read, or empty for pasted text"`
}

type AIContractTermsOutput struct{ Body AIContractTerms }

type AIApplyTermsOutput struct{ Body work.AIApplyTermsResult }

func registerAIWork(api huma.API, d Deps, svc *assistant.Service) {
	tags := []string{"AI"}
	workSvc := work.New(d.DB, d.Storage, d.Renderer, invoicing.New(d.DB, d.Storage, d.Renderer))
	errs := []int{http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusPaymentRequired, http.StatusTooManyRequests, http.StatusServiceUnavailable}

	huma.Register(api, huma.Operation{
		OperationID: "suggestAIExpenseCategories",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/expenses/categorize",
		Summary:     "Suggest categories for expenses",
		Description: "Suggests a category for each expense (the given ones, or the newest uncategorized ones), preferring your existing categories; new ones are marked isNew. Nothing is saved: apply the rows you confirm with applyAIExpenseCategories.",
		Tags:        tags,
		Errors:      append([]int{http.StatusNotFound}, errs...),
	}, func(ctx context.Context, in *struct{ Body assistant.AICategorizeInput }) (*AICategorizeOutput, error) {
		res, err := svc.SuggestCategories(ctx, in.Body)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AICategorizeOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "applyAIExpenseCategories",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/expenses/categories/apply",
		Summary:     "Apply confirmed expense categories",
		Description: "Saves the categories you confirmed. Only the category changes: amounts, dates, currencies and billing are never touched. Each change is written to the audit log.",
		Tags:        tags,
		Errors:      []int{http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *struct {
		Body assistant.AIApplyCategoriesInput
	}) (*AIApplyCategoriesOutput, error) {
		res, err := svc.ApplyExpenseCategories(ctx, in.Body)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIApplyCategoriesOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "readAIContractTerms",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/contracts/{id}/terms",
		Summary:     "Read a contract's terms with AI",
		Description: "Proposes rate, currency, payment terms, dates, billing frequency and notes from pasted text or the contract's attached PDF (text PDFs only; scanned documents aren't supported), each with its excerpt. Nothing is saved.",
		Tags:        tags,
		Errors:      append([]int{http.StatusNotFound}, errs...),
	}, func(ctx context.Context, in *struct {
		ID   uuid.UUID `path:"id" format:"uuid"`
		Body AIContractTermsInput
	}) (*AIContractTermsOutput, error) {
		if err := svc.Check(ctx, assistant.FeatureDocuments); err != nil {
			return nil, aiErr(err)
		}
		c, err := workSvc.GetContract(ctx, in.ID)
		if err != nil {
			return nil, workErr(err)
		}
		if strings.TrimSpace(in.Body.Text) != "" {
			terms, err := svc.ExtractTerms(ctx, in.Body.Text, "text", 0)
			if err != nil {
				return nil, aiErr(err)
			}
			return &AIContractTermsOutput{Body: AIContractTerms{Terms: terms}}, nil
		}
		var pick *work.WorkAttachment
		for i, f := range c.Files {
			isPDF := f.ContentType == "application/pdf" || strings.EqualFold(path.Ext(f.Filename), ".pdf")
			if in.Body.FileID != "" {
				if f.ID == in.Body.FileID {
					if !isPDF {
						return nil, huma.Error422UnprocessableEntity("Only PDF files can be read. Paste the contract's text instead.", &huma.ErrorDetail{Location: "body.fileId", Message: "not a PDF"})
					}
					pick = &c.Files[i]
				}
			} else if isPDF && pick == nil {
				pick = &c.Files[i]
			}
		}
		if pick == nil {
			if in.Body.FileID != "" {
				return nil, huma.Error404NotFound("That file isn't attached to this contract.")
			}
			return nil, huma.Error422UnprocessableEntity("This contract has no PDF attached. Attach the signed PDF, or paste the contract's text.", &huma.ErrorDetail{Location: "body.text", Message: "paste the contract's text or attach a PDF"})
		}
		fileID, err := uuid.Parse(pick.ID)
		if err != nil {
			return nil, err
		}
		_, data, err := files.Load(ctx, d.Queries, d.Storage, fileID)
		if err != nil {
			return nil, err
		}
		text, pages, err := assistant.PDFText(ctx, data)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error(), &huma.ErrorDetail{Location: "body.fileId", Message: err.Error()})
		}
		terms, err := svc.ExtractTerms(ctx, text, "pdf", pages)
		if err != nil {
			return nil, aiErr(err)
		}
		return &AIContractTermsOutput{Body: AIContractTerms{Terms: terms, FileName: pick.Filename}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "applyAIContractTerms",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/contracts/{id}/apply-terms",
		Summary:     "Apply confirmed terms to a contract and project",
		Description: "Saves only the terms you chose, onto the contract and optionally a new or existing project of the same client, in one transaction. Each applied field is written to the audit log with the excerpt it came from. Notes are added to existing notes, never replace them.",
		Tags:        tags,
		Errors:      []int{http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *struct {
		ID   uuid.UUID `path:"id" format:"uuid"`
		Body work.AIApplyTermsInput
	}) (*AIApplyTermsOutput, error) {
		if err := svc.Check(ctx, assistant.FeatureDocuments); err != nil {
			return nil, aiErr(err)
		}
		res, err := workSvc.ApplyContractTerms(ctx, in.ID, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &AIApplyTermsOutput{Body: res}, nil
	})
}
