package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/google/uuid"

	"invoice-studio/api/internal/clients"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/export"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/payments"
	"invoice-studio/api/internal/work"
)

// ExportRun is one full data export.
type ExportRun struct {
	ID         uuid.UUID  `json:"id"`
	Status     string     `json:"status" enum:"queued,running,succeeded,failed,missing" doc:"missing: the file is no longer on the server"`
	Filename   *string    `json:"filename,omitempty"`
	SizeBytes  *int64     `json:"sizeBytes,omitempty"`
	TableCount *int32     `json:"tableCount,omitempty"`
	RowCount   *int64     `json:"rowCount,omitempty"`
	FileCount  *int32     `json:"fileCount,omitempty" doc:"Stored files in the archive"`
	Error      *string    `json:"error,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type ExportListBody struct {
	Retention int         `json:"retention" doc:"Finished exports kept on the server; older ones are deleted"`
	Items     []ExportRun `json:"items"`
}

type ExportListOutput struct{ Body ExportListBody }

type ExportRunOutput struct{ Body ExportRun }

type ExportIDInput struct {
	ID uuid.UUID `path:"id" format:"uuid"`
}

func toExportRun(r dbq.DataExport) ExportRun {
	return ExportRun{
		ID: r.ID, Status: r.Status, Filename: r.Filename, SizeBytes: r.SizeBytes, TableCount: r.TableCount,
		RowCount: r.RowCount, FileCount: r.FileCount, Error: r.Error, CreatedAt: r.CreatedAt,
		StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}
}

func noCache(hctx huma.Context) {
	hctx.SetHeader("Cache-Control", "no-store")
	hctx.SetHeader("Pragma", "no-cache")
	// The server's write timeout would cut a large download short.
	if gc := humagin.Unwrap(hctx); gc != nil {
		_ = http.NewResponseController(gc.Writer).SetWriteDeadline(time.Time{})
	}
}

// registerExports registers: the full data export (Settings → Export) and the
// CSV downloads of the invoice, client, payment, expense and time lists.
func registerExports(api huma.API, d Deps) {
	tags := []string{"Export"}
	base := "/api/v1/exports"

	huma.Register(api, huma.Operation{
		OperationID: "listExports", Method: http.MethodGet, Path: base, Summary: "List data exports",
		Description: "Recent full exports, newest first.", Tags: tags,
	}, func(ctx context.Context, _ *struct{}) (*ExportListOutput, error) {
		out := &ExportListOutput{}
		out.Body.Items = []ExportRun{}
		out.Body.Retention = export.DefaultRetention
		if d.Exports == nil {
			return out, nil
		}
		rows, err := d.Exports.List(ctx, 50)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, toExportRun(r))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createExport", Method: http.MethodPost, Path: base, Summary: "Export all data",
		Description: "Queues a full export: every table as JSON and CSV, every stored file, a README.md and a manifest.json, in one ZIP. " +
			"It runs in the background: poll the list for the result. Secrets (password hash, sessions, keys) are never included.",
		Tags: tags, DefaultStatus: http.StatusAccepted, Errors: []int{http.StatusConflict},
	}, func(ctx context.Context, _ *struct{}) (*ExportRunOutput, error) {
		if d.Exports == nil {
			return nil, huma.Error503ServiceUnavailable("Exports are not available on this server.")
		}
		row, err := d.Exports.Request(ctx)
		if errors.Is(err, export.ErrBusy) {
			return nil, huma.Error409Conflict("An export is already in progress. Wait for it to finish, then try again.")
		}
		if err != nil {
			return nil, err
		}
		return &ExportRunOutput{Body: toExportRun(row)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "downloadExport", Method: http.MethodGet, Path: base + "/{id}/download", Summary: "Download a data export",
		Description: "The ZIP archive. It contains all business data, so keep it somewhere safe.", Tags: tags,
		Responses: map[string]*huma.Response{
			"200": {Description: "The archive", Content: map[string]*huma.MediaType{"application/zip": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}},
		},
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *ExportIDInput) (*huma.StreamResponse, error) {
		if d.Exports == nil {
			return nil, huma.Error404NotFound("Export not found.")
		}
		row, path, err := d.Exports.File(ctx, in.ID)
		if err != nil {
			return nil, huma.Error404NotFound("This export's file is not available. It may have been replaced by a newer export.")
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, huma.Error404NotFound("This export's file is not available.")
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		exportAudit(ctx, d.Queries, "export.downloaded", &row.ID, map[string]any{"filename": *row.Filename})
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			defer func() { _ = f.Close() }()
			hctx.SetHeader("Content-Type", "application/zip")
			hctx.SetHeader("Content-Disposition", `attachment; filename="`+*row.Filename+`"`)
			hctx.SetHeader("Content-Length", strconv.FormatInt(info.Size(), 10))
			noCache(hctx)
			hctx.SetStatus(http.StatusOK)
			_, _ = io.Copy(hctx.BodyWriter(), f)
		}}, nil
	})

	registerListExports(api, d, tags, base)
}

func exportAudit(ctx context.Context, q *dbq.Queries, action string, id *uuid.UUID, data map[string]any) {
	raw, _ := json.Marshal(data)
	_ = q.ExportInsertAudit(ctx, dbq.ExportInsertAuditParams{Action: action, EntityType: "data_export", EntityID: id, Data: raw})
}

// csvOperation describes a list CSV download.
func csvOperation(op, path, summary, desc string, tags []string) huma.Operation {
	return huma.Operation{
		OperationID: op, Method: http.MethodGet, Path: path, Summary: summary,
		Description: desc + " Takes the same filters as the list (paging is ignored: every matching row is included). " +
			"UTF-8 with a header row; dates are YYYY-MM-DD and amounts decimal strings. Text cells starting with = + - @ are prefixed with ' so spreadsheets don't run them.",
		Tags: tags,
		Responses: map[string]*huma.Response{
			"200": {Description: "CSV", Content: map[string]*huma.MediaType{"text/csv": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}},
		},
		Errors: []int{http.StatusUnprocessableEntity},
	}
}

// pager returns rows page by page; it returns nil rows when done.
type pager func(ctx context.Context) ([][]string, error)

// streamCSV fetches the first page now (so a bad filter is a proper error) and
// streams the rest as the response is written.
func streamCSV(ctx context.Context, q *dbq.Queries, name string, cols []export.CSVColumn, next pager) (*huma.StreamResponse, error) {
	first, err := next(ctx)
	if err != nil {
		return nil, err
	}
	exportAudit(ctx, q, "export.csv_downloaded", nil, map[string]any{"list": name})
	filename := name + "-" + time.Now().Format("2006-01-02") + ".csv"
	return &huma.StreamResponse{Body: func(hctx huma.Context) {
		hctx.SetHeader("Content-Type", "text/csv; charset=utf-8")
		hctx.SetHeader("Content-Disposition", `attachment; filename="`+filename+`"`)
		noCache(hctx)
		hctx.SetStatus(http.StatusOK)
		cw, err := export.NewCSVWriter(hctx.BodyWriter(), cols)
		if err != nil {
			return
		}
		page := first
		for len(page) > 0 {
			for _, r := range page {
				if cw.Write(r) != nil {
					return
				}
			}
			if cw.Flush() != nil {
				return
			}
			if page, err = next(hctx.Context()); err != nil {
				return
			}
		}
		_ = cw.Flush()
	}}, nil
}

func strOr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func balances(bs []clients.ClientBalance) string {
	parts := make([]string, 0, len(bs))
	for _, b := range bs {
		parts = append(parts, b.Currency+" "+b.Amount)
	}
	return strings.Join(parts, "; ")
}

func text(name string) export.CSVColumn  { return export.CSVColumn{Name: name, Text: true} }
func plain(name string) export.CSVColumn { return export.CSVColumn{Name: name} }

func registerListExports(api huma.API, d Deps, tags []string, base string) {
	invoices := invoicing.New(d.DB, d.Storage, d.Renderer)
	pays := payments.New(d.DB)
	works := work.New(d.DB, d.Storage, d.Renderer, invoices)

	huma.Register(api, csvOperation("exportInvoicesCsv", base+"/invoices.csv", "Download invoices as CSV",
		"The invoice list as CSV.", tags), func(ctx context.Context, in *struct{ invoicing.InvoiceListFilter }) (*huma.StreamResponse, error) {
		f := in.InvoiceListFilter
		f.Cursor, f.Limit = "", 200
		done := false
		cols := []export.CSVColumn{plain("number"), plain("status"), plain("display_status"), text("client"), text("title"),
			plain("currency"), plain("issue_date"), plain("due_date"), plain("total"), plain("amount_paid"), plain("balance"),
			plain("id"), plain("client_id"), plain("business_profile_id")}
		return streamCSV(ctx, d.Queries, "invoices", cols, func(ctx context.Context) ([][]string, error) {
			if done {
				return nil, nil
			}
			res, err := invoices.List(ctx, f)
			if err != nil {
				return nil, invoiceErr(err)
			}
			out := make([][]string, 0, len(res.Items))
			for _, it := range res.Items {
				out = append(out, []string{strOr(it.Number), it.Status, it.DisplayStatus, it.ClientName, it.Title, it.Currency,
					strOr(it.IssueDate), strOr(it.DueDate), it.Total, it.AmountPaid, it.Balance, it.ID, it.ClientID, it.BusinessProfileID})
			}
			if res.NextCursor == nil {
				done = true
			} else {
				f.Cursor = *res.NextCursor
			}
			return out, nil
		})
	})

	huma.Register(api, csvOperation("exportClientsCsv", base+"/clients.csv", "Download clients as CSV",
		"The client list as CSV, with what each owes and their credit per currency.", tags), func(ctx context.Context, in *struct {
		Q        string `query:"q" maxLength:"200" doc:"Search text"`
		Archived string `query:"archived" enum:"exclude,include,only" default:"exclude"`
	}) (*huma.StreamResponse, error) {
		p := dbq.ListClientsParams{Archived: in.Archived, Lim: 201}
		if p.Archived == "" {
			p.Archived = "exclude"
		}
		if q := strings.TrimSpace(in.Q); q != "" {
			p.Q = "%" + escapeLike(q) + "%"
		}
		done := false
		cols := []export.CSVColumn{text("name"), text("contact_name"), text("email"), text("phone"), text("address"), plain("country"),
			text("tax_id_label"), text("tax_id"), plain("default_currency"), plain("payment_terms"), text("notes"),
			plain("outstanding"), plain("credit"), plain("archived_at"), plain("created_at"), plain("id")}
		return streamCSV(ctx, d.Queries, "clients", cols, func(ctx context.Context) ([][]string, error) {
			if done {
				return nil, nil
			}
			page, err := d.Queries.ListClients(ctx, p)
			if err != nil {
				return nil, err
			}
			if len(page) > 200 {
				page = page[:200]
				last := page[len(page)-1]
				p.HasCursor, p.AfterName, p.AfterID = true, last.SortName, last.Client.ID
			} else {
				done = true
			}
			rows := make([]dbq.Client, len(page))
			for i, r := range page {
				rows[i] = r.Client
			}
			list, err := withBalances(ctx, d.Queries, rows)
			if err != nil {
				return nil, err
			}
			out := make([][]string, 0, len(list))
			for _, c := range list {
				terms, archived := "", ""
				if c.PaymentTerms != nil {
					terms = strconv.Itoa(*c.PaymentTerms)
				}
				if c.ArchivedAt != nil {
					archived = c.ArchivedAt.UTC().Format(time.RFC3339)
				}
				out = append(out, []string{c.Name, c.ContactName, c.Email, c.Phone, c.Address, c.Country, c.TaxIDLabel, c.TaxID,
					c.DefaultCurrency, terms, c.Notes, balances(c.Outstanding), balances(c.Credit), archived,
					c.CreatedAt.UTC().Format(time.RFC3339), c.ID.String()})
			}
			return out, nil
		})
	})

	huma.Register(api, csvOperation("exportPaymentsCsv", base+"/payments.csv", "Download payments as CSV",
		"The payment list as CSV.", tags), func(ctx context.Context, in *PaymentListInput) (*huma.StreamResponse, error) {
		f := payments.ListFilter{Currency: in.Currency, From: in.From, To: in.To, IncludeVoided: in.IncludeVoided, Limit: 200}
		if in.ClientID != "" {
			id, err := uuid.Parse(in.ClientID)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("clientId is not a valid ID", &huma.ErrorDetail{Location: "query.clientId", Message: "not a valid ID"})
			}
			f.ClientID = &id
		}
		done := false
		cols := []export.CSVColumn{plain("received_on"), text("client"), plain("currency"), plain("amount"), plain("allocated"),
			plain("unallocated"), text("method"), text("reference"), text("notes"), plain("status"), text("void_reason"),
			plain("id"), plain("client_id")}
		return streamCSV(ctx, d.Queries, "payments", cols, func(ctx context.Context) ([][]string, error) {
			if done {
				return nil, nil
			}
			page, err := pays.List(ctx, f)
			if err != nil {
				return nil, paymentError(err)
			}
			out := make([][]string, 0, len(page.Items))
			for _, p := range page.Items {
				out = append(out, []string{p.ReceivedOn, p.ClientName, p.Currency, p.Amount, p.Allocated, p.Unallocated, p.Method,
					p.Reference, p.Notes, p.Status, p.VoidReason, p.ID.String(), p.ClientID.String()})
			}
			if page.NextCursor == "" {
				done = true
			} else {
				f.Cursor = page.NextCursor
			}
			return out, nil
		})
	})

	huma.Register(api, csvOperation("exportExpensesCsv", base+"/expenses.csv", "Download expenses as CSV",
		"The expense list as CSV.", tags), func(ctx context.Context, in *struct{ work.ExpenseListFilter }) (*huma.StreamResponse, error) {
		f := in.ExpenseListFilter
		f.Cursor, f.Limit = "", 200
		done := false
		cols := []export.CSVColumn{plain("date"), text("vendor"), text("description"), text("category"), plain("currency"),
			plain("amount"), text("client"), text("project"), plain("billable"), plain("billed"), plain("invoice_number"), plain("id")}
		return streamCSV(ctx, d.Queries, "expenses", cols, func(ctx context.Context) ([][]string, error) {
			if done {
				return nil, nil
			}
			res, err := works.ListExpenses(ctx, f)
			if err != nil {
				return nil, workErr(err)
			}
			out := make([][]string, 0, len(res.Items))
			for _, e := range res.Items {
				out = append(out, []string{e.Date, e.Vendor, e.Description, e.Category, e.Currency, e.Amount, strOr(e.ClientName),
					strOr(e.ProjectName), strconv.FormatBool(e.Billable), strconv.FormatBool(e.Billed), strOr(e.InvoiceNumber), e.ID})
			}
			if res.NextCursor == nil {
				done = true
			} else {
				f.Cursor = *res.NextCursor
			}
			return out, nil
		})
	})

	huma.Register(api, csvOperation("exportWorkLogsCsv", base+"/time.csv", "Download time entries as CSV",
		"The time (work log) list as CSV.", tags), func(ctx context.Context, in *struct{ work.WorkLogListFilter }) (*huma.StreamResponse, error) {
		f := in.WorkLogListFilter
		f.Cursor, f.Limit = "", 200
		done := false
		cols := []export.CSVColumn{plain("date"), text("project"), text("client"), text("description"), plain("quantity"), text("unit"),
			plain("rate"), plain("currency"), plain("amount"), plain("billable"), plain("billed"), plain("invoice_number"), plain("id")}
		return streamCSV(ctx, d.Queries, "time", cols, func(ctx context.Context) ([][]string, error) {
			if done {
				return nil, nil
			}
			res, err := works.ListWorkLogs(ctx, f)
			if err != nil {
				return nil, workErr(err)
			}
			out := make([][]string, 0, len(res.Items))
			for _, w := range res.Items {
				out = append(out, []string{w.Date, w.ProjectName, w.ClientName, w.Description, w.Quantity, w.Unit, w.Rate, w.Currency,
					w.Amount, strconv.FormatBool(w.Billable), strconv.FormatBool(w.Billed), strOr(w.InvoiceNumber), w.ID})
			}
			if res.NextCursor == nil {
				done = true
			} else {
				f.Cursor = *res.NextCursor
			}
			return out, nil
		})
	})
}
