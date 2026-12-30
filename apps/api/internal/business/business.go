// Package business manages business profiles: the identity, payment details and
// logo printed on invoices. It validates input, maps rows to API types and
// builds the frozen snapshot stored on issued invoices.
package business

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/document"
	"invoice-studio/api/internal/files"
	"invoice-studio/api/internal/locale"
	"invoice-studio/api/internal/money"
	"invoice-studio/api/internal/platform/storage"
)

// MaxPaymentDetails is the most payment detail rows a profile can have.
const MaxPaymentDetails = 12

// PaymentLine is one labelled line of payment instructions, e.g. "IBAN".
type PaymentLine struct {
	Label string `json:"label" maxLength:"60" doc:"For example: Bank, IBAN, PayPal"`
	Value string `json:"value" maxLength:"300"`
}

// BusinessProfileInput is the editable part of a profile (create and full update).
type BusinessProfileInput struct {
	Name                string        `json:"name" minLength:"1" maxLength:"200" doc:"Name printed on invoices"`
	LegalName           string        `json:"legalName,omitempty" maxLength:"200"`
	Tagline             string        `json:"tagline,omitempty" maxLength:"200" doc:"For example: Software engineering"`
	Email               string        `json:"email,omitempty" maxLength:"254"`
	Phone               string        `json:"phone,omitempty" maxLength:"50"`
	Website             string        `json:"website,omitempty" maxLength:"200"`
	Address             string        `json:"address,omitempty" maxLength:"1000" doc:"Multi-line, as printed"`
	Country             string        `json:"country,omitempty" maxLength:"2" doc:"ISO 3166-1 alpha-2 code, or empty"`
	TaxIDLabel          string        `json:"taxIdLabel,omitempty" maxLength:"30" doc:"For example: VAT, NTN, GSTIN"`
	TaxID               string        `json:"taxId,omitempty" maxLength:"60"`
	DefaultCurrency     string        `json:"defaultCurrency" minLength:"3" maxLength:"3" doc:"ISO 4217 code"`
	DefaultPaymentTerms int           `json:"defaultPaymentTerms" minimum:"0" maximum:"365" doc:"Days until an invoice is due"`
	DefaultTemplateID   string        `json:"defaultTemplateId" doc:"A built-in template id"`
	DefaultNotes        string        `json:"defaultNotes,omitempty" maxLength:"2000"`
	DefaultFooter       string        `json:"defaultFooter,omitempty" maxLength:"1000"`
	PaymentDetails      []PaymentLine `json:"paymentDetails" maxItems:"12"`
	ReceivingAccountID  string        `json:"receivingAccountId,omitempty" format:"uuid" doc:"The account this business is paid into. Its payment details, when it has any, are printed instead of paymentDetails"`
	InvoicePrefix       string        `json:"invoicePrefix" maxLength:"20"`
	InvoiceNumberFormat string        `json:"invoiceNumberFormat" minLength:"1" maxLength:"60" doc:"Tokens: {prefix}, {year}, {seq} or {seq:N} (zero-padded to N digits)"`
	// Estimates are numbered per profile too, from their own gap-free sequence.
	EstimatePrefix       string `json:"estimatePrefix,omitempty" maxLength:"20" doc:"Defaults to EST when the estimate format is left empty"`
	EstimateNumberFormat string `json:"estimateNumberFormat,omitempty" maxLength:"60" doc:"Same tokens as invoiceNumberFormat. Defaults to {prefix}-{year}-{seq:3}"`
	Locale               string `json:"locale,omitempty" maxLength:"10" doc:"Language for month names in recurring-invoice placeholders such as {month}; see GET /api/v1/locales. Defaults to en"`
}

