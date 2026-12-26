package finance

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

// Bank-statement files are untrusted input: they are size- and row-limited, every
// cell is plain text, and nothing about a particular bank is built in. The owner
// maps columns and picks the date format and decimal separator; the last mapping
// is saved per account.

// Statement import limits.
const (
	MaxStatementBytes = 5 << 20 // 5 MB
	MaxStatementRows  = 20000
)

// BankImportMapping says which column (0-based) holds each field, and how dates
// and amounts are written. Use either amount (signed) or debit and/or credit.
type BankImportMapping struct {
	Date             *int   `json:"date,omitempty" doc:"Column of the transaction date (required)"`
	Description      *int   `json:"description,omitempty" doc:"Column of the description (required)"`
	Amount           *int   `json:"amount,omitempty" doc:"Column of a signed amount: money in positive, money out negative"`
	Debit            *int   `json:"debit,omitempty" doc:"Column of money out (taken as negative whatever its sign)"`
	Credit           *int   `json:"credit,omitempty" doc:"Column of money in"`
	Balance          *int   `json:"balance,omitempty" doc:"Column of the running balance (optional)"`
	Reference        *int   `json:"reference,omitempty" doc:"Column of the bank's reference (optional)"`
	DateFormat       string `json:"dateFormat,omitempty" enum:"YYYY-MM-DD,DD/MM/YYYY,MM/DD/YYYY,DD.MM.YYYY,DD-MM-YYYY,MM-DD-YYYY,YYYY/MM/DD,D MMM YYYY,D-MMM-YYYY,MMM D YYYY" doc:"How dates are written; suggested from the file when left out"`
	DecimalSeparator string `json:"decimalSeparator,omitempty" enum:"dot,comma" doc:"dot: 1,234.50; comma: 1.234,50. Suggested from the file when left out"`
	FlipSign         bool   `json:"flipSign,omitempty" doc:"The amount column shows money out as positive (common on card statements)"`
}

// BankImportFieldError is a problem with the mapping.
type BankImportFieldError struct {
	Field   string `json:"field" example:"date"`
	Message string `json:"message"`
}

// BankImportDateFormat is a supported date format and whether the file's dates fit it.
type BankImportDateFormat struct {
	Value   string `json:"value" example:"DD/MM/YYYY"`
	Example string `json:"example" example:"31/01/2027"`
	Fits    bool   `json:"fits" doc:"Every date in the mapped column reads with this format (cells that are not dates in any format are ignored)"`
}

type dateFormat struct{ id, layout, example string }

var dateFormats = []dateFormat{
	{"YYYY-MM-DD", "2006-1-2", "2027-01-31"},
	{"DD/MM/YYYY", "2/1/2006", "31/01/2027"},
	{"MM/DD/YYYY", "1/2/2006", "01/31/2027"},
	{"DD.MM.YYYY", "2.1.2006", "31.01.2027"},
	{"DD-MM-YYYY", "2-1-2006", "31-01-2027"},
	{"MM-DD-YYYY", "1-2-2006", "01-31-2027"},
	{"YYYY/MM/DD", "2006/1/2", "2027/01/31"},
	{"D MMM YYYY", "2 Jan 2006", "31 Jan 2027"},
	{"D-MMM-YYYY", "2-Jan-2006", "31-Jan-2027"},
	{"MMM D YYYY", "Jan 2 2006", "Jan 31 2027"},
}

func findDateFormat(id string) (dateFormat, bool) {
	for _, f := range dateFormats {
		if f.id == id {
			return f, true
		}
	}
	return dateFormat{}, false
}

var timeSuffix = regexp.MustCompile(`(?:[T ]\d{1,2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)$`)

// parseStatementDate reads a date written in format f. A time after the date is ignored.
func parseStatementDate(f dateFormat, s string) (time.Time, bool) {
	s = strings.TrimSpace(timeSuffix.ReplaceAllString(strings.TrimSpace(s), ""))
	s = strings.ReplaceAll(s, ",", "")
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(f.layout, s)
	if err != nil || t.Year() < 1900 || t.Year() > 2999 {
		return time.Time{}, false
	}
	return t, true
}

