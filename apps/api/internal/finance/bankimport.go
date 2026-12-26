package finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// Bank-statement import: upload a CSV file → map columns → dry run → import.
// Rows become transactions with source "import" that keep the raw row. A row is a
// duplicate when a transaction already on the account has the same date and
// amount and the same description (ignoring case, spacing and punctuation) or the
// same reference. Each existing transaction can only make one row a duplicate, so
// two identical rows in one file (two coffees on one day) are both imported the
// first time and both skipped the next.

// BankImportRow is one statement row after mapping.
type BankImportRow struct {
	Row         int        `json:"row" doc:"Data row number: 1 is the first row below the header"`
	Status      string     `json:"status" enum:"ok,duplicate,invalid"`
	Problems    []string   `json:"problems" doc:"Why the row won't be imported"`
	Date        string     `json:"date,omitempty" format:"date"`
	Description string     `json:"description"`
	Amount      string     `json:"amount,omitempty" doc:"Signed, in the account's currency"`
	Kind        string     `json:"kind,omitempty" enum:"deposit,withdrawal"`
	Balance     string     `json:"balance,omitempty"`
	Reference   string     `json:"reference"`
	DuplicateOf *uuid.UUID `json:"duplicateOf,omitempty" doc:"The transaction already on the account that this row repeats"`
}

// BankImportSummary counts rows by what will happen to them.
type BankImportSummary struct {
	Total      int `json:"total"`
	Ok         int `json:"ok" doc:"Will be imported"`
	Duplicates int `json:"duplicates" doc:"Already on the account; skipped"`
	Invalid    int `json:"invalid" doc:"Have a problem; skipped"`
}

// BankImportPreview is the dry run of a statement import. Nothing is saved.
type BankImportPreview struct {
	AccountID        uuid.UUID              `json:"accountId"`
	Currency         string                 `json:"currency" doc:"The account's currency: every amount is read in it"`
	Headers          []string               `json:"headers"`
	Delimiter        string                 `json:"delimiter" doc:"\",\", \";\" or \"tab\""`
	SampleRows       [][]string             `json:"sampleRows" doc:"The first rows as they are in the file"`
	SuggestedMapping BankImportMapping      `json:"suggestedMapping" doc:"Guessed from the column names"`
	SavedMapping     *BankImportMapping     `json:"savedMapping,omitempty" doc:"The mapping used last time for this account, when it fits this file"`
	Mapping          BankImportMapping      `json:"mapping" doc:"The mapping this dry run used, with the date format and decimal separator filled in"`
	DateFormats      []BankImportDateFormat `json:"dateFormats"`
	MappingErrors    []BankImportFieldError `json:"mappingErrors"`
	Summary          BankImportSummary      `json:"summary" doc:"Only total is set while the mapping has problems"`
	Rows             []BankImportRow        `json:"rows" doc:"The first rows, and every row that won't be imported"`
	Truncated        bool                   `json:"truncated" doc:"Some rows that won't be imported are left out of rows"`
}

// BankImportResult says what an import did.
type BankImportResult struct {
	ImportID   *uuid.UUID      `json:"importId,omitempty" doc:"Absent when nothing was imported"`
	Imported   int             `json:"imported"`
	Duplicates int             `json:"duplicates"`
	Invalid    int             `json:"invalid"`
	Skipped    []BankImportRow `json:"skipped" doc:"Rows that were not imported, and why"`
	Truncated  bool            `json:"truncated"`
}

// BankImportRecord is a past import.
type BankImportRecord struct {
	ID         uuid.UUID `json:"id"`
	Filename   string    `json:"filename"`
	TotalRows  int32     `json:"totalRows"`
	Imported   int32     `json:"imported"`
	Duplicates int32     `json:"duplicates"`
	Invalid    int32     `json:"invalid"`
	CreatedAt  time.Time `json:"createdAt"`
}

// BankImportInput is an uploaded statement and, optionally, its mapping.
type BankImportInput struct {
	Filename    string
	Data        []byte
	Mapping     *BankImportMapping
	SaveMapping bool
}

const (
	previewOKRows        = 20
	maxReportedRows      = 500
	sampleStatementRows  = 5
	maxImportDescription = 500
	maxImportReference   = 200
)

