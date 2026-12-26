package payments

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
)

// Get returns a payment with its allocations.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (PaymentDetail, error) {
	return detail(ctx, dbq.New(s.pool), id)
}

// ListFilter selects payments. Empty fields don't filter.
type ListFilter struct {
	ClientID      *uuid.UUID
	Currency      string
	From, To      string // YYYY-MM-DD, inclusive
	IncludeVoided bool
	Cursor        string
	Limit         int
}

// PaymentPage is one page of payments, newest first.
type PaymentPage struct {
	Items      []Payment `json:"items"`
	NextCursor string    `json:"nextCursor" doc:"Pass as cursor to get the next page; empty on the last page"`
}

const (
	defaultLimit = 50
	maxLimit     = 200
)

// List returns payments matching f, newest first.
func (s *Service) List(ctx context.Context, f ListFilter) (PaymentPage, error) {
	p := dbq.ListPaymentsParams{ClientID: f.ClientID, IncludeVoided: f.IncludeVoided}
	if code := strings.TrimSpace(f.Currency); code != "" {
		c, err := lookupCurrency("query.currency", code)
		if err != nil {
			return PaymentPage{}, err
		}
		p.Currency = &c.Code
	}
	if f.From != "" {
		t, err := parseDate("query.from", f.From)
		if err != nil {
			return PaymentPage{}, err
		}
		p.ReceivedFrom = &t
	}
	if f.To != "" {
		t, err := parseDate("query.to", f.To)
		if err != nil {
			return PaymentPage{}, err
		}
		p.ReceivedTo = &t
	}
	if f.Cursor != "" {
		on, at, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return PaymentPage{}, invalid("query.cursor", "This page link has expired. Start again from the first page.")
		}
		p.CursorOn, p.CursorAt, p.CursorID = &on, &at, &id
	}
	limit := f.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	limit = min(limit, maxLimit)
	p.RowLimit = int32(limit + 1) //nolint:gosec // limit is at most maxLimit+1

	rows, err := dbq.New(s.pool).ListPayments(ctx, p)
	if err != nil {
		return PaymentPage{}, err
	}
	out := PaymentPage{Items: make([]Payment, 0, len(rows))}
	for i, r := range rows {
		if i == limit {
			last := rows[limit-1]
			out.NextCursor = encodeCursor(last.ReceivedOn, last.CreatedAt, last.ID)
			break
		}
		out.Items = append(out.Items, toPayment(dbq.GetPaymentRowRow(r)))
	}
	return out, nil
}

