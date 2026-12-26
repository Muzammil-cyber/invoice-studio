package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"invoice-studio/api/internal/finance"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/work"
)

// BankImportForm is a statement upload. Mapping is a JSON-encoded finance.BankImportMapping.
type BankImportForm struct {
	File        huma.FormFile `form:"file" contentType:"text/csv,application/octet-stream" required:"true" doc:"CSV statement, at most 5 MB and 20,000 rows"`
	Mapping     string        `form:"mapping" required:"false" doc:"JSON column mapping, e.g. {\"date\":0,\"description\":1,\"amount\":2,\"dateFormat\":\"DD/MM/YYYY\"}. Preview uses the saved or suggested mapping when empty; import requires it."`
	SaveMapping string        `form:"saveMapping" required:"false" doc:"\"false\" to not remember the mapping for this account (import only)"`
}

type bankImportInput struct {
	ID      string `path:"id"`
	RawBody huma.MultipartFormFiles[BankImportForm]
}

// BankImportHistory is an account's saved mapping and recent imports.
type BankImportHistory struct {
	Mapping *finance.BankImportMapping `json:"mapping,omitempty" doc:"The mapping saved for this account"`
	Imports []finance.BankImportRecord `json:"imports" doc:"Newest first, at most 20"`
}

func readBankImport(in *bankImportInput) (finance.BankImportInput, error) {
	var out finance.BankImportInput
	form := in.RawBody.Data()
	if form == nil || !form.File.IsSet || form.File.File == nil {
		return out, huma.Error422UnprocessableEntity("Choose a CSV statement to upload.",
			&huma.ErrorDetail{Location: "body.file", Message: "Choose a CSV statement to upload."})
	}
	defer func() { _ = form.File.Close() }()
	if form.File.Size > finance.MaxStatementBytes {
		return out, huma.Error413RequestEntityTooLarge("The file is larger than 5 MB. Export a shorter period from your bank and import it in parts.")
	}
	data, err := io.ReadAll(io.LimitReader(form.File, finance.MaxStatementBytes+1))
	if err != nil {
		return out, huma.Error400BadRequest("The file couldn't be read. Upload it again.")
	}
	if len(data) > finance.MaxStatementBytes {
		return out, huma.Error413RequestEntityTooLarge("The file is larger than 5 MB. Export a shorter period from your bank and import it in parts.")
	}
	out.Data = data
	out.Filename = form.File.Filename
	out.SaveMapping = strings.TrimSpace(form.SaveMapping) != "false"
	raw := strings.TrimSpace(form.Mapping)
	if raw == "" {
		raw = mappingFromFilePart(in.RawBody.Form)
	}
	if raw != "" {
		var m finance.BankImportMapping
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&m); err != nil {
			return out, huma.Error422UnprocessableEntity("The column mapping is not valid JSON.",
				&huma.ErrorDetail{Location: "body.mapping", Message: err.Error()})
		}
		out.Mapping = &m
	}
	return out, nil
}