type mappedRow struct {
	BankImportRow
	date     time.Time
	amount   decimal.Decimal
	balance  *decimal.Decimal
	values   []string
	normDesc string
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

func cell(r []string, col *int) string {
	if col == nil || *col >= len(r) {
		return ""
	}
	return strings.TrimSpace(r[*col])
}

// mapRows reads every row with a valid mapping (formats resolved).
func mapRows(t *statementTable, m BankImportMapping, c money.Currency, opening time.Time) []mappedRow {
	df, _ := findDateFormat(m.DateFormat)
	comma := m.DecimalSeparator == "comma"
	out := make([]mappedRow, 0, len(t.Rows))
	for i, r := range t.Rows {
		row := mappedRow{BankImportRow: BankImportRow{Row: i + 1, Status: "ok", Problems: []string{}}, values: r}
		row.Description = truncateRunes(cell(r, m.Description), maxImportDescription)
		row.Reference = truncateRunes(cell(r, m.Reference), maxImportReference)
		row.normDesc = normalizeDescription(row.Description)
		problem := func(format string, args ...any) {
			row.Status = "invalid"
			row.Problems = append(row.Problems, fmt.Sprintf(format, args...))
		}
		if raw := cell(r, m.Date); raw == "" {
			problem("No date.")
		} else if d, ok := parseStatementDate(df, raw); !ok {
			problem("“%s” isn't a date in the %s format.", raw, df.id)
		} else {
			row.date = d
			row.Date = dateString(d)
			if d.Before(opening) {
				problem("Dated before the account opens on %s.", formatDate(opening))
			}
		}
		amount, ok := rowAmount(r, m, comma, problem)
		if ok {
			switch {
			case amount.IsZero():
				problem("The amount is 0.")
			case !c.Round(amount).Equal(amount):
				problem("%s amounts have at most %d decimal places.", c.Code, c.MinorUnits)
			case amount.Abs().GreaterThanOrEqual(maxAmount):
				problem("The amount is too large.")
			default:
				row.amount = amount
				row.Amount = amountString(c, amount)
				row.Kind = "deposit"
				if amount.IsNegative() {
					row.Kind = "withdrawal"
				}
			}
		}
		if raw := cell(r, m.Balance); raw != "" {
			if b, empty, ok := parseStatementAmount(raw, comma); ok && !empty && c.Round(b).Equal(b) && b.Abs().LessThan(maxAmount) {
				row.balance = &b
				row.Balance = amountString(c, b)
			}
		}
		out = append(out, row)
	}
	return out
}

func rowAmount(r []string, m BankImportMapping, comma bool, problem func(string, ...any)) (decimal.Decimal, bool) {
	read := func(col *int, what string) (decimal.Decimal, bool, bool) {
		raw := cell(r, col)
		v, empty, ok := parseStatementAmount(raw, comma)
		if !ok {
			problem("“%s” isn't an amount%s.", raw, what)
		}
		return v, empty, ok
	}
	if m.Amount != nil {
		v, empty, ok := read(m.Amount, "")
		if !ok {
			return decimal.Zero, false
		}
		if empty {
			problem("No amount.")
			return decimal.Zero, false
		}
		if m.FlipSign {
			v = v.Neg()
		}
		return v, true
	}
	out, emptyOut, okOut := read(m.Debit, " (money out)")
	in, emptyIn, okIn := read(m.Credit, " (money in)")
	if !okOut || !okIn {
		return decimal.Zero, false
	}
	if emptyOut && emptyIn {
		problem("No amount in the money out or money in column.")
		return decimal.Zero, false
	}
	return in.Abs().Sub(out.Abs()), true
}

type existingTx struct {
	id   uuid.UUID
	norm string
	ref  string
	used bool
}

// markDuplicates marks rows repeated by transactions already on the account.
func markDuplicates(rows []mappedRow, existing []dbq.BankImportExistingRow, c money.Currency) {
	pool := map[string][]*existingTx{}
	key := func(d time.Time, a decimal.Decimal) string { return dateString(d) + "|" + amountString(c, a) }
	for _, e := range existing {
		k := key(e.OccurredOn, e.Amount)
		pool[k] = append(pool[k], &existingTx{id: e.ID, norm: normalizeDescription(e.Description), ref: strings.ToLower(strings.TrimSpace(e.Reference))})
	}
	for i := range rows {
		r := &rows[i]
		if r.Status != "ok" {
			continue
		}
		ref := strings.ToLower(r.Reference)
		for _, e := range pool[key(r.date, r.amount)] {
			if e.used {
				continue
			}
			if (r.normDesc != "" && r.normDesc == e.norm) || (ref != "" && ref == e.ref) {
				e.used = true
				id := e.id
				r.Status, r.DuplicateOf = "duplicate", &id
				r.Problems = append(r.Problems, "Already on this account.")
				break
			}
		}
	}
}

func summarize(rows []mappedRow) BankImportSummary {
	s := BankImportSummary{Total: len(rows)}
	for _, r := range rows {
		switch r.Status {
		case "ok":
			s.Ok++
		case "duplicate":
			s.Duplicates++
		default:
			s.Invalid++
		}
	}
	return s
}

func dateRange(rows []mappedRow) (time.Time, time.Time, bool) {
	var from, to time.Time
	found := false
	for _, r := range rows {
		if r.Status != "ok" {
			continue
		}
		if !found || r.date.Before(from) {
			from = r.date
		}
		if !found || r.date.After(to) {
			to = r.date
		}
		found = true
	}
	return from, to, found
}

// prepare parses the file, resolves the mapping and maps and de-duplicates the rows.
func (s *Service) prepare(ctx context.Context, q *dbq.Queries, acct dbq.FinancialAccount, in BankImportInput, requireMapping bool) (*statementTable, BankImportPreview, []mappedRow, error) {
	c := currencyOf(acct.Currency)
	p := BankImportPreview{AccountID: acct.ID, Currency: c.Code, MappingErrors: []BankImportFieldError{}, Rows: []BankImportRow{}}
	t, err := parseStatementCSV(in.Data)
	if err != nil {
		return nil, p, nil, err
	}
	p.Headers = t.Headers
	p.Delimiter = delimiterName(t.Delimiter)
	p.SampleRows = t.Rows[:min(sampleStatementRows, len(t.Rows))]
	p.SuggestedMapping = suggestMapping(t.Headers)
	p.Summary.Total = len(t.Rows)
	raw, err := q.BankImportGetMapping(ctx, acct.ID)
	switch {
	case err == nil:
		var saved BankImportMapping
		if json.Unmarshal(raw, &saved) == nil && len(validateMapping(saved, len(t.Headers))) == 0 {
			p.SavedMapping = &saved
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, p, nil, err
	}
	switch {
	case in.Mapping != nil:
		p.Mapping = *in.Mapping
	case requireMapping:
		return nil, p, nil, invalid("body.mapping", "Choose which column holds each field.")
	case p.SavedMapping != nil:
		p.Mapping = *p.SavedMapping
	default:
		p.Mapping = p.SuggestedMapping
	}
	if errs := validateMapping(p.Mapping, len(t.Headers)); len(errs) > 0 {
		p.MappingErrors = errs
		p.DateFormats = dateFormatsFor(t, nil)
		return t, p, nil, nil
	}
	p.DateFormats = dateFormatsFor(t, p.Mapping.Date)
	p.Mapping = resolveFormats(t, p.Mapping)
	rows := mapRows(t, p.Mapping, c, acct.OpeningDate)
	if from, to, ok := dateRange(rows); ok {
		existing, err := q.BankImportExisting(ctx, dbq.BankImportExistingParams{AccountID: acct.ID, FromDate: from, ToDate: to})
		if err != nil {
			return nil, p, nil, err
		}
		markDuplicates(rows, existing, c)
	}
	p.Summary = summarize(rows)
	return t, p, rows, nil
}

func getAccountRow(ctx context.Context, q *dbq.Queries, id uuid.UUID) (dbq.FinancialAccount, error) {
	a, err := q.FinanceShareAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, notFound("Account not found. It may have been removed.")
	}
	return a, err
}

// PreviewBankImport is the dry run: it reads the file, suggests a mapping (or
// uses the given or saved one) and checks every row. Nothing is saved.
func (s *Service) PreviewBankImport(ctx context.Context, accountID uuid.UUID, in BankImportInput) (BankImportPreview, error) {
	q := dbq.New(s.pool)
	acct, err := getAccountRow(ctx, q, accountID)
	if err != nil {
		return BankImportPreview{}, err
	}
	_, p, rows, err := s.prepare(ctx, q, acct, in, false)
	if err != nil {
		return p, err
	}
	for i, r := range rows {
		if i < previewOKRows || r.Status != "ok" {
			if len(p.Rows) >= maxReportedRows {
				p.Truncated = true
				break
			}
			p.Rows = append(p.Rows, r.BankImportRow)
		}
	}
	return p, nil
}

// CommitBankImport imports every row that is not a duplicate or invalid, in one
// transaction. Imports into one account run one at a time, so a file uploaded
// twice at once is imported once.
func (s *Service) CommitBankImport(ctx context.Context, accountID uuid.UUID, in BankImportInput) (BankImportResult, error) {
	out := BankImportResult{Skipped: []BankImportRow{}}
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		acct, err := q.BankImportLockAccount(ctx, accountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("Account not found. It may have been removed.")
		}
		if err != nil {
			return err
		}
		if acct.ArchivedAt != nil {
			return conflict("%s is archived. Unarchive it before importing a statement into it.", acct.Name)
		}
		t, p, rows, err := s.prepare(ctx, q, acct, in, true)
		if err != nil {
			return err
		}
		if len(p.MappingErrors) > 0 {
			e := p.MappingErrors[0]
			return invalid("body.mapping."+e.Field, "%s", e.Message)
		}
		c := currencyOf(acct.Currency)
		mapping, err := json.Marshal(p.Mapping)
		if err != nil {
			return err
		}
		descending := false
		if from, to, ok := firstLastDates(rows); ok {
			descending = from.After(to)
		}
		var params []dbq.BankImportInsertTransactionsParams
		for _, r := range rows {
			if r.Status != "ok" {
				if r.Status == "duplicate" {
					out.Duplicates++
				} else {
					out.Invalid++
				}
				if len(out.Skipped) < maxReportedRows {
					out.Skipped = append(out.Skipped, r.BankImportRow)
				} else {
					out.Truncated = true
				}
				continue
			}
			order := r.Row
			if descending {
				order = len(t.Rows) - r.Row + 1
			}
			raw, err := json.Marshal(map[string]any{"row": r.Row, "order": order, "headers": t.Headers, "values": r.values})
			if err != nil {
				return err
			}
			params = append(params, dbq.BankImportInsertTransactionsParams{
				AccountID: acct.ID, Kind: r.Kind, OccurredOn: r.date, Amount: r.amount, Description: r.Description,
				Source: "import", RawRow: raw, Reference: r.Reference, StatementBalance: r.balance,
			})
		}
		if in.SaveMapping {
			if err := q.BankImportSaveMapping(ctx, dbq.BankImportSaveMappingParams{AccountID: acct.ID, Mapping: mapping}); err != nil {
				return err
			}
		}
		if len(params) == 0 {
			return nil
		}
		imp, err := q.BankImportCreate(ctx, dbq.BankImportCreateParams{
			AccountID: acct.ID, Filename: truncateRunes(strings.TrimSpace(in.Filename), 255), Mapping: mapping,
			TotalRows: int32(len(rows)), Imported: int32(len(params)), Duplicates: int32(out.Duplicates), Invalid: int32(out.Invalid), //nolint:gosec // at most MaxStatementRows
		})
		if err != nil {
			return err
		}
		for i := range params {
			params[i].BankImportID = &imp.ID
		}
		n, err := q.BankImportInsertTransactions(ctx, params)
		if err != nil {
			return err
		}
		out.Imported = int(n)
		out.ImportID = &imp.ID
		return audit(ctx, q, "bank_import.committed", "bank_import", imp.ID, map[string]any{
			"accountId": acct.ID, "currency": c.Code, "filename": imp.Filename, "rows": len(rows),
			"imported": out.Imported, "duplicates": out.Duplicates, "invalid": out.Invalid,
		})
	})
	return out, err
}

