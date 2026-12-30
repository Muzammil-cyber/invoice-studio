package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"invoice-studio/api/internal/clients"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/database"
)

// Client is a client with what they owe and the credit they hold, per currency.
type Client struct {
	ID              uuid.UUID               `json:"id"`
	Name            string                  `json:"name"`
	ContactName     string                  `json:"contactName"`
	Email           string                  `json:"email"`
	Phone           string                  `json:"phone"`
	Address         string                  `json:"address"`
	Country         string                  `json:"country" doc:"ISO 3166-1 alpha-2 code, or empty"`
	TaxIDLabel      string                  `json:"taxIdLabel"`
	TaxID           string                  `json:"taxId"`
	DefaultCurrency string                  `json:"defaultCurrency" doc:"ISO 4217 code, or empty to use the business profile's"`
	PaymentTerms    *int                    `json:"paymentTerms" nullable:"true" doc:"Days until due; null to use the business profile's"`
	Notes           string                  `json:"notes" doc:"Private notes, never printed"`
	ArchivedAt      *time.Time              `json:"archivedAt" nullable:"true"`
	CreatedAt       time.Time               `json:"createdAt"`
	UpdatedAt       time.Time               `json:"updatedAt"`
	Outstanding     []clients.ClientBalance `json:"outstanding" doc:"Still owed on issued invoices, per currency"`
	Credit          []clients.ClientBalance `json:"credit" doc:"Payments not yet applied to invoices, per currency"`
}

// ClientInvoiceCounts counts a client's invoices by status.
type ClientInvoiceCounts struct {
	Draft  int `json:"draft"`
	Issued int `json:"issued"`
	Void   int `json:"void"`
}

// ClientDetail is a client with invoice counts.
type ClientDetail struct {
	Client
	ClientInvoiceCounts ClientInvoiceCounts `json:"invoiceCounts"`
	CanDelete           bool                `json:"canDelete" doc:"False once the client has invoices, payments, estimates, expenses or logged time; archive instead"`
}

type ClientListOutput struct {
	Body struct {
		Items      []Client `json:"items"`
		NextCursor string   `json:"nextCursor,omitempty" doc:"Pass as cursor to get the next page; absent on the last page"`
	}
}

type ClientOutput struct {
	Body ClientDetail
}

type createClientInput struct {
	Body clients.ClientFields
}

type clientIDInput struct {
	ID uuid.UUID `path:"id"`
}

// ClientImportForm is the CSV upload. Mapping is a JSON-encoded clients.ClientImportMapping.
type ClientImportForm struct {
	File    huma.FormFile `form:"file" contentType:"text/csv,application/octet-stream" required:"true" doc:"CSV file, at most 2 MB and 5000 rows"`
	Mapping string        `form:"mapping" required:"false" doc:"JSON object mapping fields to 0-based column numbers, e.g. {\"name\":0,\"email\":2}. Preview uses the suggested mapping when empty; commit requires it."`
}

type ClientImportInput struct {
	RawBody huma.MultipartFormFiles[ClientImportForm]
}

type ClientImportPreviewOutput struct {
	Body struct {
		Headers          []string                    `json:"headers"`
		Delimiter        string                      `json:"delimiter" doc:"\",\", \";\" or \"tab\""`
		SuggestedMapping clients.ClientImportMapping `json:"suggestedMapping"`
		Mapping          clients.ClientImportMapping `json:"mapping" doc:"The mapping the dry run used"`
		SampleRows       [][]string                  `json:"sampleRows" doc:"The first rows as they are in the file"`
		Summary          clients.ClientImportSummary `json:"summary" doc:"Only total is set while the mapping has problems"`
		Rows             []clients.ClientImportRow   `json:"rows" doc:"The first rows, and every row that won't be imported"`
		MappingErrors    []clients.ClientFieldError  `json:"mappingErrors"`
		Truncated        bool                        `json:"truncated" doc:"True when some rows with problems are left out of rows"`
	}
}

type ClientImportCommitOutput struct {
	Body struct {
		Imported   int                       `json:"imported"`
		Duplicates int                       `json:"duplicates"`
		Invalid    int                       `json:"invalid"`
		Skipped    []clients.ClientImportRow `json:"skipped" doc:"Rows that were not imported, and why"`
		Truncated  bool                      `json:"truncated"`
	}
}