// parseStatementAmount reads an amount as banks write it: currency symbols and
// codes, thousands separators, a leading or trailing minus, parentheses and a
// DR/CR suffix are understood. comma says the decimal separator is a comma.
// empty is true for a blank cell.
func parseStatementAmount(s string, comma bool) (d decimal.Decimal, empty bool, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero, true, true
	}
	neg := false
	up := strings.ToUpper(s)
	switch {
	case strings.HasSuffix(up, "DR"):
		neg, s = true, s[:len(s)-2]
	case strings.HasSuffix(up, "CR"):
		s = s[:len(s)-2]
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg, s = true, s[1:len(s)-1]
	}
	var b strings.Builder
	signs := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r == '.', r == ',':
			b.WriteRune(r)
		case r == '-' || r == '−' || r == '+':
			if r != '+' {
				neg = !neg
			}
			signs++
		case unicode.IsLetter(r) || unicode.IsSpace(r) || unicode.Is(unicode.Sc, r) || r == '\'' || r == '’':
			// currency codes and symbols, spaces and apostrophes as thousands separators
		default:
			return decimal.Zero, false, false
		}
	}
	if signs > 1 {
		return decimal.Zero, false, false
	}
	n := b.String()
	if comma {
		n = strings.ReplaceAll(n, ".", "")
		n = strings.ReplaceAll(n, ",", ".")
	} else {
		n = strings.ReplaceAll(n, ",", "")
	}
	if n == "" || strings.Count(n, ".") > 1 || strings.HasPrefix(n, ".") && len(n) == 1 {
		return decimal.Zero, false, false
	}
	v, err := decimal.NewFromString(n)
	if err != nil {
		return decimal.Zero, false, false
	}
	if neg {
		v = v.Neg()
	}
	return v, false, true
}

// cleanNumber trims an amount typed by the owner and drops thousands separators.
func cleanNumber(s string) string {
	return strings.NewReplacer(",", "", " ", "", "\u00a0", "").Replace(strings.TrimSpace(s))
}

// statementTable is a parsed statement file: a header row and data rows.
type statementTable struct {
	Delimiter rune
	Headers   []string
	Rows      [][]string
}

const statementNotUTF8 = "The file isn't UTF-8 text. Save it as “CSV UTF-8” from your spreadsheet app or bank, and upload it again."

// parseStatementCSV reads a statement file: strips a byte order mark, detects
// the delimiter (comma, semicolon or tab) and handles quoted fields. Blank rows
// are skipped. Errors are *Error with Field body.file.
func parseStatementCSV(data []byte) (*statementTable, error) {
	fileErr := func(format string, args ...any) error { return invalid("body.file", format, args...) }
	if len(data) > MaxStatementBytes {
		return nil, fileErr("The file is larger than 5 MB. Export a shorter period from your bank and import it in parts.")
	}
	if bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF}) || !utf8.Valid(data) {
		return nil, fileErr(statementNotUTF8)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fileErr("The file is empty. Upload a CSV statement with a header row and one transaction per row.")
	}
	delim := detectStatementDelimiter(data)
	records, err := readStatementRecords(data, delim, MaxStatementRows+2)
	if err != nil {
		var pe *csv.ParseError
		if errors.As(err, &pe) {
			return nil, fileErr("The file couldn't be read as CSV near line %d: %v. Check the quotes on that line and upload it again.", pe.StartLine, pe.Err)
		}
		return nil, fileErr("The file couldn't be read as CSV: %v.", err)
	}
	if len(records) == 0 {
		return nil, fileErr("The file is empty. Upload a CSV statement with a header row and one transaction per row.")
	}
	t := &statementTable{Delimiter: delim}
	for i, h := range records[0] {
		h = strings.TrimSpace(h)
		if h == "" {
			h = fmt.Sprintf("Column %d", i+1)
		}
		t.Headers = append(t.Headers, h)
	}
	if len(t.Headers) < 2 {
		return nil, fileErr("The file has only one column. A statement needs at least a date and an amount; check the file is CSV, not a spreadsheet or PDF.")
	}
	for _, r := range records[1:] {
		if blankRecord(r) {
			continue
		}
		cells := make([]string, len(t.Headers))
		for i := range cells {
			if i < len(r) {
				cells[i] = strings.TrimSpace(r[i])
			}
		}
		t.Rows = append(t.Rows, cells)
	}
	if len(t.Rows) == 0 {
		return nil, fileErr("The file has a header row but no transactions below it.")
	}
	if len(t.Rows) > MaxStatementRows {
		return nil, fileErr("The file has more than %d rows. Export a shorter period from your bank and import it in parts.", MaxStatementRows)
	}
	return t, nil
}