// firstLastDates returns the dates of the first and last valid rows, in file order.
func firstLastDates(rows []mappedRow) (time.Time, time.Time, bool) {
	var first, last time.Time
	found := false
	for _, r := range rows {
		if r.date.IsZero() {
			continue
		}
		if !found {
			first = r.date
		}
		last = r.date
		found = true
	}
	return first, last, found
}

// BankImportMappingFor returns the mapping saved for an account, if any.
func (s *Service) BankImportMappingFor(ctx context.Context, accountID uuid.UUID) (*BankImportMapping, error) {
	raw, err := dbq.New(s.pool).BankImportGetMapping(ctx, accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m BankImportMapping
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil //nolint:nilerr // a mapping that no longer reads is treated as none
	}
	return &m, nil
}

// ListBankImports returns an account's recent imports, newest first.
func (s *Service) ListBankImports(ctx context.Context, accountID uuid.UUID) ([]BankImportRecord, error) {
	q := dbq.New(s.pool)
	if _, err := getAccountRow(ctx, q, accountID); err != nil {
		return nil, err
	}
	rows, err := q.BankImportList(ctx, accountID)
	if err != nil {
		return nil, err
	}
	out := make([]BankImportRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, BankImportRecord{ID: r.ID, Filename: r.Filename, TotalRows: r.TotalRows, Imported: r.Imported, Duplicates: r.Duplicates, Invalid: r.Invalid, CreatedAt: r.CreatedAt})
	}
	return out, nil
}
