package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/render"
	"invoice-studio/api/internal/work"
)

// ── shared shapes ───────────────────────────────────────────────────────────

type workIDInput struct {
	ID string `path:"id" format:"uuid"`
}

type workFileInput struct {
	ID     string `path:"id" format:"uuid"`
	FileID string `path:"fileId" format:"uuid"`
}

type WorkAttachmentForm struct {
	File huma.FormFile `form:"file" required:"true" doc:"A PDF, PNG or JPEG file, at most 10 MB"`
}

type workAttachmentInput struct {
	ID      string `path:"id" format:"uuid"`
	RawBody huma.MultipartFormFiles[WorkAttachmentForm]
}

// attachmentBody documents the multipart body so generated clients take a Blob.
func attachmentBody() *huma.RequestBody {
	return &huma.RequestBody{
		Required: true,
		Content: map[string]*huma.MediaType{"multipart/form-data": {
			Schema: &huma.Schema{
				Type:     "object",
				Required: []string{"file"},
				Properties: map[string]*huma.Schema{"file": {
					Type: "string", Format: "binary", Description: "A PDF, PNG or JPEG file, at most 10 MB",
				}},
			},
			Encoding: map[string]*huma.Encoding{"file": {ContentType: "application/octet-stream"}},
		}},
	}
}

// readAttachment checks an upload by content (PDF, PNG or JPEG only).
func readAttachment(in *workAttachmentInput) (work.Attachment, error) {
	form := in.RawBody.Data()
	if form == nil || !form.File.IsSet {
		return work.Attachment{}, huma.Error422UnprocessableEntity("Choose a file to upload.", &huma.ErrorDetail{Location: "body.file", Message: "Choose a PDF, PNG or JPEG file to upload."})
	}
	if form.File.Size > work.MaxAttachmentBytes {
		msg := "The file is larger than 10 MB. Upload a smaller scan or export."
		return work.Attachment{}, huma.Error422UnprocessableEntity(msg, &huma.ErrorDetail{Location: "body.file", Message: msg})
	}
	data, err := io.ReadAll(io.LimitReader(form.File, work.MaxAttachmentBytes+1))
	if err != nil {
		return work.Attachment{}, err
	}
	a, err := work.PrepareAttachment(form.File.Filename, data)
	if errors.Is(err, work.ErrAttachment) {
		msg := err.Error()
		if _, rest, ok := cutPrefix(msg, work.ErrAttachment.Error()+": "); ok {
			msg = rest
		}
		msg = capitalizeFirst(msg) + "."
		return work.Attachment{}, huma.Error422UnprocessableEntity(msg, &huma.ErrorDetail{Location: "body.file", Message: msg})
	}
	return a, err
}

func cutPrefix(s, prefix string) (string, string, bool) {
	if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
		return prefix, s[len(prefix):], true
	}
	return "", s, false
}

func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	if s[0] >= 'a' && s[0] <= 'z' {
		return string(s[0]-'a'+'A') + s[1:]
	}
	return s
}

func parseWorkID(s, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, huma.Error404NotFound(what + " not found")
	}
	return id, nil
}