// registerBankImport registers: bank-statement import, reconciliation, the
// account transactions CSV and expense ↔ transaction links.
func registerBankImport(api huma.API, d Deps) {
	svc := financeService(d)
	expenses := work.New(d.DB, d.Storage, d.Renderer, invoicing.New(d.DB, d.Storage, d.Renderer))
	tags := []string{"Bank statements"}
	reconTags := []string{"Reconciliation"}

	importOp := func(id, path, summary, desc string) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: http.MethodPost, Path: path, Summary: summary, Description: desc, Tags: tags,
			MaxBodyBytes: finance.MaxStatementBytes + 64<<10,
			Errors:       []int{http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity, http.StatusNotFound},
		}
	}
	huma.Register(api, importOp("previewBankImport", "/api/v1/accounts/{id}/statement-import/preview",
		"Check a CSV bank statement before importing",
		"Reads the file, suggests which column holds each field (or uses the given or saved mapping), and checks every row, including duplicates of transactions already on the account. Nothing is saved."),
		func(ctx context.Context, in *bankImportInput) (*struct{ Body finance.BankImportPreview }, error) {
			id, err := parsePathID(in.ID, "Account not found.")
			if err != nil {
				return nil, err
			}
			bi, err := readBankImport(in)
			if err != nil {
				return nil, err
			}
			p, err := svc.PreviewBankImport(ctx, id, bi)
			if err != nil {
				return nil, financeError(err)
			}
			return &struct{ Body finance.BankImportPreview }{p}, nil
		})
	huma.Register(api, importOp("commitBankImport", "/api/v1/accounts/{id}/statement-import/commit",
		"Import a CSV bank statement",
		"Checks the file again with the chosen mapping and adds every row that is not a duplicate or invalid as a transaction (source import, with the raw row kept), in one transaction. The mapping is remembered for the account."),
		func(ctx context.Context, in *bankImportInput) (*struct{ Body finance.BankImportResult }, error) {
			id, err := parsePathID(in.ID, "Account not found.")
			if err != nil {
				return nil, err
			}
			bi, err := readBankImport(in)
			if err != nil {
				return nil, err
			}
			res, err := svc.CommitBankImport(ctx, id, bi)
			if err != nil {
				return nil, financeError(err)
			}
			return &struct{ Body finance.BankImportResult }{res}, nil
		})
	huma.Register(api, huma.Operation{
		OperationID: "listBankImports", Method: http.MethodGet, Path: "/api/v1/accounts/{id}/statement-imports",
		Summary: "Saved column mapping and recent statement imports", Tags: tags,
	}, func(ctx context.Context, in *financeIDInput) (*struct{ Body BankImportHistory }, error) {
		id, err := parsePathID(in.ID, "Account not found.")
		if err != nil {
			return nil, err
		}
		list, err := svc.ListBankImports(ctx, id)
		if err != nil {
			return nil, financeError(err)
		}
		m, err := svc.BankImportMappingFor(ctx, id)
		if err != nil {
			return nil, err
		}
		return &struct{ Body BankImportHistory }{BankImportHistory{Mapping: m, Imports: list}}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "exportBankImportTransactions", Method: http.MethodGet, Path: "/api/v1/accounts/{id}/export",
		Summary:     "Download an account's transactions as CSV",
		Description: "Oldest first. Cells are safe to open in a spreadsheet (formulas are neutralised).",
		Tags:        tags,
		Responses: map[string]*huma.Response{
			"200": {Description: "CSV file", Content: map[string]*huma.MediaType{"text/csv": {}}},
		},
	}, func(ctx context.Context, in *struct {
		ID            string `path:"id"`
		From          string `query:"from" doc:"YYYY-MM-DD"`
		To            string `query:"to" doc:"YYYY-MM-DD"`
		IncludeVoided bool   `query:"includeVoided"`
	}) (*ReportCSVOutput, error) {
		id, err := parsePathID(in.ID, "Account not found.")
		if err != nil {
			return nil, err
		}
		name, data, err := svc.ExportTransactionsCSV(ctx, id, finance.ExportFilter{From: in.From, To: in.To, IncludeVoided: in.IncludeVoided})
		if err != nil {
			return nil, financeError(err)
		}
		return csvOutput(name, data), nil
	})

	// ── Reconciliation ──
	huma.Register(api, huma.Operation{
		OperationID: "getReconOverview", Method: http.MethodGet, Path: "/api/v1/accounts/{id}/reconciliation",
		Summary: "Reconcile an account with its bank statement",
		Description: "Transactions not reconciled yet, with suggested matches for imported statement rows (same amount within the tolerance, or the amount after fees; within 5 days; reference), " +
			"and the statement balance vs the book balance on a date. Suggestions are never applied without confirmation.",
		Tags: reconTags,
	}, func(ctx context.Context, in *struct {
		ID               string `path:"id"`
		AsOf             string `query:"asOf" doc:"YYYY-MM-DD; default today"`
		StatementBalance string `query:"statementBalance" doc:"The bank's balance on asOf; default the last imported row's balance"`
		Tolerance        string `query:"tolerance" doc:"Largest difference allowed in suggestions, in the account's currency; default 0 (exact)"`
	}) (*struct{ Body finance.ReconOverview }, error) {
		id, err := parsePathID(in.ID, "Account not found.")
		if err != nil {
			return nil, err
		}
		r, err := svc.Reconciliation(ctx, id, finance.ReconFilter{AsOf: in.AsOf, StatementBalance: in.StatementBalance, Tolerance: in.Tolerance})
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.ReconOverview }{r}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "matchReconTransaction", Method: http.MethodPost, Path: "/api/v1/reconciliation/match",
		Summary: "Confirm a match for an imported statement row",
		Description: "With a transaction: the imported copy is voided and points at it, so the money counts once, and the transaction (with its fees when includeFees) is marked reconciled. " +
			"With an expense: the expense is linked to the row and the row is marked reconciled.",
		Tags: reconTags,
	}, func(ctx context.Context, in *struct{ Body finance.ReconMatchInput }) (*struct{ Body finance.FinanceTransaction }, error) {
		t, err := svc.Match(ctx, in.Body)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceTransaction }{t}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "confirmReconTransaction", Method: http.MethodPost, Path: "/api/v1/transactions/{id}/reconcile",
		Summary:     "Mark a transaction reconciled",
		Description: "For an imported row with nothing in the books, or a transaction you recorded that is on the statement.",
		Tags:        reconTags,
	}, func(ctx context.Context, in *financeIDInput) (*struct{ Body finance.FinanceTransaction }, error) {
		id, err := parsePathID(in.ID, "Transaction not found.")
		if err != nil {
			return nil, err
		}
		t, err := svc.Reconcile(ctx, id)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceTransaction }{t}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "undoReconTransaction", Method: http.MethodPost, Path: "/api/v1/transactions/{id}/unreconcile",
		Summary:     "Undo a reconciliation",
		Description: "For a matched pair (pass either side) the imported row is restored and the record is no longer reconciled.",
		Tags:        reconTags,
	}, func(ctx context.Context, in *financeIDInput) (*struct{ Body finance.FinanceTransaction }, error) {
		id, err := parsePathID(in.ID, "Transaction not found.")
		if err != nil {
			return nil, err
		}
		t, err := svc.Unreconcile(ctx, id)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceTransaction }{t}, nil
	})

	// ── Expense ↔ transaction links ──
	expenseTags := []string{"Expenses"}
	huma.Register(api, huma.Operation{
		OperationID: "linkReconExpense", Method: http.MethodPut, Path: "/api/v1/expenses/{id}/transaction",
		Summary: "Link an expense to the transaction that paid it", Tags: expenseTags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body work.ExpenseLinkInput
	}) (*ExpenseOutput, error) {
		id, err := parseWorkID(in.ID, "expense")
		if err != nil {
			return nil, err
		}
		e, err := expenses.LinkExpenseTransaction(ctx, id, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseOutput{Body: e}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "unlinkReconExpense", Method: http.MethodDelete, Path: "/api/v1/expenses/{id}/transaction",
		Summary: "Unlink an expense from the transaction that paid it", Tags: expenseTags,
	}, func(ctx context.Context, in *workIDInput) (*ExpenseOutput, error) {
		id, err := parseWorkID(in.ID, "expense")
		if err != nil {
			return nil, err
		}
		e, err := expenses.UnlinkExpenseTransaction(ctx, id)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseOutput{Body: e}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "createReconExpense", Method: http.MethodPost, Path: "/api/v1/transactions/{id}/expense",
		Summary:     "Make an expense from money that left an account",
		Description: "The expense takes the transaction's date, amount and currency and is linked to it. An imported statement row used this way is reconciled.",
		Tags:        expenseTags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" format:"uuid"`
		Body work.ExpenseFromTransactionInput
	}) (*ExpenseOutput, error) {
		id, err := parseWorkID(in.ID, "transaction")
		if err != nil {
			return nil, err
		}
		e, err := expenses.CreateExpenseFromTransaction(ctx, id, in.Body)
		if err != nil {
			return nil, workErr(err)
		}
		return &ExpenseOutput{Body: e}, nil
	})
}
