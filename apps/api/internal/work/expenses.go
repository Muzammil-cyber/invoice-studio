package work

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/files"
	"invoice-studio/api/internal/money"
)

// ExpenseInput creates or replaces an expense.
type ExpenseInput struct {
	Date        string `json:"date" format:"date"`
	Amount      string `json:"amount" doc:"Decimal string, more than 0" example:"42.00"`
	Currency    string `json:"currency" minLength:"3" maxLength:"3" example:"USD"`
	Category    string `json:"category,omitempty" maxLength:"100" example:"Software"`
	Vendor      string `json:"vendor,omitempty" maxLength:"200" example:"Example Hosting"`
	Description string `json:"description,omitempty" maxLength:"500"`
	ClientID    string `json:"clientId,omitempty" format:"uuid"`
	ProjectID   string `json:"projectId,omitempty" format:"uuid" doc:"The client is taken from the project when left out"`
	Billable    bool   `json:"billable,omitempty" doc:"Can be passed on to the client on an invoice"`
}

// Expense is money spent, optionally for a client or project.
type Expense struct {
	ID            string           `json:"id" format:"uuid"`
	Date          string           `json:"date" format:"date"`
	Amount        string           `json:"amount"`
	Currency      string           `json:"currency"`
	Category      string           `json:"category"`
	Vendor        string           `json:"vendor"`
	Description   string           `json:"description"`
	ClientID      *string          `json:"clientId" nullable:"true" format:"uuid"`
	ClientName    *string          `json:"clientName" nullable:"true"`
	ProjectID     *string          `json:"projectId" nullable:"true" format:"uuid"`
	ProjectName   *string          `json:"projectName" nullable:"true"`
	Billable      bool             `json:"billable"`
	Billed        bool             `json:"billed"`
	BilledAs      *string          `json:"billedAs" nullable:"true" enum:"line,charge"`
	InvoiceID     *string          `json:"invoiceId" nullable:"true" format:"uuid"`
	InvoiceNumber *string          `json:"invoiceNumber" nullable:"true"`
	InvoiceStatus *string          `json:"invoiceStatus" nullable:"true" enum:"draft,issued,void"`
	Receipts      []WorkAttachment `json:"receipts"`
	Transaction   *ExpensePayment  `json:"transaction,omitempty" doc:"The account transaction that paid this expense, when linked"`
	CreatedAt     time.Time        `json:"createdAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
}

// ExpenseListFilter narrows the expense list.
type ExpenseListFilter struct {
	ProjectID string `query:"project" format:"uuid"`
	ClientID  string `query:"client" format:"uuid"`
	InvoiceID string `query:"invoice" format:"uuid"`
	From      string `query:"from" format:"date"`
	To        string `query:"to" format:"date"`
	Category  string `query:"category" maxLength:"100"`
	Billed    string `query:"billed" enum:"billed,unbilled" doc:"unbilled = billable and not on an invoice yet"`
	Search    string `query:"q" maxLength:"100"`
	Cursor    string `query:"cursor"`
	Limit     int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

// ExpenseTotal sums the filtered expenses in one currency.
type ExpenseTotal struct {
	Currency       string `json:"currency"`
	Entries        int64  `json:"entries"`
	Total          string `json:"total"`
	UnbilledAmount string `json:"unbilledAmount"`
}

// ExpenseListResult is a page of expenses, newest first, with per-currency totals.
type ExpenseListResult struct {
	Items      []Expense      `json:"items"`
	NextCursor *string        `json:"nextCursor" nullable:"true"`
	Totals     []ExpenseTotal `json:"totals"`
	Categories []string       `json:"categories" doc:"Categories already used, for suggestions"`
}

type expenseFields struct {
	date                   time.Time
	amount                 decimal.Decimal
	cur                    string
	category, vendor, desc string
	clientID, projectID    *uuid.UUID
	billable               bool
}

func checkExpense(ctx context.Context, q *dbq.Queries, in ExpenseInput) (expenseFields, error) {
	var fe fieldErrors
	var f expenseFields
	if d, ok := parseDate(&fe, "body.date", in.Date); ok {
		f.date = d
	}
	f.cur = strings.ToUpper(strings.TrimSpace(in.Currency))
	cur, curErr := money.Lookup(f.cur)
	if curErr != nil {
		fe.add("body.currency", "choose a supported currency")
	}
	if v, ok := parseDecimal(&fe, "body.amount", in.Amount, 4); ok {
		switch {
		case !v.IsPositive():
			fe.add("body.amount", "the amount must be more than 0")
		case curErr == nil && !v.Equal(cur.Round(v)):
			fe.add("body.amount", "%s amounts have at most %d decimal places", cur.Code, cur.MinorUnits)
		default:
			f.amount = v
		}
	}
	f.category = strings.TrimSpace(in.Category)
	f.vendor = strings.TrimSpace(in.Vendor)
	f.desc = strings.TrimSpace(in.Description)
	if f.vendor == "" && f.desc == "" {
		fe.add("body.vendor", "say who you paid or what it was for")
	}
	f.billable = in.Billable
	if pid := parseOptionalID(&fe, "body.projectId", in.ProjectID); pid != nil {
		p, err := q.ProjectGet(ctx, *pid)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			fe.add("body.projectId", "no project has this id")
		case err != nil:
			return f, err
		default:
			f.projectID = pid
			cid := p.ClientID
			f.clientID = &cid
		}
	}
	if strings.TrimSpace(in.ClientID) != "" {
		c, ok, err := activeClient(ctx, q, &fe, "body.clientId", in.ClientID)
		if err != nil {
			return f, err
		}
		if ok {
			if f.clientID != nil && *f.clientID != c.ID {
				fe.add("body.clientId", "the project belongs to another client; pick that client or another project")
			}
			f.clientID = &c.ID
		}
	}
	if f.billable && f.clientID == nil {
		fe.add("body.clientId", "choose the client to bill this expense to, or turn off billable")
	}
	return f, fe.err("the expense has problems")
}

// CreateExpense records an expense (receipts are attached separately).
func (s *Service) CreateExpense(ctx context.Context, in ExpenseInput) (Expense, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		f, err := checkExpense(ctx, q, in)
		if err != nil {
			return err
		}
		e, err := q.ExpenseCreate(ctx, dbq.ExpenseCreateParams{
			ExpenseDate: f.date, Amount: f.amount, Currency: f.cur, Category: f.category, Vendor: f.vendor,
			Description: f.desc, ClientID: f.clientID, ProjectID: f.projectID, Billable: f.billable,
		})
		if err != nil {
			return err
		}
		id = e.ID
		return audit(ctx, q, "expense.created", "expense", e.ID, map[string]any{"amount": f.amount.String(), "currency": f.cur})
	})
	if err != nil {
		return Expense{}, err
	}
	return s.GetExpense(ctx, id)
}

// UpdateExpense replaces an expense. Billed expenses can't change until they
// are taken off their invoice.
func (s *Service) UpdateExpense(ctx context.Context, id uuid.UUID, in ExpenseInput) (Expense, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		cur, err := q.ExpenseGetForUpdate(ctx, id)
		if err != nil || cur.ArchivedAt != nil {
			return notFound("expense", orNoRows(err))
		}
		if cur.InvoiceID != nil {
			return conflict("this expense is on an invoice; remove it from the invoice first, then edit it")
		}
		f, err := checkExpense(ctx, q, in)
		if err != nil {
			return err
		}
		if _, err := q.ExpenseUpdate(ctx, dbq.ExpenseUpdateParams{
			ID: id, ExpenseDate: f.date, Amount: f.amount, Currency: f.cur, Category: f.category, Vendor: f.vendor,
			Description: f.desc, ClientID: f.clientID, ProjectID: f.projectID, Billable: f.billable,
		}); err != nil {
			return err
		}
		return audit(ctx, q, "expense.updated", "expense", id, nil)
	})
	if err != nil {
		return Expense{}, err
	}
	return s.GetExpense(ctx, id)
}

// ArchiveExpense removes an expense from lists. Billed expenses can't be removed.
func (s *Service) ArchiveExpense(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		cur, err := q.ExpenseGetForUpdate(ctx, id)
		if err != nil || cur.ArchivedAt != nil {
			return notFound("expense", orNoRows(err))
		}
		if cur.InvoiceID != nil {
			return conflict("this expense is on an invoice; remove it from the invoice first, then delete it")
		}
		if err := q.ExpenseArchive(ctx, id); err != nil {
			return err
		}
		return audit(ctx, q, "expense.archived", "expense", id, nil)
	})
}

// GetExpense returns one expense with its receipts.
func (s *Service) GetExpense(ctx context.Context, id uuid.UUID) (Expense, error) {
	q := dbq.New(s.pool)
	r, err := q.ExpenseGet(ctx, id)
	if err != nil || r.ArchivedAt != nil {
		return Expense{}, notFound("expense", orNoRows(err))
	}
	out := expenseToAPI(dbq.ExpenseListRow(r))
	fs, err := q.ExpenseFiles(ctx, []uuid.UUID{id})
	if err != nil {
		return Expense{}, err
	}
	for _, f := range fs {
		out.Receipts = append(out.Receipts, attachmentToAPI(f.ID, f.Filename, f.ContentType, f.SizeBytes, f.CreatedAt))
	}
	return out, nil
}

func expenseToAPI(r dbq.ExpenseListRow) Expense {
	cur := mustCurrency(r.Currency)
	out := Expense{
		ID: r.ID.String(), Date: r.ExpenseDate.Format(dateLayout), Amount: r.Amount.StringFixed(cur.MinorUnits),
		Currency: r.Currency, Category: r.Category, Vendor: r.Vendor, Description: r.Description,
		ClientID: idString(r.ClientID), ClientName: r.ClientName, ProjectID: idString(r.ProjectID), ProjectName: r.ProjectName,
		Billable: r.Billable, Billed: r.InvoiceID != nil, InvoiceID: idString(r.InvoiceID), InvoiceNumber: r.InvoiceNumber,
		InvoiceStatus: r.InvoiceStatus, Receipts: []WorkAttachment{}, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.InvoiceID != nil {
		out.BilledAs = r.BilledAs
	}
	if r.TransactionID != nil && r.TransactionAccountID != nil {
		tc := mustCurrency(derefString(r.TransactionCurrency))
		p := &ExpensePayment{
			TransactionID: r.TransactionID.String(), AccountID: r.TransactionAccountID.String(),
			AccountName: derefString(r.TransactionAccountName), Currency: tc.Code, Voided: r.TransactionVoidedAt != nil,
		}
		if r.TransactionAmount != nil {
			p.Amount = r.TransactionAmount.StringFixed(tc.MinorUnits)
		}
		if r.TransactionDate != nil {
			p.Date = r.TransactionDate.Format(dateLayout)
		}
		out.Transaction = p
	}
	return out
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// ListExpenses returns a page of expenses with per-currency totals.
func (s *Service) ListExpenses(ctx context.Context, f ExpenseListFilter) (ExpenseListResult, error) {
	var fe fieldErrors
	p := dbq.ExpenseListParams{Billed: f.Billed, Category: strings.TrimSpace(f.Category), Q: likePattern(f.Search)}
	p.ProjectID = parseOptionalID(&fe, "query.project", f.ProjectID)
	p.ClientID = parseOptionalID(&fe, "query.client", f.ClientID)
	p.InvoiceID = parseOptionalID(&fe, "query.invoice", f.InvoiceID)
	p.DateFrom = parseOptionalDate(&fe, "query.from", f.From)
	p.DateTo = parseOptionalDate(&fe, "query.to", f.To)
	if f.Billed != "" && f.Billed != "billed" && f.Billed != "unbilled" {
		fe.add("query.billed", "must be billed or unbilled")
	}
	if f.Cursor != "" {
		p.AfterDate, p.AfterAt, p.AfterID = cursorDateTimeID(&fe, f.Cursor)
		p.HasCursor = true
	}
	if err := fe.err("the filter has problems"); err != nil {
		return ExpenseListResult{}, err
	}
	limit := pageLimit(f.Limit)
	p.Lim = int32(limit + 1)
	q := dbq.New(s.pool)
	rows, err := q.ExpenseList(ctx, p)
	if err != nil {
		return ExpenseListResult{}, err
	}
	out := ExpenseListResult{Items: []Expense{}, Totals: []ExpenseTotal{}, Categories: []string{}}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		c := dateTimeCursor(last.ExpenseDate, last.CreatedAt, last.ID)
		out.NextCursor = &c
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	fs, err := q.ExpenseFiles(ctx, ids)
	if err != nil {
		return ExpenseListResult{}, err
	}
	receipts := map[uuid.UUID][]WorkAttachment{}
	for _, f := range fs {
		receipts[f.ExpenseID] = append(receipts[f.ExpenseID], attachmentToAPI(f.ID, f.Filename, f.ContentType, f.SizeBytes, f.CreatedAt))
	}
	for _, r := range rows {
		e := expenseToAPI(r)
		if a := receipts[r.ID]; a != nil {
			e.Receipts = a
		}
		out.Items = append(out.Items, e)
	}
	totals, err := q.ExpenseTotals(ctx, dbq.ExpenseTotalsParams{
		ProjectID: p.ProjectID, ClientID: p.ClientID, InvoiceID: p.InvoiceID, DateFrom: p.DateFrom, DateTo: p.DateTo,
		Category: p.Category, Billed: p.Billed, Q: p.Q,
	})
	if err != nil {
		return ExpenseListResult{}, err
	}
	for _, t := range totals {
		cur := mustCurrency(t.Currency)
		out.Totals = append(out.Totals, ExpenseTotal{
			Currency: t.Currency, Entries: t.Entries, Total: t.Amount.StringFixed(cur.MinorUnits),
			UnbilledAmount: t.UnbilledAmount.StringFixed(cur.MinorUnits),
		})
	}
	cats, err := q.ExpenseCategories(ctx)
	if err != nil {
		return ExpenseListResult{}, err
	}
	out.Categories = append(out.Categories, cats...)
	return out, nil
}

// AttachReceipt stores a checked upload and attaches it to an expense.
func (s *Service) AttachReceipt(ctx context.Context, id uuid.UUID, a Attachment) (Expense, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		e, err := q.ExpenseGetForUpdate(ctx, id)
		if err != nil || e.ArchivedAt != nil {
			return notFound("expense", orNoRows(err))
		}
		existing, err := q.ExpenseFiles(ctx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		if len(existing) >= MaxAttachments {
			return conflict("an expense can hold %d receipts; remove one before adding another", MaxAttachments)
		}
		f, err := files.Save(ctx, q, s.store, KindAttachment, a.Filename, a.ContentType, a.Ext, a.Data)
		if err != nil {
			return err
		}
		if err := q.ExpenseAddFile(ctx, dbq.ExpenseAddFileParams{ExpenseID: id, FileID: f.ID}); err != nil {
			return err
		}
		return audit(ctx, q, "expense.receipt_added", "expense", id, map[string]any{"fileId": f.ID.String(), "filename": a.Filename})
	})
	if err != nil {
		return Expense{}, err
	}
	return s.GetExpense(ctx, id)
}

// RemoveReceipt detaches a receipt from an expense. The stored file is kept.
func (s *Service) RemoveReceipt(ctx context.Context, id, fileID uuid.UUID) (Expense, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		n, err := q.ExpenseRemoveFile(ctx, dbq.ExpenseRemoveFileParams{ExpenseID: id, FileID: fileID})
		if err != nil {
			return err
		}
		if n == 0 {
			return &NotFoundError{What: "receipt"}
		}
		return audit(ctx, q, "expense.receipt_removed", "expense", id, map[string]any{"fileId": fileID.String()})
	})
	if err != nil {
		return Expense{}, err
	}
	return s.GetExpense(ctx, id)
}
