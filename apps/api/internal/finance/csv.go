package finance

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"invoice-studio/api/internal/db/dbq"
)

// CSV exports. Cells written into a CSV that a spreadsheet opens can run as
// formulas, and statement descriptions come from outside, so every cell goes
// through SafeCSVCell.

var plainNumber = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// SafeCSVCell neutralises CSV formula injection: a cell that starts with =, +, -,
// @, a tab or a carriage return gets a leading apostrophe, so spreadsheets show
// it as text. Plain numbers such as -25.00 are left alone.
func SafeCSVCell(s string) string {
	if s == "" || plainNumber.MatchString(s) {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// csvWriter writes rows with every cell made safe.
type csvWriter struct {
	buf bytes.Buffer
	w   *csv.Writer
}

func newCSV() *csvWriter {
	c := &csvWriter{}
	c.buf.WriteString("\ufeff") // UTF-8 byte order mark, so spreadsheet apps read accents correctly
	c.w = csv.NewWriter(&c.buf)
	return c
}

func (c *csvWriter) row(cells ...string) {
	safe := make([]string, len(cells))
	for i, s := range cells {
		safe[i] = SafeCSVCell(s)
	}
	_ = c.w.Write(safe)
}

func (c *csvWriter) bytes() ([]byte, error) {
	c.w.Flush()
	return c.buf.Bytes(), c.w.Error()
}

// ExportFilter selects transactions to export.
type ExportFilter struct {
	From, To      string
	IncludeVoided bool
}

var unsafeFilename = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func filenamePart(s string) string {
	s = strings.Trim(unsafeFilename.ReplaceAllString(s, "-"), "-")
	if s == "" {
		return "account"
	}
	return truncateRunes(s, 60)
}

// ExportTransactionsCSV returns an account's transactions, oldest first, as CSV.
func (s *Service) ExportTransactionsCSV(ctx context.Context, accountID uuid.UUID, f ExportFilter) (string, []byte, error) {
	q := dbq.New(s.pool)
	acct, err := q.FinanceGetAccount(ctx, accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, notFound("Account not found. It may have been removed.")
	}
	if err != nil {
		return "", nil, err
	}
	p := dbq.ReconExportTransactionsParams{AccountID: accountID, IncludeVoided: f.IncludeVoided}
	if f.From != "" {
		t, err := parseDate("query.from", f.From)
		if err != nil {
			return "", nil, err
		}
		p.FromDate = &t
	}
	if f.To != "" {
		t, err := parseDate("query.to", f.To)
		if err != nil {
			return "", nil, err
		}
		p.ToDate = &t
	}
	rows, err := q.ReconExportTransactions(ctx, p)
	if err != nil {
		return "", nil, err
	}
	w := newCSV()
	w.row("Date", "Description", "Counterparty", "Category", "Kind", "Amount", "Currency", "Reference", "Source", "Reconciled", "Voided", "Void reason", "Statement balance")
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	for _, r := range rows {
		t := toTransaction(txRow(r))
		w.row(t.OccurredOn, t.Description, t.Counterparty, t.Category, t.Kind, t.Amount, t.Currency, t.Reference, t.Source,
			yes(t.Reconciled), yes(t.Voided), t.VoidReason, t.StatementBalance)
	}
	data, err := w.bytes()
	return filenamePart(acct.Name) + "-transactions.csv", data, err
}