const (
	defaultClientPage = 50
	maxClientPage     = 200
	sampleRows        = 5
	previewOKRows     = 10
	maxReportedRows   = 500
)

// registerClients registers: Clients.
func registerClients(api huma.API, d Deps) {
	tags := []string{"Clients"}

	huma.Register(api, huma.Operation{
		OperationID: "listClients",
		Method:      http.MethodGet,
		Path:        "/api/v1/clients",
		Summary:     "List clients",
		Description: "Sorted by name. Search matches name, contact name and email.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		Q        string `query:"q" maxLength:"200" doc:"Search text"`
		Archived string `query:"archived" enum:"exclude,include,only" default:"exclude" doc:"Whether to list archived clients"`
		Cursor   string `query:"cursor" doc:"nextCursor from the previous page"`
		Limit    int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
	}) (*ClientListOutput, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = defaultClientPage
		}
		limit = min(limit, maxClientPage)
		p := dbq.ListClientsParams{Archived: in.Archived, Lim: int32(limit + 1)} //nolint:gosec // at most 201
		if p.Archived == "" {
			p.Archived = "exclude"
		}
		if q := strings.TrimSpace(in.Q); q != "" {
			p.Q = "%" + escapeLike(q) + "%"
		}
		if in.Cursor != "" {
			name, id, err := decodeCursor(in.Cursor)
			if err != nil {
				return nil, huma.Error400BadRequest("The page cursor is not valid. Reload the list and try again.")
			}
			p.HasCursor, p.AfterName, p.AfterID = true, name, id
		}
		page, err := d.Queries.ListClients(ctx, p)
		if err != nil {
			return nil, err
		}
		out := &ClientListOutput{}
		if len(page) > limit {
			page = page[:limit]
			last := page[len(page)-1]
			out.Body.NextCursor = encodeCursor(last.SortName, last.Client.ID)
		}
		rows := make([]dbq.Client, len(page))
		for i, r := range page {
			rows[i] = r.Client
		}
		out.Body.Items, err = withBalances(ctx, d.Queries, rows)
		if err != nil {
			return nil, err
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getClient",
		Method:      http.MethodGet,
		Path:        "/api/v1/clients/{id}",
		Summary:     "Get a client",
		Tags:        tags,
	}, func(ctx context.Context, in *clientIDInput) (*ClientOutput, error) {
		c, err := d.Queries.GetClient(ctx, in.ID)
		if err != nil {
			return nil, clientErr(err)
		}
		return clientDetail(ctx, d.Queries, c)
	})

	huma.Register(api, huma.Operation{
		OperationID: "createClient",
		Method:      http.MethodPost,
		Path:        "/api/v1/clients",
		Summary:     "Add a client",
		Tags:        tags,
	}, func(ctx context.Context, in *createClientInput) (*ClientOutput, error) {
		body, err := validClient(in.Body)
		if err != nil {
			return nil, err
		}
		c, err := d.Queries.CreateClient(ctx, clients.CreateParams(body))
		if err != nil {
			return nil, err
		}
		return clientDetail(ctx, d.Queries, c)
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateClient",
		Method:      http.MethodPut,
		Path:        "/api/v1/clients/{id}",
		Summary:     "Update a client",
		Description: "Replaces every field. Invoices already issued keep the details they were issued with.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID   uuid.UUID `path:"id"`
		Body clients.ClientFields
	}) (*ClientOutput, error) {
		body, err := validClient(in.Body)
		if err != nil {
			return nil, err
		}
		c, err := d.Queries.UpdateClient(ctx, clients.UpdateParams(in.ID, body))
		if err != nil {
			return nil, clientErr(err)
		}
		return clientDetail(ctx, d.Queries, c)
	})

	huma.Register(api, huma.Operation{
		OperationID: "archiveClient",
		Method:      http.MethodPost,
		Path:        "/api/v1/clients/{id}/archive",
		Summary:     "Archive a client",
		Description: "Hides the client from lists and pickers. Their invoices and payments are kept.",
		Tags:        tags,
	}, func(ctx context.Context, in *clientIDInput) (*ClientOutput, error) {
		c, err := d.Queries.ArchiveClient(ctx, in.ID)
		if err != nil {
			return nil, clientErr(err)
		}
		return clientDetail(ctx, d.Queries, c)
	})

	huma.Register(api, huma.Operation{
		OperationID: "unarchiveClient",
		Method:      http.MethodPost,
		Path:        "/api/v1/clients/{id}/unarchive",
		Summary:     "Restore an archived client",
		Tags:        tags,
	}, func(ctx context.Context, in *clientIDInput) (*ClientOutput, error) {
		c, err := d.Queries.UnarchiveClient(ctx, in.ID)
		if err != nil {
			return nil, clientErr(err)
		}
		return clientDetail(ctx, d.Queries, c)
	})

	huma.Register(api, huma.Operation{
		OperationID:   "deleteClient",
		Method:        http.MethodDelete,
		Path:          "/api/v1/clients/{id}",
		Summary:       "Delete a client",
		Description:   "Only for clients without invoices, payments, estimates, expenses or logged time; archive the others. Their projects, contracts and billing schedules are removed too.",
		Tags:          tags,
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *clientIDInput) (*struct{}, error) {
		err := database.InTx(ctx, d.DB, func(tx pgx.Tx) error {
			q := d.Queries.WithTx(tx)
			if _, err := q.GetClient(ctx, in.ID); err != nil {
				return clientErr(err)
			}
			has, err := q.ClientHasRecords(ctx, in.ID)
			if err != nil {
				return err
			}
			if has != nil && *has {
				return errClientInUse()
			}
			// No records, so only setup is left: it goes with the client.
			for _, step := range []func(context.Context, uuid.UUID) error{
				q.ClientDeleteRuns, q.ClientDeleteSchedules, q.ClientDeleteContractFiles, q.ClientDeleteContracts, q.ClientDeleteProjects,
			} {
				if err := step(ctx, in.ID); err != nil {
					return err
				}
			}
			_, err = q.DeleteClient(ctx, in.ID)
			return err
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation: a record was added meanwhile
			return nil, errClientInUse()
		}
		if err != nil {
			return nil, err
		}
		return nil, nil
	})

	importOp := func(id, path, summary, desc string) huma.Operation {
		return huma.Operation{
			OperationID:  id,
			Method:       http.MethodPost,
			Path:         path,
			Summary:      summary,
			Description:  desc,
			Tags:         tags,
			MaxBodyBytes: clients.MaxImportBytes + 64<<10, // the file plus form overhead
		}
	}

	huma.Register(api, importOp("previewClientImport", "/api/v1/clients/import/preview",
		"Check a CSV file of clients before importing",
		"Reads the file, suggests which column holds each field and validates every row (a dry run). Nothing is saved."),
		func(ctx context.Context, in *ClientImportInput) (*ClientImportPreviewOutput, error) {
			t, m, mapped, err := readImport(in, false)
			if err != nil {
				return nil, err
			}
			out := &ClientImportPreviewOutput{}
			b := &out.Body
			b.Headers = t.Headers
			b.Delimiter = clients.DelimiterName(t.Delimiter)
			b.SuggestedMapping = clients.SuggestMapping(t.Headers)
			b.Mapping = b.SuggestedMapping
			if mapped {
				b.Mapping = m
			}
			b.SampleRows = t.Rows[:min(sampleRows, len(t.Rows))]
			b.Rows = []clients.ClientImportRow{}
			b.Summary.Total = len(t.Rows)
			b.MappingErrors = clients.ValidateMapping(b.Mapping, len(t.Headers))
			if len(b.MappingErrors) > 0 {
				return out, nil
			}
			b.MappingErrors = []clients.ClientFieldError{}
			existing, err := existingKeys(ctx, d.Queries)
			if err != nil {
				return nil, err
			}
			rows := clients.MapRows(t, b.Mapping, existing)
			b.Summary = clients.Summarize(rows)
			for i, r := range rows {
				if i < previewOKRows || r.Status != clients.RowOK {
					if len(b.Rows) >= maxReportedRows {
						b.Truncated = true
						break
					}
					b.Rows = append(b.Rows, r)
				}
			}
			return out, nil
		})

	huma.Register(api, importOp("commitClientImport", "/api/v1/clients/import/commit",
		"Import clients from a CSV file",
		"Validates the file again with the chosen mapping and adds every valid row in one transaction. "+
			"Rows with problems, and rows with the same name and email as an existing client or an earlier row, are skipped and reported."),
		func(ctx context.Context, in *ClientImportInput) (*ClientImportCommitOutput, error) {
			t, m, _, err := readImport(in, true)
			if err != nil {
				return nil, err
			}
			if errs := clients.ValidateMapping(m, len(t.Headers)); len(errs) > 0 {
				return nil, fieldErrors("The column mapping has problems.", "body.mapping.", errs)
			}
			out := &ClientImportCommitOutput{}
			b := &out.Body
			b.Skipped = []clients.ClientImportRow{}
			err = database.InTx(ctx, d.DB, func(tx pgx.Tx) error {
				q := d.Queries.WithTx(tx)
				// One import at a time, so two uploads can't both add the same client.
				if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('clients.import'))"); err != nil {
					return err
				}
				existing, err := existingKeys(ctx, q)
				if err != nil {
					return err
				}
				for _, r := range clients.MapRows(t, m, existing) {
					switch r.Status {
					case clients.RowOK:
						if _, err := q.CreateClient(ctx, clients.CreateParams(r.Client)); err != nil {
							return err
						}
						b.Imported++
						continue
					case clients.RowDuplicate:
						b.Duplicates++
					default:
						b.Invalid++
					}
					if len(b.Skipped) < maxReportedRows {
						b.Skipped = append(b.Skipped, r)
					} else {
						b.Truncated = true
					}
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			return out, nil
		})
}

// readImport reads and parses the uploaded CSV and the mapping, if any.
func readImport(in *ClientImportInput, requireMapping bool) (*clients.Table, clients.ClientImportMapping, bool, error) {
	var m clients.ClientImportMapping
	form := in.RawBody.Data()
	if form == nil || !form.File.IsSet || form.File.File == nil {
		return nil, m, false, huma.Error422UnprocessableEntity("Choose a CSV file to upload.",
			&huma.ErrorDetail{Location: "body.file", Message: "Choose a CSV file to upload."})
	}
	defer func() { _ = form.File.Close() }()
	if form.File.Size > clients.MaxImportBytes {
		return nil, m, false, huma.Error413RequestEntityTooLarge("The file is larger than 2 MB. Split it into smaller files and import them one at a time.")
	}
	data, err := io.ReadAll(io.LimitReader(form.File, clients.MaxImportBytes+1))
	if err != nil {
		return nil, m, false, huma.Error400BadRequest("The file couldn't be read. Upload it again.")
	}
	t, err := clients.ParseCSV(data)
	if err != nil {
		var ie *clients.ImportError
		if errors.As(err, &ie) {
			return nil, m, false, huma.Error422UnprocessableEntity(ie.Msg, &huma.ErrorDetail{Location: "body.file", Message: ie.Msg})
		}
		return nil, m, false, err
	}
	raw := strings.TrimSpace(form.Mapping)
	if raw == "" {
		// Some clients (including the generated one) send the mapping as a file part.
		raw = mappingFromFilePart(in.RawBody.Form)
	}
	if raw == "" {
		if requireMapping {
			return nil, m, false, huma.Error422UnprocessableEntity("Choose which column holds each field.",
				&huma.ErrorDetail{Location: "body.mapping", Message: "Choose which column holds each field."})
		}
		return t, m, false, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, m, false, huma.Error422UnprocessableEntity("The column mapping is not valid JSON.",
			&huma.ErrorDetail{Location: "body.mapping", Message: err.Error()})
	}
	return t, m, true, nil
}

func mappingFromFilePart(f *multipart.Form) string {
	if f == nil || len(f.File["mapping"]) == 0 {
		return ""
	}
	r, err := f.File["mapping"][0].Open()
	if err != nil {
		return ""
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(io.LimitReader(r, 64<<10))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func existingKeys(ctx context.Context, q *dbq.Queries) (map[string]bool, error) {
	rows, err := q.ClientKeys(ctx)
	if err != nil {
		return nil, err
	}
	keys := make(map[string]bool, len(rows))
	for _, r := range rows {
		keys[clients.Key(r.Name, r.Email)] = true
	}
	return keys, nil
}

func validClient(in clients.ClientFields) (clients.ClientFields, error) {
	in = in.Normalize()
	if errs := clients.Validate(in); len(errs) > 0 {
		return in, fieldErrors("Check the highlighted fields.", "body.", errs)
	}
	return in, nil
}

func fieldErrors(msg, prefix string, errs []clients.ClientFieldError) error {
	details := make([]error, len(errs))
	for i, e := range errs {
		details[i] = &huma.ErrorDetail{Location: prefix + e.Field, Message: e.Message}
	}
	return huma.Error422UnprocessableEntity(msg, details...)
}

func clientErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("This client doesn't exist. It may have been deleted.")
	}
	return err
}

func errClientInUse() error {
	return huma.Error409Conflict("This client has invoices, payments, estimates, expenses or logged time, so it can't be deleted. Archive the client instead: it disappears from lists and its records are kept.")
}

func toClient(c dbq.Client) Client {
	out := Client{
		ID: c.ID, Name: c.Name, ContactName: c.ContactName, Email: c.Email, Phone: c.Phone,
		Address: c.Address, TaxIDLabel: c.TaxIDLabel, TaxID: c.TaxID, Notes: c.Notes,
		ArchivedAt: c.ArchivedAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		Outstanding: []clients.ClientBalance{}, Credit: []clients.ClientBalance{},
	}
	if c.Country != nil {
		out.Country = strings.TrimSpace(*c.Country)
	}
	if c.DefaultCurrency != nil {
		out.DefaultCurrency = strings.TrimSpace(*c.DefaultCurrency)
	}
	if c.PaymentTerms != nil {
		t := int(*c.PaymentTerms)
		out.PaymentTerms = &t
	}
	return out
}

// withBalances converts rows and adds outstanding and credit totals per currency.
func withBalances(ctx context.Context, q *dbq.Queries, rows []dbq.Client) ([]Client, error) {
	out := make([]Client, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(rows))
	idx := make(map[uuid.UUID]int, len(rows))
	for i, r := range rows {
		out[i] = toClient(r)
		ids[i] = r.ID
		idx[r.ID] = i
	}
	owed, err := q.ClientOutstanding(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, o := range owed {
		c := &out[idx[o.ClientID]]
		c.Outstanding = append(c.Outstanding, clients.NewBalance(o.Currency, o.Amount))
	}
	credit, err := q.ClientCreditByCurrency(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, cr := range credit {
		c := &out[idx[cr.ClientID]]
		c.Credit = append(c.Credit, clients.NewBalance(cr.Currency, cr.Amount))
	}
	for i := range out {
		clients.SortBalances(out[i].Outstanding)
		clients.SortBalances(out[i].Credit)
	}
	return out, nil
}

func clientDetail(ctx context.Context, q *dbq.Queries, c dbq.Client) (*ClientOutput, error) {
	list, err := withBalances(ctx, q, []dbq.Client{c})
	if err != nil {
		return nil, err
	}
	out := &ClientOutput{Body: ClientDetail{Client: list[0]}}
	counts, err := q.ClientInvoiceCounts(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	for _, n := range counts {
		switch n.Status {
		case "draft":
			out.Body.ClientInvoiceCounts.Draft = int(n.Count)
		case "issued":
			out.Body.ClientInvoiceCounts.Issued = int(n.Count)
		case "void":
			out.Body.ClientInvoiceCounts.Void = int(n.Count)
		}
	}
	has, err := q.ClientHasRecords(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	out.Body.CanDelete = has == nil || !*has
	return out, nil
}

// escapeLike escapes LIKE wildcards so search text matches literally.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

type cursor struct {
	Name string    `json:"n"`
	ID   uuid.UUID `json:"i"`
}

func encodeCursor(name string, id uuid.UUID) string {
	b, _ := json.Marshal(cursor{Name: name, ID: id})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (string, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return "", uuid.Nil, err
	}
	var c cursor
	if err := json.Unmarshal(b, &c); err != nil {
		return "", uuid.Nil, err
	}
	if c.ID == uuid.Nil {
		return "", uuid.Nil, errors.New("empty cursor")
	}
	return c.Name, c.ID, nil
}