func encodeCursor(on, at time.Time, id uuid.UUID) string {
	s := on.Format(time.DateOnly) + "|" + at.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

func decodeCursor(c string) (time.Time, time.Time, uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, time.Time{}, uuid.Nil, err
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 {
		return time.Time{}, time.Time{}, uuid.Nil, errors.New("bad cursor")
	}
	on, err1 := time.Parse(time.DateOnly, parts[0])
	at, err2 := time.Parse(time.RFC3339Nano, parts[1])
	id, err3 := uuid.Parse(parts[2])
	if err := errors.Join(err1, err2, err3); err != nil {
		return time.Time{}, time.Time{}, uuid.Nil, err
	}
	return on, at, id, nil
}

// InvoicePayment is one payment applied to an invoice.
type InvoicePayment struct {
	AllocationID uuid.UUID `json:"allocationId"`
	PaymentID    uuid.UUID `json:"paymentId"`
	ReceivedOn   string    `json:"receivedOn" format:"date"`
	Method       string    `json:"method"`
	Reference    string    `json:"reference"`
	Amount       string    `json:"amount" example:"950.00"`
	CreatedAt    time.Time `json:"createdAt"`
}

// InvoicePayments lists what has been applied to an invoice and the client's
// credit available for it.
type InvoicePayments struct {
	InvoiceID       uuid.UUID        `json:"invoiceId"`
	ClientID        uuid.UUID        `json:"clientId"`
	Status          string           `json:"status" enum:"draft,issued,void"`
	Currency        string           `json:"currency"`
	Total           string           `json:"total"`
	AmountPaid      string           `json:"amountPaid"`
	Balance         string           `json:"balance"`
	Payments        []InvoicePayment `json:"payments"`
	AvailableCredit string           `json:"availableCredit" doc:"The client's unallocated credit in the invoice's currency"`
}

// ForInvoice returns the payments applied to an invoice.
func (s *Service) ForInvoice(ctx context.Context, invoiceID uuid.UUID) (InvoicePayments, error) {
	q := dbq.New(s.pool)
	inv, err := q.GetPaymentInvoice(ctx, invoiceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return InvoicePayments{}, notFound("Invoice not found.")
	}
	if err != nil {
		return InvoicePayments{}, err
	}
	c := currencyOf(inv.Currency)
	rows, err := q.ListInvoiceAllocations(ctx, invoiceID)
	if err != nil {
		return InvoicePayments{}, err
	}
	credit, err := q.ClientCredit(ctx, dbq.ClientCreditParams{ClientID: inv.ClientID, Currency: c.Code})
	if err != nil {
		return InvoicePayments{}, err
	}
	out := InvoicePayments{
		InvoiceID: inv.ID, ClientID: inv.ClientID, Status: inv.Status, Currency: c.Code,
		Total: amountString(c, inv.Total), AmountPaid: amountString(c, inv.AmountPaid),
		Balance: amountString(c, inv.Total.Sub(inv.AmountPaid)), AvailableCredit: amountString(c, credit),
		Payments: make([]InvoicePayment, 0, len(rows)),
	}
	for _, r := range rows {
		out.Payments = append(out.Payments, InvoicePayment{
			AllocationID: r.ID, PaymentID: r.PaymentID, ReceivedOn: dateString(r.ReceivedOn),
			Method: r.Method, Reference: r.Reference, Amount: amountString(c, r.Amount), CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

// CreditPayment is a payment with credit left on it.
type CreditPayment struct {
	PaymentID   uuid.UUID `json:"paymentId"`
	ReceivedOn  string    `json:"receivedOn" format:"date"`
	Method      string    `json:"method"`
	Reference   string    `json:"reference"`
	Amount      string    `json:"amount"`
	Unallocated string    `json:"unallocated" doc:"Credit left on this payment"`
}

// CurrencyCredit is a client's credit in one currency.
type CurrencyCredit struct {
	Currency string          `json:"currency"`
	Amount   string          `json:"amount"`
	Payments []CreditPayment `json:"payments" doc:"Payments the credit comes from, oldest first (the order it is applied in)"`
}

// ClientCredit is a client's credit in every currency they have some.
type ClientCredit struct {
	ClientID uuid.UUID        `json:"clientId"`
	Credits  []CurrencyCredit `json:"credits"`
}

// CreditForClient returns a client's credit per currency.
func (s *Service) CreditForClient(ctx context.Context, clientID uuid.UUID) (ClientCredit, error) {
	q := dbq.New(s.pool)
	if _, err := q.PaymentClient(ctx, clientID); errors.Is(err, pgx.ErrNoRows) {
		return ClientCredit{}, notFound("Client not found.")
	} else if err != nil {
		return ClientCredit{}, err
	}
	rows, err := q.ListClientCreditPayments(ctx, clientID)
	if err != nil {
		return ClientCredit{}, err
	}
	out := ClientCredit{ClientID: clientID, Credits: []CurrencyCredit{}}
	var sum decimal.Decimal
	for _, r := range rows {
		c := currencyOf(r.Currency)
		if n := len(out.Credits); n == 0 || out.Credits[n-1].Currency != c.Code {
			out.Credits = append(out.Credits, CurrencyCredit{Currency: c.Code, Payments: []CreditPayment{}})
			sum = decimal.Zero
		}
		cc := &out.Credits[len(out.Credits)-1]
		sum = sum.Add(r.Unallocated)
		cc.Amount = amountString(c, sum)
		cc.Payments = append(cc.Payments, CreditPayment{
			PaymentID: r.ID, ReceivedOn: dateString(r.ReceivedOn), Method: r.Method, Reference: r.Reference,
			Amount: amountString(c, r.Amount), Unallocated: amountString(c, r.Unallocated),
		})
	}
	return out, nil
}

// OpenInvoice is an issued invoice with something left to pay.
type OpenInvoice struct {
	ID         uuid.UUID `json:"id"`
	ClientID   uuid.UUID `json:"clientId"`
	ClientName string    `json:"clientName"`
	Number     string    `json:"number"`
	Currency   string    `json:"currency"`
	Total      string    `json:"total"`
	AmountPaid string    `json:"amountPaid"`
	Balance    string    `json:"balance"`
	DueDate    string    `json:"dueDate,omitempty" format:"date"`
}

// OpenInvoices lists issued invoices with a balance, soonest due first.
func (s *Service) OpenInvoices(ctx context.Context, clientID *uuid.UUID, currency string) ([]OpenInvoice, error) {
	p := dbq.ListOpenInvoicesParams{ClientID: clientID}
	if code := strings.TrimSpace(currency); code != "" {
		c, err := lookupCurrency("query.currency", code)
		if err != nil {
			return nil, err
		}
		p.Currency = &c.Code
	}
	rows, err := dbq.New(s.pool).ListOpenInvoices(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]OpenInvoice, 0, len(rows))
	for _, r := range rows {
		c := currencyOf(r.Currency)
		o := OpenInvoice{
			ID: r.ID, ClientID: r.ClientID, ClientName: r.ClientName, Number: deref(r.Number), Currency: c.Code,
			Total: amountString(c, r.Total), AmountPaid: amountString(c, r.AmountPaid), Balance: amountString(c, r.Total.Sub(r.AmountPaid)),
		}
		if r.DueDate != nil {
			o.DueDate = dateString(*r.DueDate)
		}
		out = append(out, o)
	}
	return out, nil
}
