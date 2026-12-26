// Package clients holds the rules for client records: validation, mapping to and
// from the database, the frozen snapshot stored on issued invoices, and CSV import.
package clients

import (
	"fmt"
	"net/mail"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/document"
	"invoice-studio/api/internal/money"
)

// Length limits, in characters.
const (
	MaxName       = 200
	MaxContact    = 200
	MaxEmail      = 254
	MaxPhone      = 50
	MaxAddress    = 1000
	MaxTaxIDLabel = 30
	MaxTaxID      = 60
	MaxNotes      = 5000
	MaxTerms      = 365
)

// ClientFields is a client as entered by the user. Field names follow the API's JSON names.
type ClientFields struct {
	Name            string `json:"name" doc:"Company or person billed" maxLength:"200"`
	ContactName     string `json:"contactName,omitempty" maxLength:"200"`
	Email           string `json:"email,omitempty" maxLength:"254"`
	Phone           string `json:"phone,omitempty" maxLength:"50"`
	Address         string `json:"address,omitempty" doc:"Multi-line, as printed" maxLength:"1000"`
	Country         string `json:"country,omitempty" doc:"ISO 3166-1 alpha-2 code, or empty" maxLength:"2"`
	TaxIDLabel      string `json:"taxIdLabel,omitempty" doc:"e.g. VAT, GSTIN, EIN" maxLength:"30"`
	TaxID           string `json:"taxId,omitempty" maxLength:"60"`
	DefaultCurrency string `json:"defaultCurrency,omitempty" doc:"ISO 4217 code, or empty to use the business profile's" maxLength:"3"`
	PaymentTerms    *int   `json:"paymentTerms,omitempty" doc:"Days until due; empty to use the business profile's" minimum:"0" maximum:"365"`
	Notes           string `json:"notes,omitempty" doc:"Private notes, never printed" maxLength:"5000"`
}

// ClientFieldError is a problem with one field. Field is the JSON name.
type ClientFieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Normalize trims whitespace and upper-cases codes. Address and notes keep their
// inner line breaks.
func (in ClientFields) Normalize() ClientFields {
	in.Name = strings.TrimSpace(in.Name)
	in.ContactName = strings.TrimSpace(in.ContactName)
	in.Email = strings.TrimSpace(in.Email)
	in.Phone = strings.TrimSpace(in.Phone)
	in.Address = strings.TrimSpace(strings.ReplaceAll(in.Address, "\r\n", "\n"))
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	in.TaxIDLabel = strings.TrimSpace(in.TaxIDLabel)
	in.TaxID = strings.TrimSpace(in.TaxID)
	in.DefaultCurrency = strings.ToUpper(strings.TrimSpace(in.DefaultCurrency))
	in.Notes = strings.TrimSpace(strings.ReplaceAll(in.Notes, "\r\n", "\n"))
	return in
}

// Validate checks a normalized input and returns every problem found.
func Validate(in ClientFields) []ClientFieldError {
	var errs []ClientFieldError
	add := func(field, format string, args ...any) {
		errs = append(errs, ClientFieldError{Field: field, Message: fmt.Sprintf(format, args...)})
	}
	tooLong := func(field, label, v string, limit int) {
		if utf8.RuneCountInString(v) > limit {
			add(field, "%s is too long: use at most %d characters.", label, limit)
		}
	}

	if in.Name == "" {
		add("name", "Enter the client's name.")
	}
	tooLong("name", "Name", in.Name, MaxName)
	tooLong("contactName", "Contact name", in.ContactName, MaxContact)
	if in.Email != "" {
		if utf8.RuneCountInString(in.Email) > MaxEmail {
			tooLong("email", "Email", in.Email, MaxEmail)
		} else if !ValidEmail(in.Email) {
			add("email", "“%s” is not an email address. Use the form name@example.com.", in.Email)
		}
	}
	tooLong("phone", "Phone", in.Phone, MaxPhone)
	tooLong("address", "Address", in.Address, MaxAddress)
	if in.Country != "" && !document.ValidCountry(in.Country) {
		add("country", "“%s” is not a supported country code. Use a two-letter code such as DE or US.", in.Country)
	}
	tooLong("taxIdLabel", "Tax ID label", in.TaxIDLabel, MaxTaxIDLabel)
	tooLong("taxId", "Tax ID", in.TaxID, MaxTaxID)
	if in.DefaultCurrency != "" {
		if _, err := money.Lookup(in.DefaultCurrency); err != nil {
			add("defaultCurrency", "“%s” is not a supported currency. Use a three-letter code such as USD or EUR.", in.DefaultCurrency)
		}
	}
	if in.PaymentTerms != nil && (*in.PaymentTerms < 0 || *in.PaymentTerms > MaxTerms) {
		add("paymentTerms", "Payment terms must be between 0 and %d days.", MaxTerms)
	}
	tooLong("notes", "Notes", in.Notes, MaxNotes)
	return errs
}

