package clients

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Import limits.
const (
	MaxImportBytes = 2 << 20 // 2 MB
	MaxImportRows  = 5000
)

// ImportError is a problem with the file as a whole; its message is meant for the user.
type ImportError struct{ Msg string }

func (e *ImportError) Error() string { return e.Msg }

func importErr(format string, args ...any) error {
	return &ImportError{Msg: fmt.Sprintf(format, args...)}
}

// Table is a parsed CSV file: a header row and data rows. Every cell is plain text.
type Table struct {
	Delimiter rune
	Headers   []string
	Rows      [][]string
}

var (
	utf8BOM  = []byte{0xEF, 0xBB, 0xBF}
	utf16LE  = []byte{0xFF, 0xFE}
	utf16BE  = []byte{0xFE, 0xFF}
	notUTF8  = "The file isn't UTF-8 text. In your spreadsheet app, save it as “CSV UTF-8” and upload it again."
	delims   = []rune{',', ';', '\t'}
	errEmpty = "The file is empty. Upload a CSV file with a header row and one client per row."
)

// ParseCSV reads a CSV file: strips a UTF-8 byte order mark, detects the
// delimiter (comma, semicolon or tab) and handles quoted fields, including
// quoted line breaks. Blank rows are skipped. Errors are *ImportError.
func ParseCSV(data []byte) (*Table, error) {
	if len(data) > MaxImportBytes {
		return nil, importErr("The file is larger than 2 MB. Split it into smaller files and import them one at a time.")
	}
	if bytes.HasPrefix(data, utf16LE) || bytes.HasPrefix(data, utf16BE) || !utf8.Valid(data) {
		return nil, &ImportError{Msg: notUTF8}
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, &ImportError{Msg: errEmpty}
	}

	delim := detectDelimiter(data)
	records, err := readAll(data, delim, MaxImportRows+2)
	if err != nil {
		var pe *csv.ParseError
		if errors.As(err, &pe) {
			return nil, importErr("The file couldn't be read as CSV near line %d: %v. Check the quotes on that line and upload it again.", pe.StartLine, pe.Err)
		}
		return nil, importErr("The file couldn't be read as CSV: %v.", err)
	}
	if len(records) == 0 {
		return nil, &ImportError{Msg: errEmpty}
	}
	t := &Table{Delimiter: delim}
	for i, h := range records[0] {
		h = strings.TrimSpace(h)
		if h == "" {
			h = fmt.Sprintf("Column %d", i+1)
		}
		t.Headers = append(t.Headers, h)
	}
	for _, r := range records[1:] {
		if blank(r) {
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
		return nil, importErr("The file has a header row but no clients. Add one client per row below the header.")
	}
	if len(t.Rows) > MaxImportRows {
		return nil, importErr("The file has more than %d rows. Split it into smaller files and import them one at a time.", MaxImportRows)
	}
	return t, nil
}

func newReader(data []byte, delim rune) *csv.Reader {
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	return r
}

// readAll reads up to limit records (enough to tell the caller there are too many).
func readAll(data []byte, delim rune, limit int) ([][]string, error) {
	r := newReader(data, delim)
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

// detectDelimiter picks the delimiter that splits the header into the most
// columns while keeping the first rows the same width.
func detectDelimiter(data []byte) rune {
	best, bestScore := ',', -1
	for _, d := range delims {
		recs, err := readAll(data, d, 20)
		if err != nil || len(recs) == 0 || len(recs[0]) < 2 {
			continue
		}
		width := len(recs[0])
		consistent := 0
		for _, r := range recs[1:] {
			if len(r) == width || blank(r) {
				consistent++
			}
		}
		// Consistency matters most, then the number of columns.
		score := consistent*1000 + width
		if score > bestScore {
			best, bestScore = d, score
		}
	}
	return best
}

func blank(r []string) bool {
	for _, c := range r {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// ClientImportMapping says which column (0-based) holds each client field. Unset fields are
// not imported.
type ClientImportMapping struct {
	Name            *int `json:"name,omitempty" minimum:"0"`
	ContactName     *int `json:"contactName,omitempty" minimum:"0"`
	Email           *int `json:"email,omitempty" minimum:"0"`
	Phone           *int `json:"phone,omitempty" minimum:"0"`
	Address         *int `json:"address,omitempty" minimum:"0"`
	Country         *int `json:"country,omitempty" minimum:"0"`
	TaxIDLabel      *int `json:"taxIdLabel,omitempty" minimum:"0"`
	TaxID           *int `json:"taxId,omitempty" minimum:"0"`
	DefaultCurrency *int `json:"defaultCurrency,omitempty" minimum:"0"`
	PaymentTerms    *int `json:"paymentTerms,omitempty" minimum:"0"`
	Notes           *int `json:"notes,omitempty" minimum:"0"`
}

type mappingField struct {
	name  string
	label string
	col   func(*ClientImportMapping) **int
	// synonyms are normalized header names (lower case letters and digits only),
	// most specific first.
	synonyms []string
	// contains are fragments that match a header when no synonym does.
	contains []string
}

// fields lists the mappable fields in priority order: earlier fields claim a
// header first.
var fields = []mappingField{
	{"name", "Name", func(m *ClientImportMapping) **int { return &m.Name },
		[]string{"clientname", "companyname", "company", "client", "customername", "customer", "organization", "organisation", "organizationname", "organisationname", "businessname", "business", "accountname", "account", "name", "displayname"},
		[]string{"company", "client", "customer", "organi"}},
	{"email", "Email", func(m *ClientImportMapping) **int { return &m.Email },
		[]string{"email", "emailaddress", "mail", "contactemail", "billingemail", "primaryemail"},
		[]string{"email"}},
	{"contactName", "Contact name", func(m *ClientImportMapping) **int { return &m.ContactName },
		[]string{"contactname", "contact", "contactperson", "fullname", "person", "attention", "attn", "primarycontact"},
		[]string{"contact"}},
	{"phone", "Phone", func(m *ClientImportMapping) **int { return &m.Phone },
		[]string{"phone", "phonenumber", "telephone", "tel", "mobile", "mobilephone", "cell", "contactphone"},
		[]string{"phone", "mobile"}},
	{"address", "Address", func(m *ClientImportMapping) **int { return &m.Address },
		[]string{"address", "billingaddress", "streetaddress", "street", "postaladdress", "mailingaddress", "address1", "addressline1"},
		[]string{"address"}},
	{"country", "Country", func(m *ClientImportMapping) **int { return &m.Country },
		[]string{"country", "countrycode", "billingcountry", "nation"},
		[]string{"country"}},
	{"taxIdLabel", "Tax ID label", func(m *ClientImportMapping) **int { return &m.TaxIDLabel },
		[]string{"taxidlabel", "taxidtype", "taxlabel", "taxtype"},
		nil},
	{"taxId", "Tax ID", func(m *ClientImportMapping) **int { return &m.TaxID },
		[]string{"taxid", "taxnumber", "taxidnumber", "vat", "vatnumber", "vatid", "vatno", "vatregistrationnumber", "gst", "gstin", "gstnumber", "ntn", "ein", "abn", "tin", "uid", "ustidnr"},
		[]string{"vat", "taxid", "taxnumber"}},
	{"defaultCurrency", "Currency", func(m *ClientImportMapping) **int { return &m.DefaultCurrency },
		[]string{"currency", "defaultcurrency", "currencycode", "curr", "billingcurrency"},
		[]string{"currency"}},
	{"paymentTerms", "Payment terms", func(m *ClientImportMapping) **int { return &m.PaymentTerms },
		[]string{"paymentterms", "terms", "paymenttermsdays", "netdays", "duedays", "termsdays"},
		[]string{"terms"}},
	{"notes", "Notes", func(m *ClientImportMapping) **int { return &m.Notes },
		[]string{"notes", "note", "comments", "comment", "memo", "remarks", "description"},
		[]string{"note"}},
}

// taxLabels are tax ID headers that double as the printed label (e.g. a column
// called "VAT" means the label is "VAT").
var taxLabels = map[string]string{
	"vat": "VAT", "vatnumber": "VAT", "vatid": "VAT", "vatno": "VAT", "vatregistrationnumber": "VAT",
	"gst": "GST", "gstnumber": "GST", "gstin": "GSTIN", "ntn": "NTN", "ein": "EIN", "abn": "ABN",
	"tin": "TIN", "uid": "UID", "ustidnr": "USt-IdNr.",
}

func normHeader(h string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(h) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SuggestMapping guesses which column holds each field from the header names.
func SuggestMapping(headers []string) ClientImportMapping {
	norm := make([]string, len(headers))
	for i, h := range headers {
		norm[i] = normHeader(h)
	}
	used := make([]bool, len(headers))
	var m ClientImportMapping
	claim := func(f mappingField, match func(h string) bool) {
		p := f.col(&m)
		if *p != nil {
			return
		}
		for i, h := range norm {
			if !used[i] && h != "" && match(h) {
				i := i
				*p = &i
				used[i] = true
				return
			}
		}
	}
	// Exact synonyms first, in each field's order, then fragments.
	for _, f := range fields {
		for _, syn := range f.synonyms {
			claim(f, func(h string) bool { return h == syn })
		}
	}
	// Fragments: the name field goes last, so "Client email" becomes the email
	// rather than the name.
	for _, f := range append(fields[1:len(fields):len(fields)], fields[0]) {
		for _, c := range f.contains {
			claim(f, func(h string) bool { return strings.Contains(h, c) })
		}
	}
	return m
}

// ValidateMapping checks a mapping against a file with cols columns.
func ValidateMapping(m ClientImportMapping, cols int) []ClientFieldError {
	var errs []ClientFieldError
	for _, f := range fields {
		p := *f.col(&m)
		if p != nil && (*p < 0 || *p >= cols) {
			errs = append(errs, ClientFieldError{Field: f.name, Message: fmt.Sprintf("%s points to a column the file doesn't have.", f.label)})
		}
	}
	if m.Name == nil {
		errs = append(errs, ClientFieldError{Field: "name", Message: "Choose the column that holds the client's name."})
	}
	return errs
}

// Row statuses.
const (
	RowOK        = "ok"
	RowInvalid   = "invalid"
	RowDuplicate = "duplicate"
)

// ClientImportRow is one data row after mapping and validation. Row is the row number
// as a spreadsheet shows it (the header is row 1).
type ClientImportRow struct {
	Row    int                `json:"row"`
	Status string             `json:"status" enum:"ok,invalid,duplicate"`
	Client ClientFields       `json:"client"`
	Errors []ClientFieldError `json:"errors"`
}

// Key identifies a client for duplicate detection: name and email, case-insensitive.
func Key(name, email string) string {
	return strings.ToLower(strings.TrimSpace(name)) + "\x00" + strings.ToLower(strings.TrimSpace(email))
}

var termsRe = regexp.MustCompile(`(?i)^(?:net\s*)?(\d{1,4})(?:\s*days?)?$`)

// MapRows applies a (valid) mapping to every row, validates each client and
// marks duplicates: rows whose name and email match an existing client (keys
// from Key) or an earlier row in the file.
func MapRows(t *Table, m ClientImportMapping, existing map[string]bool) []ClientImportRow {
	cell := func(row []string, col *int) string {
		if col == nil || *col < 0 || *col >= len(row) {
			return ""
		}
		return row[*col]
	}
	// A tax ID column named like "VAT" also gives the label when no label column is mapped.
	defaultLabel := ""
	if m.TaxIDLabel == nil && m.TaxID != nil && *m.TaxID < len(t.Headers) {
		defaultLabel = taxLabels[normHeader(t.Headers[*m.TaxID])]
	}

	seen := map[string]int{}
	out := make([]ClientImportRow, 0, len(t.Rows))
	for i, row := range t.Rows {
		res := ClientImportRow{Row: i + 2, Status: RowOK, Errors: []ClientFieldError{}}
		var errs []ClientFieldError
		in := ClientFields{
			Name:            cell(row, m.Name),
			ContactName:     cell(row, m.ContactName),
			Email:           cell(row, m.Email),
			Phone:           cell(row, m.Phone),
			Address:         cell(row, m.Address),
			TaxIDLabel:      cell(row, m.TaxIDLabel),
			TaxID:           cell(row, m.TaxID),
			DefaultCurrency: cell(row, m.DefaultCurrency),
			Notes:           cell(row, m.Notes),
		}
		if in.TaxIDLabel == "" && in.TaxID != "" {
			in.TaxIDLabel = defaultLabel
		}
		if raw := cell(row, m.Country); raw != "" {
			if code, ok := ParseCountry(raw); ok {
				in.Country = code
			} else {
				errs = append(errs, ClientFieldError{Field: "country", Message: fmt.Sprintf("“%s” isn't a country we recognise. Use a two-letter code such as DE or US.", raw)})
			}
		}
		if raw := cell(row, m.PaymentTerms); raw != "" {
			if g := termsRe.FindStringSubmatch(strings.TrimSpace(raw)); g != nil {
				n, _ := strconv.Atoi(g[1])
				in.PaymentTerms = &n
			} else {
				errs = append(errs, ClientFieldError{Field: "paymentTerms", Message: fmt.Sprintf("“%s” isn't a number of days. Use a whole number such as 30.", raw)})
			}
		}
		in = in.Normalize()
		errs = append(errs, Validate(in)...)
		res.Client = in
		switch {
		case len(errs) > 0:
			res.Status = RowInvalid
			res.Errors = errs
		default:
			k := Key(in.Name, in.Email)
			if existing[k] {
				res.Status = RowDuplicate
				res.Errors = []ClientFieldError{{Field: "name", Message: "A client with this name and email already exists."}}
			} else if first, ok := seen[k]; ok {
				res.Status = RowDuplicate
				res.Errors = []ClientFieldError{{Field: "name", Message: fmt.Sprintf("Same name and email as row %d.", first)}}
			} else {
				seen[k] = res.Row
			}
		}
		out = append(out, res)
	}
	return out
}

// ClientImportSummary counts rows by status.
type ClientImportSummary struct {
	Total      int `json:"total"`
	Valid      int `json:"valid"`
	Invalid    int `json:"invalid"`
	Duplicates int `json:"duplicates"`
}

// Summarize counts rows by status.
func Summarize(rows []ClientImportRow) ClientImportSummary {
	s := ClientImportSummary{Total: len(rows)}
	for _, r := range rows {
		switch r.Status {
		case RowOK:
			s.Valid++
		case RowInvalid:
			s.Invalid++
		case RowDuplicate:
			s.Duplicates++
		}
	}
	return s
}

// DelimiterName is the delimiter as shown to the user: ",", ";" or "tab".
func DelimiterName(d rune) string {
	if d == '\t' {
		return "tab"
	}
	return string(d)
}