// BusinessProfile is a profile as returned by the API.
type BusinessProfile struct {
	ID uuid.UUID `json:"id" format:"uuid"`
	BusinessProfileInput
	LogoFileID    *uuid.UUID `json:"logoFileId,omitempty" format:"uuid"`
	LogoURL       string     `json:"logoUrl,omitempty" doc:"Where to download the logo, when there is one"`
	IsDefault     bool       `json:"isDefault"`
	ArchivedAt    *time.Time `json:"archivedAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	NumberExample string     `json:"numberExample" doc:"The number the next invoice issued this year would get"`
	// EstimateNumberExample is the number the next estimate created this year would get.
	EstimateNumberExample string `json:"estimateNumberExample" doc:"The number the next estimate created this year would get"`
}

// FieldError is a validation problem with one input field. Field is a JSON
// path relative to the input, like "email" or "paymentDetails[2].label".
type FieldError struct {
	Field   string
	Message string
}

// Normalize trims text fields and upper-cases codes. Call it before Validate.
func Normalize(in *BusinessProfileInput) {
	for _, s := range []*string{&in.Name, &in.LegalName, &in.Tagline, &in.Email, &in.Phone, &in.Website,
		&in.TaxIDLabel, &in.TaxID, &in.DefaultTemplateID, &in.InvoicePrefix, &in.InvoiceNumberFormat,
		&in.EstimatePrefix, &in.EstimateNumberFormat, &in.Locale} {
		*s = strings.TrimSpace(*s)
	}
	// Clients that don't know about estimate numbering keep the numbering used
	// before it was configurable.
	if in.EstimateNumberFormat == "" {
		in.EstimateNumberFormat = DefaultNumberFormat
		if in.EstimatePrefix == "" {
			in.EstimatePrefix = DefaultEstimatePrefix
		}
	}
	if in.Locale == "" {
		in.Locale = locale.Default
	}
	in.Address = strings.TrimRight(trimLines(in.Address), "\n")
	in.DefaultNotes = strings.TrimSpace(in.DefaultNotes)
	in.DefaultFooter = strings.TrimSpace(in.DefaultFooter)
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	in.DefaultCurrency = strings.ToUpper(strings.TrimSpace(in.DefaultCurrency))
	if in.PaymentDetails == nil {
		in.PaymentDetails = []PaymentLine{}
	}
	for i := range in.PaymentDetails {
		in.PaymentDetails[i].Label = strings.TrimSpace(in.PaymentDetails[i].Label)
		in.PaymentDetails[i].Value = strings.TrimSpace(in.PaymentDetails[i].Value)
	}
}

func trimLines(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.TrimLeft(strings.Join(lines, "\n"), "\n")
}

// Validate returns every problem with a normalized input.
func Validate(in BusinessProfileInput) []FieldError {
	var errs []FieldError
	add := func(field, msg string) { errs = append(errs, FieldError{field, msg}) }

	if in.Name == "" {
		add("name", "Enter the business name to print on invoices.")
	}
	if in.Email != "" {
		if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email {
			add("email", "Enter an email address like name@example.com.")
		}
	}
	if in.Country != "" && !document.ValidCountry(in.Country) {
		add("country", "Choose a country from the list.")
	}
	if _, err := money.Lookup(in.DefaultCurrency); err != nil {
		add("defaultCurrency", "Choose a currency from the list.")
	}
	if in.DefaultPaymentTerms < 0 || in.DefaultPaymentTerms > 365 {
		add("defaultPaymentTerms", "Payment terms must be between 0 and 365 days.")
	}
	if in.DefaultTemplateID == "" {
		add("defaultTemplateId", "Choose a design.")
	}
	// Whether the design exists needs the database: see httpapi.checkProfile.
	if len(in.PaymentDetails) > MaxPaymentDetails {
		add("paymentDetails", fmt.Sprintf("Use at most %d payment detail rows.", MaxPaymentDetails))
	}
	for i, pd := range in.PaymentDetails {
		if pd.Label == "" {
			add(fmt.Sprintf("paymentDetails[%d].label", i), "Enter a label, like Bank or IBAN, or remove the row.")
		}
		if pd.Value == "" {
			add(fmt.Sprintf("paymentDetails[%d].value", i), "Enter a value, or remove the row.")
		}
	}
	if strings.ContainsAny(in.InvoicePrefix, "{}") {
		add("invoicePrefix", "The prefix can't contain { or }.")
	}
	if err := ValidateNumberFormat(in.InvoiceNumberFormat); err != nil {
		add("invoiceNumberFormat", capitalize(err.Error())+".")
	}
	if strings.ContainsAny(in.EstimatePrefix, "{}") {
		add("estimatePrefix", "The prefix can't contain { or }.")
	}
	if err := ValidateNumberFormat(in.EstimateNumberFormat); err != nil {
		add("estimateNumberFormat", capitalize(strings.ReplaceAll(err.Error(), "every invoice", "every estimate"))+".")
	}
	if in.Locale != "" && !locale.Valid(in.Locale) {
		add("locale", "Choose a language from the list.")
	}
	return errs
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// CreateParams maps a valid input to the insert parameters.
func CreateParams(in BusinessProfileInput) dbq.CreateBusinessProfileParams {
	u := UpdateParams(uuid.Nil, in)
	return dbq.CreateBusinessProfileParams{
		Name: u.Name, LegalName: u.LegalName, Tagline: u.Tagline, Email: u.Email, Phone: u.Phone,
		Website: u.Website, Address: u.Address, Country: u.Country, TaxIDLabel: u.TaxIDLabel, TaxID: u.TaxID,
		DefaultCurrency: u.DefaultCurrency, DefaultPaymentTerms: u.DefaultPaymentTerms,
		DefaultTemplateID: u.DefaultTemplateID, DefaultNotes: u.DefaultNotes, DefaultFooter: u.DefaultFooter,
		ReceivingAccountID: u.ReceivingAccountID, PaymentDetails: u.PaymentDetails, InvoicePrefix: u.InvoicePrefix, InvoiceNumberFormat: u.InvoiceNumberFormat,
		EstimatePrefix: u.EstimatePrefix, EstimateNumberFormat: u.EstimateNumberFormat, Locale: u.Locale,
	}
}

// UpdateParams maps a valid input to the update parameters.
func UpdateParams(id uuid.UUID, in BusinessProfileInput) dbq.UpdateBusinessProfileParams {
	var country *string
	if in.Country != "" {
		c := in.Country
		country = &c
	}
	details := in.PaymentDetails
	if details == nil {
		details = []PaymentLine{}
	}
	raw, _ := json.Marshal(details) // plain strings: cannot fail
	return dbq.UpdateBusinessProfileParams{
		ID: id, Name: in.Name, LegalName: in.LegalName, Tagline: in.Tagline, Email: in.Email, Phone: in.Phone,
		Website: in.Website, Address: in.Address, Country: country, TaxIDLabel: in.TaxIDLabel, TaxID: in.TaxID,
		DefaultCurrency: in.DefaultCurrency, DefaultPaymentTerms: int32(in.DefaultPaymentTerms),
		DefaultTemplateID: in.DefaultTemplateID, DefaultNotes: in.DefaultNotes, DefaultFooter: in.DefaultFooter,
		PaymentDetails: raw, InvoicePrefix: in.InvoicePrefix, InvoiceNumberFormat: in.InvoiceNumberFormat,
		EstimatePrefix: in.EstimatePrefix, EstimateNumberFormat: estimateFormat(in.EstimateNumberFormat),
		Locale: locale.Normalize(in.Locale), ReceivingAccountID: optionalID(in.ReceivingAccountID),
	}
}

// optionalID is nil for an empty or malformed id (the API validates the format).
func optionalID(s string) *uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}

func estimateFormat(f string) string {
	if f == "" {
		return DefaultNumberFormat
	}
	return f
}

// DecodePaymentDetails decodes saved payment detail rows.
func DecodePaymentDetails(raw []byte) []PaymentLine {
	out := []PaymentLine{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out) // written by this application; never invalid
	}
	return out
}

// PaymentDetails decodes a profile's payment details.
func PaymentDetails(p dbq.BusinessProfile) []PaymentLine {
	out := []PaymentLine{}
	if len(p.PaymentDetails) > 0 {
		_ = json.Unmarshal(p.PaymentDetails, &out) // written by this package; never invalid
	}
	return out
}

// LogoURL is where the API serves a stored file.
func LogoURL(id uuid.UUID) string { return "/api/v1/files/" + id.String() }

// ToAPI maps a row to the API type. nextSeq and nextEstimateSeq are the next
// invoice and estimate sequence values for the current period (see NumberExample).
func ToAPI(p dbq.BusinessProfile, nextSeq, nextEstimateSeq int64, year int) BusinessProfile {
	out := BusinessProfile{
		ID: p.ID,
		BusinessProfileInput: BusinessProfileInput{
			Name: p.Name, LegalName: p.LegalName, Tagline: p.Tagline, Email: p.Email, Phone: p.Phone,
			Website: p.Website, Address: p.Address, TaxIDLabel: p.TaxIDLabel, TaxID: p.TaxID,
			DefaultCurrency: p.DefaultCurrency, DefaultPaymentTerms: int(p.DefaultPaymentTerms),
			DefaultTemplateID: p.DefaultTemplateID, DefaultNotes: p.DefaultNotes, DefaultFooter: p.DefaultFooter,
			ReceivingAccountID: idString(p.ReceivingAccountID), PaymentDetails: PaymentDetails(p), InvoicePrefix: p.InvoicePrefix, InvoiceNumberFormat: p.InvoiceNumberFormat,
			EstimatePrefix: p.EstimatePrefix, EstimateNumberFormat: p.EstimateNumberFormat, Locale: p.Locale,
		},
		LogoFileID:            p.LogoFileID,
		IsDefault:             p.IsDefault,
		ArchivedAt:            p.ArchivedAt,
		CreatedAt:             p.CreatedAt,
		UpdatedAt:             p.UpdatedAt,
		NumberExample:         FormatNumber(p.InvoiceNumberFormat, p.InvoicePrefix, year, nextSeq),
		EstimateNumberExample: FormatNumber(p.EstimateNumberFormat, p.EstimatePrefix, year, nextEstimateSeq),
	}
	if p.Country != nil {
		out.Country = *p.Country
	}
	if p.LogoFileID != nil {
		out.LogoURL = LogoURL(*p.LogoFileID)
	}
	return out
}

// NextSequence returns the sequence value the next invoice issued in year
// would get, without allocating it.
func NextSequence(ctx context.Context, q *dbq.Queries, p dbq.BusinessProfile, year int) (int64, error) {
	return q.PeekBusinessInvoiceSequence(ctx, dbq.PeekBusinessInvoiceSequenceParams{
		BusinessProfileID: p.ID,
		Period:            Period(p.InvoiceNumberFormat, year),
	})
}

// NextEstimateSequence returns the sequence value the next estimate created
// in year would get, without allocating it.
func NextEstimateSequence(ctx context.Context, q *dbq.Queries, p dbq.BusinessProfile, year int) (int64, error) {
	return q.EstimatePeekSequence(ctx, dbq.EstimatePeekSequenceParams{
		BusinessProfileID: p.ID,
		Period:            Period(p.EstimateNumberFormat, year),
	})
}

// Load maps a row to the API type, looking up the next invoice and estimate
// numbers for the current year.
func Load(ctx context.Context, q *dbq.Queries, p dbq.BusinessProfile, now time.Time) (BusinessProfile, error) {
	seq, err := NextSequence(ctx, q, p, now.Year())
	if err != nil {
		return BusinessProfile{}, err
	}
	est, err := NextEstimateSequence(ctx, q, p, now.Year())
	if err != nil {
		return BusinessProfile{}, err
	}
	return ToAPI(p, seq, est, now.Year()), nil
}

// Snapshot freezes a profile for an issued invoice. Payment details come from
// the account the profile is paid into, when that account has any.
func Snapshot(ctx context.Context, q *dbq.Queries, p dbq.BusinessProfile) (document.BusinessSnapshot, error) {
	s := document.BusinessSnapshot{
		ProfileID: p.ID, Name: p.Name, LegalName: p.LegalName, Tagline: p.Tagline, Email: p.Email,
		Phone: p.Phone, Website: p.Website, Address: p.Address, TaxIDLabel: p.TaxIDLabel, TaxID: p.TaxID,
		LogoFileID: p.LogoFileID,
	}
	if p.Country != nil {
		s.Country = *p.Country
	}
	lines := PaymentDetails(p)
	if p.ReceivingAccountID != nil {
		a, err := q.FinanceGetAccount(ctx, *p.ReceivingAccountID)
		if err != nil {
			return s, fmt.Errorf("receiving account: %w", err)
		}
		if own := DecodePaymentDetails(a.PaymentDetails); len(own) > 0 {
			lines = own
		}
	}
	for _, pd := range lines {
		s.PaymentDetails = append(s.PaymentDetails, document.KeyValue{Label: pd.Label, Value: pd.Value})
	}
	return s, nil
}

// ErrNoDefault means no business profile exists yet.
var ErrNoDefault = errors.New("no default business profile")

// Default returns the default profile, or ErrNoDefault.
func Default(ctx context.Context, q *dbq.Queries) (dbq.BusinessProfile, error) {
	p, err := q.GetDefaultBusinessProfile(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNoDefault
	}
	return p, err
}

// LogoAsset loads a stored logo for rendering. It returns the asset name the
// renderer accepts ("logo.png" or "logo.jpg") and the bytes.
func LogoAsset(ctx context.Context, q *dbq.Queries, store storage.Storage, fileID uuid.UUID) (string, []byte, error) {
	f, data, err := files.Load(ctx, q, store, fileID)
	if err != nil {
		return "", nil, fmt.Errorf("load logo: %w", err)
	}
	if f.ContentType == "image/jpeg" {
		return "logo.jpg", data, nil
	}
	return "logo.png", data, nil
}

func idString(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}
