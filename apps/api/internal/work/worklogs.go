package work

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// WorkLogInput creates or replaces a work log entry.
type WorkLogInput struct {
	ProjectID   string  `json:"projectId" format:"uuid"`
	Date        string  `json:"date" format:"date"`
	Quantity    string  `json:"quantity" doc:"Hours as a decimal (1.5) or h:mm (1:30), or a quantity of another unit" example:"1.5"`
	Unit        string  `json:"unit,omitempty" maxLength:"30" doc:"Defaults to hrs" example:"hrs"`
	Description string  `json:"description,omitempty" maxLength:"500" example:"API design review"`
	Billable    *bool   `json:"billable,omitempty" doc:"Defaults to true"`
	Rate        *string `json:"rate,omitempty" doc:"Per unit, in the project currency. Defaults to the project's hourly rate" example:"60"`
}

// WorkLog is one entry of logged work.
type WorkLog struct {
	ID            string    `json:"id" format:"uuid"`
	ProjectID     string    `json:"projectId" format:"uuid"`
	ProjectName   string    `json:"projectName"`
	ClientID      string    `json:"clientId" format:"uuid"`
	ClientName    string    `json:"clientName"`
	Date          string    `json:"date" format:"date"`
	Quantity      string    `json:"quantity" example:"1.5"`
	Unit          string    `json:"unit" example:"hrs"`
	Description   string    `json:"description"`
	Billable      bool      `json:"billable"`
	Rate          string    `json:"rate" example:"60.00"`
	Currency      string    `json:"currency" example:"USD"`
	Amount        string    `json:"amount" doc:"quantity × rate, rounded to the currency" example:"90.00"`
	Billed        bool      `json:"billed"`
	InvoiceID     *string   `json:"invoiceId" nullable:"true" format:"uuid"`
	InvoiceNumber *string   `json:"invoiceNumber" nullable:"true"`
	InvoiceStatus *string   `json:"invoiceStatus" nullable:"true" enum:"draft,issued,void"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// WorkLogListFilter narrows the work log list.
type WorkLogListFilter struct {
	ProjectID string `query:"project" format:"uuid"`
	ClientID  string `query:"client" format:"uuid"`
	InvoiceID string `query:"invoice" format:"uuid" doc:"Work billed to this invoice"`
	From      string `query:"from" format:"date"`
	To        string `query:"to" format:"date"`
	Billed    string `query:"billed" enum:"billed,unbilled" doc:"unbilled = billable and not on an invoice yet"`
	Cursor    string `query:"cursor"`
	Limit     int    `query:"limit" minimum:"1" maximum:"200" default:"100"`
}

// WorkLogTotal sums the filtered entries in one unit and currency.
type WorkLogTotal struct {
	Unit             string `json:"unit"`
	Currency         string `json:"currency"`
	Entries          int64  `json:"entries"`
	Quantity         string `json:"quantity"`
	BillableQuantity string `json:"billableQuantity"`
	BillableAmount   string `json:"billableAmount"`
	UnbilledAmount   string `json:"unbilledAmount"`
}

// WorkLogListResult is a page of entries, newest first, with totals for the whole filtered set.
type WorkLogListResult struct {
	Items      []WorkLog      `json:"items"`
	NextCursor *string        `json:"nextCursor" nullable:"true"`
	Totals     []WorkLogTotal `json:"totals"`
}

type workLogFields struct {
	project  dbq.ProjectGetRow
	date     time.Time
	quantity decimal.Decimal
	unit     string
	desc     string
	billable bool
	rate     decimal.Decimal
	cur      money.Currency
	amount   decimal.Decimal
}

// parseQuantity accepts a decimal ("1.5") or, for hours, h:mm ("1:30").
func parseQuantity(fe *fieldErrors, loc, s string) (decimal.Decimal, bool) {
	s = strings.TrimSpace(s)
	if h, m, ok := strings.Cut(s, ":"); ok {
		hours, err1 := strconv.Atoi(h)
		mins, err2 := strconv.Atoi(m)
		if err1 != nil || err2 != nil || hours < 0 || mins < 0 || mins >= 60 || len(m) != 2 {
			fe.add(loc, "write time as hours and minutes, like 1:30, or as a decimal, like 1.5")
			return decimal.Zero, false
		}
		v := decimal.NewFromInt(int64(hours)).Add(decimal.NewFromInt(int64(mins)).Div(decimal.NewFromInt(60))).Round(4)
		if !v.IsPositive() {
			fe.add(loc, "the time must be more than 0")
			return decimal.Zero, false
		}
		return v, true
	}
	v, ok := parseDecimal(fe, loc, s, 4)
	if ok && !v.IsPositive() {
		fe.add(loc, "the quantity must be more than 0")
		return decimal.Zero, false
	}
	return v, ok
}

func checkWorkLog(ctx context.Context, q *dbq.Queries, in WorkLogInput) (workLogFields, error) {
	var fe fieldErrors
	var f workLogFields
	pid, err := uuid.Parse(strings.TrimSpace(in.ProjectID))
	if err != nil {
		fe.add("body.projectId", "choose a project")
	} else {
		p, err := q.ProjectGet(ctx, pid)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			fe.add("body.projectId", "no project has this id")
		case err != nil:
			return f, err
		case p.Status == "archived":
			fe.add("body.projectId", "this project is archived; set it back to active to log work on it")
		default:
			f.project = p
		}
	}
	if d, ok := parseDate(&fe, "body.date", in.Date); ok {
		f.date = d
	}
	if v, ok := parseQuantity(&fe, "body.quantity", in.Quantity); ok {
		f.quantity = v
	}
	f.unit = strings.TrimSpace(in.Unit)
	if f.unit == "" {
		f.unit = "hrs"
	}
	f.desc = strings.TrimSpace(in.Description)
	f.billable = in.Billable == nil || *in.Billable
	if f.project.ID != uuid.Nil {
		cur, err := money.Lookup(f.project.Currency)
		if err != nil {
			return f, err
		}
		f.cur = cur
		switch {
		case in.Rate != nil && strings.TrimSpace(*in.Rate) != "":
			if v, ok := parseDecimal(&fe, "body.rate", *in.Rate, 4); ok {
				f.rate = v
			}
		case f.project.HourlyRate != nil:
			f.rate = *f.project.HourlyRate
		case f.billable:
			fe.add("body.rate", "enter a rate, or set a default hourly rate on the project")
		}
	}
	if err := fe.err("the work log has problems"); err != nil {
		return f, err
	}
	f.amount = f.cur.Round(f.quantity.Mul(f.rate))
	return f, nil
}

// CreateWorkLog logs work on a project.
func (s *Service) CreateWorkLog(ctx context.Context, in WorkLogInput) (WorkLog, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		f, err := checkWorkLog(ctx, q, in)
		if err != nil {
			return err
		}
		w, err := q.WorkLogCreate(ctx, dbq.WorkLogCreateParams{
			ProjectID: f.project.ID, WorkDate: f.date, Quantity: f.quantity, Unit: f.unit, Description: f.desc,
			Billable: f.billable, Rate: f.rate, Currency: f.cur.Code, Amount: f.amount,
		})
		if err != nil {
			return err
		}
		id = w.ID
		return audit(ctx, q, "work_log.created", "work_log", w.ID, map[string]any{"projectId": f.project.ID.String()})
	})
	if err != nil {
		return WorkLog{}, err
	}
	return s.GetWorkLog(ctx, id)
}

// UpdateWorkLog replaces an entry. Billed entries can't change until they are
// taken off their invoice.
func (s *Service) UpdateWorkLog(ctx context.Context, id uuid.UUID, in WorkLogInput) (WorkLog, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		cur, err := q.WorkLogGetForUpdate(ctx, id)
		if err != nil || cur.ArchivedAt != nil {
			return notFound("work log", orNoRows(err))
		}
		if cur.InvoiceID != nil {
			return conflict("this work is on an invoice; remove it from the invoice first, then edit it")
		}
		f, err := checkWorkLog(ctx, q, in)
		if err != nil {
			return err
		}
		if _, err := q.WorkLogUpdate(ctx, dbq.WorkLogUpdateParams{
			ID: id, ProjectID: f.project.ID, WorkDate: f.date, Quantity: f.quantity, Unit: f.unit, Description: f.desc,
			Billable: f.billable, Rate: f.rate, Currency: f.cur.Code, Amount: f.amount,
		}); err != nil {
			return err
		}
		return audit(ctx, q, "work_log.updated", "work_log", id, nil)
	})
	if err != nil {
		return WorkLog{}, err
	}
	return s.GetWorkLog(ctx, id)
}

func orNoRows(err error) error {
	if err == nil {
		return pgx.ErrNoRows
	}
	return err
}

// ArchiveWorkLog removes an entry from lists. Billed entries can't be removed.
func (s *Service) ArchiveWorkLog(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		cur, err := q.WorkLogGetForUpdate(ctx, id)
		if err != nil || cur.ArchivedAt != nil {
			return notFound("work log", orNoRows(err))
		}
		if cur.InvoiceID != nil {
			return conflict("this work is on an invoice; remove it from the invoice first, then delete it")
		}
		if err := q.WorkLogArchive(ctx, id); err != nil {
			return err
		}
		return audit(ctx, q, "work_log.archived", "work_log", id, nil)
	})
}

// GetWorkLog returns one entry.
func (s *Service) GetWorkLog(ctx context.Context, id uuid.UUID) (WorkLog, error) {
	r, err := dbq.New(s.pool).WorkLogGet(ctx, id)
	if err != nil || r.ArchivedAt != nil {
		return WorkLog{}, notFound("work log", orNoRows(err))
	}
	return workLogToAPI(dbq.WorkLogListRow(r)), nil
}

func workLogToAPI(r dbq.WorkLogListRow) WorkLog {
	cur := mustCurrency(r.Currency)
	return WorkLog{
		ID: r.ID.String(), ProjectID: r.ProjectID.String(), ProjectName: r.ProjectName, ClientID: r.ClientID.String(),
		ClientName: r.ClientName, Date: r.WorkDate.Format(dateLayout), Quantity: r.Quantity.String(), Unit: r.Unit,
		Description: r.Description, Billable: r.Billable, Rate: rateString(r.Rate, cur.MinorUnits), Currency: r.Currency,
		Amount: r.Amount.StringFixed(cur.MinorUnits), Billed: r.InvoiceID != nil, InvoiceID: idString(r.InvoiceID),
		InvoiceNumber: r.InvoiceNumber, InvoiceStatus: r.InvoiceStatus, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// ListWorkLogs returns a page of entries with totals for the filtered set.
func (s *Service) ListWorkLogs(ctx context.Context, f WorkLogListFilter) (WorkLogListResult, error) {
	var fe fieldErrors
	p := dbq.WorkLogListParams{Billed: f.Billed}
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
		return WorkLogListResult{}, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	p.Lim = int32(limit + 1)
	q := dbq.New(s.pool)
	rows, err := q.WorkLogList(ctx, p)
	if err != nil {
		return WorkLogListResult{}, err
	}
	out := WorkLogListResult{Items: []WorkLog{}, Totals: []WorkLogTotal{}}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		c := dateTimeCursor(last.WorkDate, last.CreatedAt, last.ID)
		out.NextCursor = &c
	}
	for _, r := range rows {
		out.Items = append(out.Items, workLogToAPI(r))
	}
	totals, err := q.WorkLogTotals(ctx, dbq.WorkLogTotalsParams{
		ProjectID: p.ProjectID, ClientID: p.ClientID, InvoiceID: p.InvoiceID, DateFrom: p.DateFrom, DateTo: p.DateTo, Billed: p.Billed,
	})
	if err != nil {
		return WorkLogListResult{}, err
	}
	for _, t := range totals {
		cur := mustCurrency(t.Currency)
		out.Totals = append(out.Totals, WorkLogTotal{
			Unit: t.Unit, Currency: t.Currency, Entries: t.Entries, Quantity: t.Quantity.String(),
			BillableQuantity: t.BillableQuantity.String(), BillableAmount: t.BillableAmount.StringFixed(cur.MinorUnits),
			UnbilledAmount: t.UnbilledAmount.StringFixed(cur.MinorUnits),
		})
	}
	return out, nil
}
