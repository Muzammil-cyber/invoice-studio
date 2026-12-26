package invoicing

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	"github.com/google/uuid"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// List returns a page of invoices, newest first, and per-currency totals for
// everything matching the filter.
func (s *Service) List(ctx context.Context, f InvoiceListFilter) (InvoiceListResult, error) {
	var fe fieldErrors
	today := s.today()
	p := dbq.ListInvoicesParams{Today: today}
	if f.Status != "" {
		p.Status = &f.Status
	}
	if f.ClientID != "" {
		if id, err := uuid.Parse(f.ClientID); err == nil {
			p.ClientID = &id
		} else {
			fe.add("query.client", "must be a valid id")
		}
	}
	if f.BusinessProfileID != "" {
		if id, err := uuid.Parse(f.BusinessProfileID); err == nil {
			p.BusinessProfileID = &id
		} else {
			fe.add("query.businessProfile", "must be a valid id")
		}
	}
	p.IssuedFrom = parseDateParam(&fe, "query.issuedFrom", f.IssuedFrom)
	p.IssuedTo = parseDateParam(&fe, "query.issuedTo", f.IssuedTo)
	if q := strings.TrimSpace(f.Search); q != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
		p.Search = &like
	}
	if f.Cursor != "" {
		at, id, ok := decodeCursor(f.Cursor)
		if !ok {
			fe.add("query.cursor", "is not a cursor from this list; start again from the first page")
		}
		p.CursorCreatedAt, p.CursorID = &at, &id
	}
	if err := fe.err(); err != nil {
		return InvoiceListResult{}, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	p.RowLimit = int32(limit + 1)

	q := dbq.New(s.pool)
	rows, err := q.ListInvoices(ctx, p)
	if err != nil {
		return InvoiceListResult{}, err
	}
	out := InvoiceListResult{Items: []InvoiceListItem{}, Totals: []InvoiceCurrencyTotals{}}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		c := encodeCursor(last.CreatedAt, last.ID)
		out.NextCursor = &c
	}
	for _, r := range rows {
		cur, err := money.Lookup(r.Currency)
		if err != nil {
			return InvoiceListResult{}, err
		}
		out.Items = append(out.Items, InvoiceListItem{
			ID: r.ID.String(), BusinessProfileID: r.BusinessProfileID.String(), ClientID: r.ClientID.String(),
			ClientName: r.ClientName, Status: r.Status,
			DisplayStatus: displayStatus(r.Status, r.Total, r.AmountPaid, r.DueDate, today),
			Number:        r.Number, Title: r.Title, Currency: r.Currency,
			IssueDate: dateString(r.IssueDate), DueDate: dateString(r.DueDate),
			Total: r.Total.StringFixed(cur.MinorUnits), AmountPaid: r.AmountPaid.StringFixed(cur.MinorUnits),
			Balance: r.Total.Sub(r.AmountPaid).StringFixed(cur.MinorUnits),
		})
	}

	totals, err := q.InvoiceTotalsByCurrency(ctx, dbq.InvoiceTotalsByCurrencyParams{
		Today: today, Status: p.Status, ClientID: p.ClientID, BusinessProfileID: p.BusinessProfileID,
		IssuedFrom: p.IssuedFrom, IssuedTo: p.IssuedTo, Search: p.Search,
	})
	if err != nil {
		return InvoiceListResult{}, err
	}
	for _, t := range totals {
		cur, err := money.Lookup(t.Currency)
		if err != nil {
			return InvoiceListResult{}, err
		}
		out.Totals = append(out.Totals, InvoiceCurrencyTotals{
			Currency: t.Currency, InvoiceCount: t.InvoiceCount,
			Outstanding: t.Outstanding.StringFixed(cur.MinorUnits), Overdue: t.Overdue.StringFixed(cur.MinorUnits),
		})
	}
	return out, nil
}

// Summary returns the dashboard figures per currency.
func (s *Service) Summary(ctx context.Context) (InvoiceSummary, error) {
	today := s.today()
	monthStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthEnd := monthStart.AddDate(0, 1, 0)
	q := dbq.New(s.pool)
	rows, err := q.InvoiceSummaryByCurrency(ctx, dbq.InvoiceSummaryByCurrencyParams{Today: today, MonthStart: monthStart, MonthEnd: monthEnd})
	if err != nil {
		return InvoiceSummary{}, err
	}
	collected, err := q.InvoiceCollectedByCurrency(ctx, dbq.InvoiceCollectedByCurrencyParams{MonthStart: monthStart, MonthEnd: monthEnd})
	if err != nil {
		return InvoiceSummary{}, err
	}
	byCur := map[string]dbq.InvoiceCollectedByCurrencyRow{}
	for _, c := range collected {
		byCur[c.Currency] = c
	}
	out := InvoiceSummary{Currencies: []InvoiceCurrencySummary{}, Month: monthStart.Format("2006-01")}
	for _, r := range rows {
		out.DraftCount += r.DraftCount
		if r.OutstandingCount == 0 && r.IssuedThisMonthCount == 0 && byCur[r.Currency].Collected.IsZero() && r.Outstanding.IsZero() {
			continue // only drafts or settled history in this currency
		}
		cur, err := money.Lookup(r.Currency)
		if err != nil {
			return InvoiceSummary{}, err
		}
		f := func(v interface{ StringFixed(int32) string }) string { return v.StringFixed(cur.MinorUnits) }
		out.Currencies = append(out.Currencies, InvoiceCurrencySummary{
			Currency: r.Currency, Outstanding: f(r.Outstanding), OutstandingCount: r.OutstandingCount,
			Overdue: f(r.Overdue), OverdueCount: r.OverdueCount,
			IssuedThisMonth: f(r.IssuedThisMonth), IssuedThisMonthCount: r.IssuedThisMonthCount,
			CollectedThisMonth: f(byCur[r.Currency].Collected),
		})
	}
	return out, nil
}

func parseDateParam(fe *fieldErrors, loc, s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		fe.add(loc, "must be a date like 2027-01-05")
		return nil
	}
	return &t
}

func encodeCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

func decodeCursor(s string) (time.Time, uuid.UUID, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	ts, ids, ok := strings.Cut(string(raw), "|")
	if !ok {
		return time.Time{}, uuid.Nil, false
	}
	at, err1 := time.Parse(time.RFC3339Nano, ts)
	id, err2 := uuid.Parse(ids)
	return at, id, err1 == nil && err2 == nil
}