// ValidEmail reports whether s is a bare email address (no display name).
func ValidEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s {
		return false
	}
	_, domain, ok := strings.Cut(s, "@")
	return ok && strings.Contains(domain, ".") && !strings.HasSuffix(domain, ".")
}

// CreateParams converts a validated input to database parameters.
func CreateParams(in ClientFields) dbq.CreateClientParams {
	return dbq.CreateClientParams{
		Name:            in.Name,
		ContactName:     in.ContactName,
		Email:           in.Email,
		Phone:           in.Phone,
		Address:         in.Address,
		Country:         nullable(in.Country),
		TaxIDLabel:      in.TaxIDLabel,
		TaxID:           in.TaxID,
		DefaultCurrency: nullable(in.DefaultCurrency),
		PaymentTerms:    terms(in.PaymentTerms),
		Notes:           in.Notes,
	}
}

// UpdateParams converts a validated input to database parameters for client id.
func UpdateParams(id uuid.UUID, in ClientFields) dbq.UpdateClientParams {
	p := CreateParams(in)
	return dbq.UpdateClientParams{
		Name: p.Name, ContactName: p.ContactName, Email: p.Email, Phone: p.Phone,
		Address: p.Address, Country: p.Country, TaxIDLabel: p.TaxIDLabel, TaxID: p.TaxID,
		DefaultCurrency: p.DefaultCurrency, PaymentTerms: p.PaymentTerms, Notes: p.Notes, ID: id,
	}
}

// Snapshot freezes a client for an issued invoice. Private notes are left out.
func Snapshot(c dbq.Client) document.ClientSnapshot {
	return document.ClientSnapshot{
		ClientID:    c.ID,
		Name:        c.Name,
		ContactName: c.ContactName,
		Email:       c.Email,
		Phone:       c.Phone,
		Address:     c.Address,
		Country:     deref(c.Country),
		TaxIDLabel:  c.TaxIDLabel,
		TaxID:       c.TaxID,
	}
}

// ClientBalance is money in one currency, as a decimal string rounded to the currency's
// minor units, e.g. {"currency": "USD", "amount": "950.00"}.
type ClientBalance struct {
	Currency string `json:"currency" example:"USD"`
	Amount   string `json:"amount" example:"950.00"`
}

// NewBalance rounds d to the currency's minor units. Unknown currencies keep
// four decimal places, as stored.
func NewBalance(currency string, d decimal.Decimal) ClientBalance {
	c, err := money.Lookup(currency)
	if err != nil {
		return ClientBalance{Currency: currency, Amount: d.StringFixed(4)}
	}
	return ClientBalance{Currency: c.Code, Amount: c.Round(d).StringFixed(c.MinorUnits)}
}

// SortBalances orders amounts by currency code.
func SortBalances(a []ClientBalance) {
	sort.Slice(a, func(i, j int) bool { return a[i].Currency < a[j].Currency })
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func terms(t *int) *int32 {
	if t == nil {
		return nil
	}
	v := int32(*t) //nolint:gosec // validated to 0–365
	return &v
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}