// workErr turns work and invoicing errors into problem responses.
func workErr(err error) error {
	var nf *work.NotFoundError
	var ve *work.ValidationError
	var ce *work.ConflictError
	var ive *invoicing.ValidationError
	var ice *invoicing.ConflictError
	switch {
	case errors.As(err, &nf):
		return huma.Error404NotFound(nf.Error())
	case errors.As(err, &ve):
		details := make([]error, 0, len(ve.Fields))
		for _, f := range ve.Fields {
			details = append(details, &huma.ErrorDetail{Location: f.Location, Message: f.Message})
		}
		return huma.Error422UnprocessableEntity(ve.Message, details...)
	case errors.As(err, &ce):
		return huma.Error409Conflict(ce.Message)
	case errors.As(err, &ive):
		// Problems with the invoice built from work (e.g. an archived client or a
		// missing business profile): say so on the request as a whole.
		details := make([]error, 0, len(ive.Fields))
		for _, f := range ive.Fields {
			details = append(details, &huma.ErrorDetail{Location: f.Location, Message: f.Message})
		}
		return huma.Error422UnprocessableEntity("the invoice can't be created: "+ive.Error(), details...)
	case errors.As(err, &ice):
		return huma.Error409Conflict(ice.Message)
	case errors.Is(err, invoicing.ErrNotFound):
		return huma.Error404NotFound("invoice not found")
	case errors.Is(err, work.ErrNoRenderer):
		return huma.Error503ServiceUnavailable("the PDF renderer isn't available on this server")
	case errors.Is(err, render.ErrRender):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return err
}

// ── outputs ─────────────────────────────────────────────────────────────────

type ProjectOutput struct{ Body work.Project }
type ProjectListOutput struct{ Body work.ProjectListResult }
type ProjectSummaryOutput struct{ Body work.ProjectSummary }
type ContractOutput struct{ Body work.Contract }
type ContractListOutput struct{ Body work.ContractListResult }
type WorkLogOutput struct{ Body work.WorkLog }

type WorkLogUnbillOutput struct{ Body work.WorkLogUnbillResult }

type ExpenseUnbillOutput struct{ Body work.ExpenseUnbillResult }

type workUnbillInput struct {
	ID   string            `path:"id" format:"uuid"`
	Body *work.UnbillInput `doc:"Optional"`
}

func (in *workUnbillInput) unbill() work.UnbillInput {
	if in.Body == nil {
		return work.UnbillInput{}
	}
	return *in.Body
}

type WorkLogListOutput struct{ Body work.WorkLogListResult }
type WorkBillOutput struct{ Body work.WorkBillResult }
type ExpenseOutput struct{ Body work.Expense }
type ExpenseListOutput struct{ Body work.ExpenseListResult }
type ExpenseBillOutput struct{ Body work.ExpenseBillResult }
type EstimateOutput struct{ Body work.Estimate }
type EstimateListOutput struct{ Body work.EstimateListResult }
type EstimateConvertOutput struct{ Body work.EstimateConvertResult }
type InvoiceSourcesOutput struct{ Body work.InvoiceSources }

type EstimatePreviewOutput struct {
	Body struct {
		Pages    []string        `json:"pages" doc:"One SVG document per page"`
		PageSize render.PageSize `json:"pageSize"`
	}
}

// registerWork registers: projects, contracts, work logs, expenses, estimates,
// and billing work and expenses onto invoices.
func registerWork(api huma.API, d Deps) {
	svc := work.New(d.DB, d.Storage, d.Renderer, invoicing.New(d.DB, d.Storage, d.Renderer))
	registerProjects(api, svc)
	registerContracts(api, svc)
	registerWorkLogs(api, svc)
	registerExpenses(api, svc)
	registerEstimates(api, svc)
}

func registerProjects(api huma.API, svc *work.Service) {
	tags := []string{"Projects"}
	base := "/api/v1/projects"

	huma.Register(api, huma.Operation{
		OperationID: "listProjects", Method: http.MethodGet, Path: base, Summary: "List projects",
		Description: "By name, with cursor pagination. Archived projects are left out unless status=archived or all.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct{ work.ProjectListFilter }) (*ProjectListOutput, error) {
		res, err := svc.ListProjects(ctx, in.ProjectListFilter)
		if err != nil {
			return nil, workErr(err)
		}
		return &ProjectListOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createProject", Method: http.MethodPost, Path: base, Summary: "Create a project",
		Tags: tags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body work.ProjectInput }) (*ProjectOutput, error) {
		p, err := svc.CreateProject(ctx, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &ProjectOutput{Body: p}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getProject", Method: http.MethodGet, Path: base + "/{id}", Summary: "Get a project", Tags: tags,
	}, func(ctx context.Context, in *workIDInput) (*ProjectOutput, error) {
		id, err := parseWorkID(in.ID, "project")
		if err != nil {
			return nil, err
		}
		p, err := svc.GetProject(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		return &ProjectOutput{Body: p}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateProject", Method: http.MethodPut, Path: base + "/{id}", Summary: "Replace a project",
		Description: "Set status to archived to hide it. Work already logged keeps its rate and currency.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body work.ProjectInput
	}) (*ProjectOutput, error) {
		id, err := parseWorkID(in.ID, "project")
		if err != nil {
			return nil, err
		}
		p, err := svc.UpdateProject(ctx, id, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &ProjectOutput{Body: p}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteProject", Method: http.MethodDelete, Path: base + "/{id}", Summary: "Delete a project",
		Description:   "Only for projects without work, expenses, estimates or invoices. Its billing schedule is removed; its contracts stay.",
		Tags:          tags,
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *struct {
		ID string `path:"id" format:"uuid"`
	}) (*struct{}, error) {
		id, err := parseWorkID(in.ID, "project")
		if err != nil {
			return nil, err
		}
		if err := svc.DeleteProject(ctx, id); err != nil {
			return nil, workErr(err)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getProjectSummary", Method: http.MethodGet, Path: base + "/{id}/summary",
		Summary:     "Totals for a project page",
		Description: "Logged, billed and unbilled work, budget use, expenses, estimates and the invoices work went onto.",
		Tags:        tags,
	}, func(ctx context.Context, in *workIDInput) (*ProjectSummaryOutput, error) {
		id, err := parseWorkID(in.ID, "project")
		if err != nil {
			return nil, err
		}
		res, err := svc.ProjectSummary(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		return &ProjectSummaryOutput{Body: res}, nil
	})
}

func registerContracts(api huma.API, svc *work.Service) {
	tags := []string{"Contracts"}
	base := "/api/v1/contracts"

	huma.Register(api, huma.Operation{
		OperationID: "listContracts", Method: http.MethodGet, Path: base, Summary: "List contracts",
		Description: "Newest first. expiring=true keeps contracts ending within 30 days.", Tags: tags,
	}, func(ctx context.Context, in *struct{ work.ContractListFilter }) (*ContractListOutput, error) {
		res, err := svc.ListContracts(ctx, in.ContractListFilter)
		if err != nil {
			return nil, workErr(err)
		}
		return &ContractListOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createContract", Method: http.MethodPost, Path: base, Summary: "Create a contract",
		Description: "Attach signed files afterwards with POST /api/v1/contracts/{id}/files.",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body work.ContractInput }) (*ContractOutput, error) {
		c, err := svc.CreateContract(ctx, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &ContractOutput{Body: c}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getContract", Method: http.MethodGet, Path: base + "/{id}", Summary: "Get a contract", Tags: tags,
	}, func(ctx context.Context, in *workIDInput) (*ContractOutput, error) {
		id, err := parseWorkID(in.ID, "contract")
		if err != nil {
			return nil, err
		}
		c, err := svc.GetContract(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		return &ContractOutput{Body: c}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateContract", Method: http.MethodPut, Path: base + "/{id}", Summary: "Replace a contract", Tags: tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body work.ContractInput
	}) (*ContractOutput, error) {
		id, err := parseWorkID(in.ID, "contract")
		if err != nil {
			return nil, err
		}
		c, err := svc.UpdateContract(ctx, id, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &ContractOutput{Body: c}, nil
	})

	for _, a := range []struct {
		op, path, summary string
		archived          bool
	}{
		{"archiveContract", "/archive", "Archive a contract", true},
		{"restoreContract", "/restore", "Restore an archived contract", false},
	} {
		huma.Register(api, huma.Operation{
			OperationID: a.op, Method: http.MethodPost, Path: base + "/{id}" + a.path, Summary: a.summary, Tags: tags,
		}, func(ctx context.Context, in *workIDInput) (*ContractOutput, error) {
			id, err := parseWorkID(in.ID, "contract")
			if err != nil {
				return nil, err
			}
			c, err := svc.SetContractArchived(ctx, id, a.archived)
			if err != nil {
				return nil, workErr(err)
			}
			return &ContractOutput{Body: c}, nil
		})
	}

	huma.Register(api, huma.Operation{
		OperationID: "addContractFile", Method: http.MethodPost, Path: base + "/{id}/files",
		Summary:     "Attach a file to a contract",
		Description: "PDF, PNG or JPEG only, checked by content; at most 10 MB. SVG and HTML are refused.",
		Tags:        tags, MaxBodyBytes: work.MaxAttachmentBytes + 1<<20, RequestBody: attachmentBody(),
		Errors: []int{http.StatusNotFound, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *workAttachmentInput) (*ContractOutput, error) {
		id, err := parseWorkID(in.ID, "contract")
		if err != nil {
			return nil, err
		}
		a, err := readAttachment(in)
		if err != nil {
			return nil, err
		}
		c, err := svc.AttachContractFile(ctx, id, a)
		if err != nil {
			return nil, workErr(err)
		}
		return &ContractOutput{Body: c}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "removeContractFile", Method: http.MethodDelete, Path: base + "/{id}/files/{fileId}",
		Summary: "Remove a file from a contract", Description: "The stored file is kept for the record.", Tags: tags,
	}, func(ctx context.Context, in *workFileInput) (*ContractOutput, error) {
		id, err := parseWorkID(in.ID, "contract")
		if err != nil {
			return nil, err
		}
		fid, err := parseWorkID(in.FileID, "contract file")
		if err != nil {
			return nil, err
		}
		c, err := svc.RemoveContractFile(ctx, id, fid)
		if err != nil {
			return nil, workErr(err)
		}
		return &ContractOutput{Body: c}, nil
	})
}

func registerWorkLogs(api huma.API, svc *work.Service) {
	tags := []string{"Time"}
	base := "/api/v1/work-logs"

	huma.Register(api, huma.Operation{
		OperationID: "listWorkLogs", Method: http.MethodGet, Path: base, Summary: "List work logs",
		Description: "Newest first, with totals per unit and currency for the whole filtered set (use from/to for a week).",
		Tags:        tags,
	}, func(ctx context.Context, in *struct{ work.WorkLogListFilter }) (*WorkLogListOutput, error) {
		res, err := svc.ListWorkLogs(ctx, in.WorkLogListFilter)
		if err != nil {
			return nil, workErr(err)
		}
		return &WorkLogListOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createWorkLog", Method: http.MethodPost, Path: base, Summary: "Log work",
		Tags: tags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body work.WorkLogInput }) (*WorkLogOutput, error) {
		w, err := svc.CreateWorkLog(ctx, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &WorkLogOutput{Body: w}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "billWorkLogs", Method: http.MethodPost, Path: base + "/bill", Summary: "Bill unbilled work",
		Description: "Creates an invoice draft with the project's or client's billable, unbilled work as lines and marks the work billed. " +
			"Deleting the draft unbills the work again.",
		Tags: tags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body work.WorkBillInput }) (*WorkBillOutput, error) {
		res, err := svc.BillWork(ctx, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &WorkBillOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateWorkLog", Method: http.MethodPut, Path: base + "/{id}", Summary: "Replace a work log",
		Description: "Billed work can't change (409) until it is unbilled.", Tags: tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body work.WorkLogInput
	}) (*WorkLogOutput, error) {
		id, err := parseWorkID(in.ID, "work log")
		if err != nil {
			return nil, err
		}
		w, err := svc.UpdateWorkLog(ctx, id, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &WorkLogOutput{Body: w}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteWorkLog", Method: http.MethodDelete, Path: base + "/{id}", Summary: "Remove a work log",
		Description: "Archived, not erased. Billed work can't be removed (409).", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *workIDInput) (*struct{}, error) {
		id, err := parseWorkID(in.ID, "work log")
		if err != nil {
			return nil, err
		}
		if err := svc.ArchiveWorkLog(ctx, id); err != nil {
			return nil, workErr(err)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "unbillWorkLog", Method: http.MethodPost, Path: base + "/{id}/unbill", Summary: "Take work off its invoice",
		Description: "Only while the invoice is a draft or void. By default the entry's line is also removed from the draft " +
			"(a line grouping several entries is recalculated, or removed when none are left), in the same transaction. " +
			"Send removeLine: false to leave the draft's lines alone.", Tags: tags,
	}, func(ctx context.Context, in *workUnbillInput) (*WorkLogUnbillOutput, error) {
		id, err := parseWorkID(in.ID, "work log")
		if err != nil {
			return nil, err
		}
		w, err := svc.UnbillWorkLog(ctx, id, in.unbill())
		if err != nil {
			return nil, workErr(err)
		}
		return &WorkLogUnbillOutput{Body: w}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getInvoiceSources", Method: http.MethodGet, Path: "/api/v1/invoices/{id}/sources",
		Summary:     "What an invoice was made from",
		Description: "The estimate it was converted from, and the work logs and expenses billed to it.",
		Tags:        []string{"Invoices"},
	}, func(ctx context.Context, in *workIDInput) (*InvoiceSourcesOutput, error) {
		id, err := parseWorkID(in.ID, "invoice")
		if err != nil {
			return nil, err
		}
		res, err := svc.InvoiceSources(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		return &InvoiceSourcesOutput{Body: res}, nil
	})
}

func registerExpenses(api huma.API, svc *work.Service) {
	tags := []string{"Expenses"}
	base := "/api/v1/expenses"

	huma.Register(api, huma.Operation{
		OperationID: "listExpenses", Method: http.MethodGet, Path: base, Summary: "List expenses",
		Description: "Newest first, with per-currency totals for the whole filtered set.", Tags: tags,
	}, func(ctx context.Context, in *struct{ work.ExpenseListFilter }) (*ExpenseListOutput, error) {
		res, err := svc.ListExpenses(ctx, in.ExpenseListFilter)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseListOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createExpense", Method: http.MethodPost, Path: base, Summary: "Record an expense",
		Description: "Attach receipts afterwards with POST /api/v1/expenses/{id}/receipts.",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body work.ExpenseInput }) (*ExpenseOutput, error) {
		e, err := svc.CreateExpense(ctx, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseOutput{Body: e}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "billExpenses", Method: http.MethodPost, Path: base + "/bill", Summary: "Add expenses to an invoice",
		Description: "Adds billable expenses to an existing invoice draft, or a new one, as lines or charges, and marks them billed.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct{ Body work.ExpenseBillInput }) (*ExpenseBillOutput, error) {
		res, err := svc.BillExpenses(ctx, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseBillOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getExpense", Method: http.MethodGet, Path: base + "/{id}", Summary: "Get an expense", Tags: tags,
	}, func(ctx context.Context, in *workIDInput) (*ExpenseOutput, error) {
		id, err := parseWorkID(in.ID, "expense")
		if err != nil {
			return nil, err
		}
		e, err := svc.GetExpense(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseOutput{Body: e}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateExpense", Method: http.MethodPut, Path: base + "/{id}", Summary: "Replace an expense",
		Description: "Billed expenses can't change (409) until they are unbilled.", Tags: tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body work.ExpenseInput
	}) (*ExpenseOutput, error) {
		id, err := parseWorkID(in.ID, "expense")
		if err != nil {
			return nil, err
		}
		e, err := svc.UpdateExpense(ctx, id, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseOutput{Body: e}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteExpense", Method: http.MethodDelete, Path: base + "/{id}", Summary: "Remove an expense",
		Description: "Archived, not erased. Billed expenses can't be removed (409).", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *workIDInput) (*struct{}, error) {
		id, err := parseWorkID(in.ID, "expense")
		if err != nil {
			return nil, err
		}
		if err := svc.ArchiveExpense(ctx, id); err != nil {
			return nil, workErr(err)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "unbillExpense", Method: http.MethodPost, Path: base + "/{id}/unbill", Summary: "Take an expense off its invoice",
		Description: "Only while the invoice is a draft or void. By default the line or charge the expense produced is also removed " +
			"from the draft, in the same transaction. Send removeLine: false to leave the draft alone.", Tags: tags,
	}, func(ctx context.Context, in *workUnbillInput) (*ExpenseUnbillOutput, error) {
		id, err := parseWorkID(in.ID, "expense")
		if err != nil {
			return nil, err
		}
		e, err := svc.UnbillExpense(ctx, id, in.unbill())
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseUnbillOutput{Body: e}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "addExpenseReceipt", Method: http.MethodPost, Path: base + "/{id}/receipts",
		Summary:     "Attach a receipt to an expense",
		Description: "PDF, PNG or JPEG only, checked by content; at most 10 MB. SVG and HTML are refused.",
		Tags:        tags, MaxBodyBytes: work.MaxAttachmentBytes + 1<<20, RequestBody: attachmentBody(),
		Errors: []int{http.StatusNotFound, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *workAttachmentInput) (*ExpenseOutput, error) {
		id, err := parseWorkID(in.ID, "expense")
		if err != nil {
			return nil, err
		}
		a, err := readAttachment(in)
		if err != nil {
			return nil, err
		}
		e, err := svc.AttachReceipt(ctx, id, a)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseOutput{Body: e}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "removeExpenseReceipt", Method: http.MethodDelete, Path: base + "/{id}/receipts/{fileId}",
		Summary: "Remove a receipt from an expense", Description: "The stored file is kept for the record.", Tags: tags,
	}, func(ctx context.Context, in *workFileInput) (*ExpenseOutput, error) {
		id, err := parseWorkID(in.ID, "expense")
		if err != nil {
			return nil, err
		}
		fid, err := parseWorkID(in.FileID, "receipt")
		if err != nil {
			return nil, err
		}
		e, err := svc.RemoveReceipt(ctx, id, fid)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseOutput{Body: e}, nil
	})
}

func registerEstimates(api huma.API, svc *work.Service) {
	tags := []string{"Estimates"}
	base := "/api/v1/estimates"

	huma.Register(api, huma.Operation{
		OperationID: "listEstimates", Method: http.MethodGet, Path: base, Summary: "List estimates",
		Description: "Newest first, with cursor pagination.", Tags: tags,
	}, func(ctx context.Context, in *struct{ work.EstimateListFilter }) (*EstimateListOutput, error) {
		res, err := svc.ListEstimates(ctx, in.EstimateListFilter)
		if err != nil {
			return nil, workErr(err)
		}
		return &EstimateListOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createEstimate", Method: http.MethodPost, Path: base, Summary: "Create a draft estimate",
		Description: "Numbered from the business profile's estimate sequence (EST-{year}-{seq:3}), separate from invoices.",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body work.EstimateInput }) (*EstimateOutput, error) {
		e, err := svc.CreateEstimate(ctx, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &EstimateOutput{Body: e}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getEstimate", Method: http.MethodGet, Path: base + "/{id}", Summary: "Get an estimate", Tags: tags,
	}, func(ctx context.Context, in *workIDInput) (*EstimateOutput, error) {
		id, err := parseWorkID(in.ID, "estimate")
		if err != nil {
			return nil, err
		}
		e, err := svc.GetEstimate(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		return &EstimateOutput{Body: e}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateEstimate", Method: http.MethodPut, Path: base + "/{id}", Summary: "Replace an estimate",
		Description: "Draft and sent estimates can change; accepted, declined and expired ones can't (409).", Tags: tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body work.EstimateInput
	}) (*EstimateOutput, error) {
		id, err := parseWorkID(in.ID, "estimate")
		if err != nil {
			return nil, err
		}
		e, err := svc.UpdateEstimate(ctx, id, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &EstimateOutput{Body: e}, nil
	})

	for _, st := range []struct{ op, path, status, summary string }{
		{"sendEstimate", "/send", "sent", "Mark an estimate sent"},
		{"acceptEstimate", "/accept", "accepted", "Mark an estimate accepted"},
		{"declineEstimate", "/decline", "declined", "Mark an estimate declined"},
		{"expireEstimate", "/expire", "expired", "Mark an estimate expired"},
		{"reopenEstimate", "/reopen", "draft", "Move a sent estimate back to draft"},
	} {
		huma.Register(api, huma.Operation{
			OperationID: st.op, Method: http.MethodPost, Path: base + "/{id}" + st.path, Summary: st.summary, Tags: tags,
		}, func(ctx context.Context, in *workIDInput) (*EstimateOutput, error) {
			id, err := parseWorkID(in.ID, "estimate")
			if err != nil {
				return nil, err
			}
			e, err := svc.SetEstimateStatus(ctx, id, st.status)
			if err != nil {
				return nil, workErr(err)
			}
			return &EstimateOutput{Body: e}, nil
		})
	}

	for _, a := range []struct {
		op, path, summary string
		archived          bool
	}{
		{"archiveEstimate", "/archive", "Archive an estimate", true},
		{"restoreEstimate", "/restore", "Restore an archived estimate", false},
	} {
		huma.Register(api, huma.Operation{
			OperationID: a.op, Method: http.MethodPost, Path: base + "/{id}" + a.path, Summary: a.summary, Tags: tags,
		}, func(ctx context.Context, in *workIDInput) (*EstimateOutput, error) {
			id, err := parseWorkID(in.ID, "estimate")
			if err != nil {
				return nil, err
			}
			e, err := svc.SetEstimateArchived(ctx, id, a.archived)
			if err != nil {
				return nil, workErr(err)
			}
			return &EstimateOutput{Body: e}, nil
		})
	}

	huma.Register(api, huma.Operation{
		OperationID: "deleteEstimate", Method: http.MethodDelete, Path: base + "/{id}", Summary: "Delete a draft estimate",
		Description:   "Only drafts that were never sent can be deleted; archive anything else. The number is not reused.",
		DefaultStatus: http.StatusNoContent, Tags: tags,
	}, func(ctx context.Context, in *workIDInput) (*struct{}, error) {
		id, err := parseWorkID(in.ID, "estimate")
		if err != nil {
			return nil, err
		}
		if err := svc.DeleteEstimate(ctx, id); err != nil {
			return nil, workErr(err)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "convertEstimate", Method: http.MethodPost, Path: base + "/{id}/convert", Summary: "Convert an estimate to an invoice",
		Description: "Creates an invoice draft from an accepted estimate and links the two. Deleting that draft lets it convert again.",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *workIDInput) (*EstimateConvertOutput, error) {
		id, err := parseWorkID(in.ID, "estimate")
		if err != nil {
			return nil, err
		}
		res, err := svc.ConvertEstimate(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		return &EstimateConvertOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "previewEstimate", Method: http.MethodGet, Path: base + "/{id}/preview", Summary: "Render an estimate as SVG pages", Tags: tags,
	}, func(ctx context.Context, in *workIDInput) (*EstimatePreviewOutput, error) {
		id, err := parseWorkID(in.ID, "estimate")
		if err != nil {
			return nil, err
		}
		res, err := svc.EstimatePreview(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		out := &EstimatePreviewOutput{}
		out.Body.Pages = make([]string, len(res.Pages))
		for i, p := range res.Pages {
			out.Body.Pages[i] = string(p)
		}
		out.Body.PageSize = res.PageSize
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "estimatePDF", Method: http.MethodGet, Path: base + "/{id}/pdf", Summary: "Download an estimate as a PDF", Tags: tags,
		Responses: map[string]*huma.Response{
			"200": {Description: "PDF document", Content: map[string]*huma.MediaType{"application/pdf": {}}},
		},
	}, func(ctx context.Context, in *struct {
		ID       string `path:"id" format:"uuid"`
		Download bool   `query:"download" doc:"Send as an attachment instead of inline"`
	}) (*PDFOutput, error) {
		id, err := parseWorkID(in.ID, "estimate")
		if err != nil {
			return nil, err
		}
		name, data, err := svc.EstimatePDF(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		disp := "inline"
		if in.Download {
			disp = "attachment"
		}
		return &PDFOutput{ContentType: "application/pdf", ContentDisposition: disp + `; filename="` + name + `"`, Body: data}, nil
	})
}