func readStatementRecords(data []byte, delim rune, limit int) ([][]string, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.ReuseRecord = false
	var out [][]string
	for len(out) < limit {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

func blankRecord(r []string) bool {
	for _, c := range r {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// detectStatementDelimiter picks the delimiter that keeps the first rows the
// same width, then the one that gives the most columns.
func detectStatementDelimiter(data []byte) rune {
	best, bestScore := ',', -1
	for _, d := range []rune{',', ';', '\t'} {
		recs, err := readStatementRecords(data, d, 20)
		if err != nil || len(recs) == 0 || len(recs[0]) < 2 {
			continue
		}
		width := len(recs[0])
		consistent := 0
		for _, r := range recs[1:] {
			if len(r) == width || blankRecord(r) {
				consistent++
			}
		}
		if score := consistent*1000 + width; score > bestScore {
			best, bestScore = d, score
		}
	}
	return best
}

func delimiterName(d rune) string {
	switch d {
	case '\t':
		return "tab"
	case ';':
		return ";"
	}
	return ","
}

// headerKey normalises a header for matching: lower case letters only.
func headerKey(h string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(h) {
		if unicode.IsLetter(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Generic header words. These describe what a column is, in plain words any
// statement may use; nothing here is specific to one bank.
var headerHints = []struct {
	field string
	words []string
}{
	{"date", []string{"date", "transactiondate", "bookingdate", "postingdate", "posted", "booked", "valuedate"}},
	{"balance", []string{"balance", "runningbalance", "closingbalance"}},
	{"debit", []string{"debit", "debits", "withdrawal", "withdrawals", "paidout", "moneyout", "outflow", "out", "spent"}},
	{"credit", []string{"credit", "credits", "deposit", "deposits", "paidin", "moneyin", "inflow", "in", "received"}},
	{"amount", []string{"amount", "value", "sum", "transactionamount"}},
	{"reference", []string{"reference", "ref", "referencenumber", "transactionid", "id", "chequenumber", "checknumber"}},
	{"description", []string{"description", "details", "narrative", "memo", "particulars", "payee", "merchant", "name", "text", "transaction", "transactiondetails"}},
}

// suggestMapping guesses columns from header words: an exact word first, then a
// header that contains the word.
func suggestMapping(headers []string) BankImportMapping {
	var m BankImportMapping
	used := map[int]bool{}
	keys := make([]string, len(headers))
	for i, h := range headers {
		keys[i] = headerKey(h)
	}
	find := func(words []string, contains bool) *int {
		for _, w := range words {
			for i, k := range keys {
				if used[i] || k == "" {
					continue
				}
				if k == w || (contains && len(w) >= 4 && strings.Contains(k, w)) {
					used[i] = true
					return &i
				}
			}
		}
		return nil
	}
	set := func(field string, col *int) {
		switch field {
		case "date":
			m.Date = col
		case "balance":
			m.Balance = col
		case "debit":
			m.Debit = col
		case "credit":
			m.Credit = col
		case "amount":
			m.Amount = col
		case "reference":
			m.Reference = col
		case "description":
			m.Description = col
		}
	}
	for _, pass := range []bool{false, true} {
		for _, h := range headerHints {
			if fieldSet(m, h.field) {
				continue
			}
			if col := find(h.words, pass); col != nil {
				set(h.field, col)
			}
		}
	}
	// One signed amount column wins over debit/credit guesses only when there are no both.
	if m.Amount != nil && m.Debit != nil && m.Credit != nil {
		m.Amount = nil
	}
	if m.Amount != nil {
		m.Debit, m.Credit = nil, nil
	}
	return m
}

func fieldSet(m BankImportMapping, field string) bool {
	switch field {
	case "date":
		return m.Date != nil
	case "balance":
		return m.Balance != nil
	case "debit":
		return m.Debit != nil
	case "credit":
		return m.Credit != nil
	case "amount":
		return m.Amount != nil
	case "reference":
		return m.Reference != nil
	case "description":
		return m.Description != nil
	}
	return false
}

// validateMapping checks columns exist, aren't used twice, and the required fields are there.
func validateMapping(m BankImportMapping, width int) []BankImportFieldError {
	var errs []BankImportFieldError
	add := func(field, format string, args ...any) {
		errs = append(errs, BankImportFieldError{Field: field, Message: fmt.Sprintf(format, args...)})
	}
	seen := map[int]string{}
	cols := []struct {
		field string
		col   *int
	}{{"date", m.Date}, {"description", m.Description}, {"amount", m.Amount}, {"debit", m.Debit}, {"credit", m.Credit}, {"balance", m.Balance}, {"reference", m.Reference}}
	for _, c := range cols {
		if c.col == nil {
			continue
		}
		if *c.col < 0 || *c.col >= width {
			add(c.field, "Column %d isn't in the file. Pick one of its %d columns.", *c.col+1, width)
			continue
		}
		if other, ok := seen[*c.col]; ok {
			add(c.field, "This column is already used for %s. Pick a different column for each field.", other)
			continue
		}
		seen[*c.col] = c.field
	}
	if m.Date == nil {
		add("date", "Pick the column with the transaction date.")
	}
	if m.Description == nil {
		add("description", "Pick the column that describes each transaction.")
	}
	switch {
	case m.Amount == nil && m.Debit == nil && m.Credit == nil:
		add("amount", "Pick the amount column, or the money out and money in columns.")
	case m.Amount != nil && (m.Debit != nil || m.Credit != nil):
		add("amount", "Use either one amount column or money out and money in columns, not both.")
	}
	if m.DateFormat != "" {
		if _, ok := findDateFormat(m.DateFormat); !ok {
			add("dateFormat", "Pick one of the listed date formats.")
		}
	}
	if m.DecimalSeparator != "" && m.DecimalSeparator != "dot" && m.DecimalSeparator != "comma" {
		add("decimalSeparator", "Pick dot (1,234.50) or comma (1.234,50).")
	}
	return errs
}

// dateFormatsFor says which formats read every date in column col.
func dateFormatsFor(t *statementTable, col *int) []BankImportDateFormat {
	// Cells no format reads (an "Opening balance" line, a footer) are left out,
	// so they don't rule every format out.
	var dates []string
	if col != nil {
		for _, r := range t.Rows {
			v := strings.TrimSpace(r[*col])
			if v == "" {
				continue
			}
			for _, f := range dateFormats {
				if _, ok := parseStatementDate(f, v); ok {
					dates = append(dates, v)
					break
				}
			}
		}
	}
	out := make([]BankImportDateFormat, 0, len(dateFormats))
	for _, f := range dateFormats {
		fits := len(dates) > 0
		for _, v := range dates {
			if _, ok := parseStatementDate(f, v); !ok {
				fits = false
				break
			}
		}
		out = append(out, BankImportDateFormat{Value: f.id, Example: f.example, Fits: fits})
	}
	return out
}

var (
	commaDecimal = regexp.MustCompile(`,\d{1,2}\s*(?:[A-Za-z]{2,3})?\)?-?$`)
	dotDecimal   = regexp.MustCompile(`\.\d{1,2}\s*(?:[A-Za-z]{2,3})?\)?-?$`)
)

// suggestDecimal looks at the amount columns: a comma before the last one or two
// digits means a decimal comma.
func suggestDecimal(t *statementTable, m BankImportMapping) string {
	comma, dot := 0, 0
	for _, col := range []*int{m.Amount, m.Debit, m.Credit, m.Balance} {
		if col == nil || *col >= len(t.Headers) {
			continue
		}
		for _, r := range t.Rows {
			v := strings.TrimSpace(r[*col])
			switch {
			case commaDecimal.MatchString(v):
				comma++
			case dotDecimal.MatchString(v):
				dot++
			}
		}
	}
	if comma > dot {
		return "comma"
	}
	return "dot"
}

// resolveFormats fills in the date format and decimal separator from the file when not chosen.
func resolveFormats(t *statementTable, m BankImportMapping) BankImportMapping {
	if m.DateFormat == "" {
		formats := dateFormatsFor(t, m.Date)
		m.DateFormat = dateFormats[0].id
		for _, f := range formats {
			if f.Fits {
				m.DateFormat = f.Value
				break
			}
		}
	}
	if m.DecimalSeparator == "" {
		m.DecimalSeparator = suggestDecimal(t, m)
	}
	return m
}

var nonAlnum = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// normalizeDescription is how descriptions are compared for duplicates: case,
// spacing and punctuation don't matter.
func normalizeDescription(s string) string {
	return strings.TrimSpace(nonAlnum.ReplaceAllString(strings.ToLower(s), " "))
}
