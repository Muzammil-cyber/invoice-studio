// Package payments records money received from clients and applies it to
// issued invoices through allocations. Whatever part of a payment is not
// allocated is the client's credit in that currency; credit is never stored on
// its own, it is always payments − allocations (see docs/financial-rules.md).
//
// Every change runs in one transaction that locks the payment row(s) first and
// then the invoice rows in id order, and recomputes invoices.amount_paid from
// the allocations of payments that are not voided. That keeps concurrent
// requests from taking an invoice past its total.
package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// Service records payments and allocations.
type Service struct {
	pool *pgxpool.Pool
}

// New returns a Service using pool.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// ErrorKind classifies an Error so the HTTP layer can pick a status code.
type ErrorKind int

const (
	// NotFound: the payment, allocation, client or invoice in the path does not exist.
	NotFound ErrorKind = iota + 1
	// Invalid: the request breaks a rule (field says which part, if any).
	Invalid
	// Conflict: the request is fine but the record's state does not allow it
	// (for example, the payment is voided).
	Conflict
)

// Error is a user-facing problem with a request.
type Error struct {
	Kind ErrorKind
	// Field is the request location, e.g. "body.allocations[0].amount", or "".
	Field   string
	Message string
}

func (e *Error) Error() string { return e.Message }

func notFound(format string, args ...any) error {
	return &Error{Kind: NotFound, Message: fmt.Sprintf(format, args...)}
}

func invalid(field, format string, args ...any) error {
	return &Error{Kind: Invalid, Field: field, Message: fmt.Sprintf(format, args...)}
}

func conflict(format string, args ...any) error {
	return &Error{Kind: Conflict, Message: fmt.Sprintf(format, args...)}
}

// Payment is a payment as returned by the API. Amounts are decimal strings in
// the payment's currency.
type Payment struct {
	ID          uuid.UUID  `json:"id"`
	ClientID    uuid.UUID  `json:"clientId"`
	ClientName  string     `json:"clientName"`
	Currency    string     `json:"currency" example:"USD"`
	Amount      string     `json:"amount" example:"1000.00"`
	Allocated   string     `json:"allocated" example:"950.00" doc:"Applied to invoices. 0 once the payment is voided."`
	Unallocated string     `json:"unallocated" example:"50.00" doc:"Left on this payment as client credit. 0 once the payment is voided."`
	ReceivedOn  string     `json:"receivedOn" format:"date" example:"2027-01-15"`
	Method      string     `json:"method" example:"Bank transfer"`
	Reference   string     `json:"reference"`
	Notes       string     `json:"notes"`
	Status      string     `json:"status" enum:"unallocated,partial,allocated,voided"`
	VoidedAt    *time.Time `json:"voidedAt,omitempty"`
	VoidReason  string     `json:"voidReason"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// PaymentAllocation is part of a payment applied to one invoice.
type PaymentAllocation struct {
	ID            uuid.UUID `json:"id"`
	PaymentID     uuid.UUID `json:"paymentId"`
	InvoiceID     uuid.UUID `json:"invoiceId"`
	InvoiceNumber string    `json:"invoiceNumber" example:"INV-2027-001"`
	InvoiceStatus string    `json:"invoiceStatus" enum:"draft,issued,void"`
	Currency      string    `json:"currency"`
	Amount        string    `json:"amount" example:"950.00"`
	Released      bool      `json:"released" doc:"The payment was voided, so this no longer counts towards the invoice"`
	CreatedAt     time.Time `json:"createdAt"`
}

// PaymentDetail is a payment with its allocations.
type PaymentDetail struct {
	Payment
	Allocations []PaymentAllocation `json:"allocations"`
}

// amountString formats a stored amount with the currency's minor units.
func amountString(c money.Currency, d decimal.Decimal) string {
	return c.Round(d).StringFixed(c.MinorUnits)
}

func dateString(t time.Time) string { return t.Format(time.DateOnly) }

func currencyOf(code string) money.Currency {
	c, err := money.Lookup(code)
	if err != nil {
		// Stored codes were validated on the way in; fall back to 2 digits for
		// anything removed from the list since.
		return money.Currency{Code: strings.TrimSpace(code), MinorUnits: 2}
	}
	return c
}

// lookupCurrency validates a currency from a request.
func lookupCurrency(field, code string) (money.Currency, error) {
	c, err := money.Lookup(code)
	if err != nil {
		return money.Currency{}, invalid(field, "%q is not a supported currency. Pick one from the currency list.", code)
	}
	return c, nil
}

// maxAmount keeps amounts well inside numeric(20,4).
var maxAmount = decimal.New(1, 15)

// parseAmount parses a positive amount that fits the currency's minor units.
func parseAmount(c money.Currency, field, s string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil {
		return decimal.Zero, invalid(field, "Enter the amount as a number, for example 950.00.")
	}
	if !d.IsPositive() {
		return decimal.Zero, invalid(field, "The amount must be more than zero.")
	}
	if !c.Round(d).Equal(d) {
		if c.MinorUnits == 0 {
			return decimal.Zero, invalid(field, "%s amounts are whole numbers. Remove the decimal places.", c.Code)
		}
		return decimal.Zero, invalid(field, "%s amounts have at most %d decimal places.", c.Code, c.MinorUnits)
	}
	if d.GreaterThanOrEqual(maxAmount) {
		return decimal.Zero, invalid(field, "The amount is too large.")
	}
	return d, nil
}

func parseDate(field, s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, invalid(field, "Enter the date as YYYY-MM-DD.")
	}
	return t, nil
}

func invoiceLabel(number *string) string {
	if number == nil || *number == "" {
		return "This invoice"
	}
	return *number
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func status(voided bool, allocated, amount decimal.Decimal) string {
	switch {
	case voided:
		return "voided"
	case allocated.IsZero():
		return "unallocated"
	case allocated.LessThan(amount):
		return "partial"
	default:
		return "allocated"
	}
}

func toPayment(r dbq.GetPaymentRowRow) Payment {
	c := currencyOf(r.Currency)
	allocated := r.Allocated
	unallocated := r.Amount.Sub(r.Allocated)
	if r.VoidedAt != nil {
		allocated, unallocated = decimal.Zero, decimal.Zero
	}
	return Payment{
		ID:          r.ID,
		ClientID:    r.ClientID,
		ClientName:  r.ClientName,
		Currency:    c.Code,
		Amount:      amountString(c, r.Amount),
		Allocated:   amountString(c, allocated),
		Unallocated: amountString(c, unallocated),
		ReceivedOn:  dateString(r.ReceivedOn),
		Method:      r.Method,
		Reference:   r.Reference,
		Notes:       r.Notes,
		Status:      status(r.VoidedAt != nil, r.Allocated, r.Amount),
		VoidedAt:    r.VoidedAt,
		VoidReason:  r.VoidReason,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}

// detail loads a payment and its allocations with q (inside or outside a transaction).
func detail(ctx context.Context, q *dbq.Queries, id uuid.UUID) (PaymentDetail, error) {
	row, err := q.GetPaymentRow(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return PaymentDetail{}, notFound("Payment not found. It may have been removed.")
	}
	if err != nil {
		return PaymentDetail{}, err
	}
	allocs, err := q.ListPaymentAllocations(ctx, id)
	if err != nil {
		return PaymentDetail{}, err
	}
	c := currencyOf(row.Currency)
	out := PaymentDetail{Payment: toPayment(row), Allocations: make([]PaymentAllocation, 0, len(allocs))}
	for _, a := range allocs {
		out.Allocations = append(out.Allocations, PaymentAllocation{
			ID:            a.ID,
			PaymentID:     a.PaymentID,
			InvoiceID:     a.InvoiceID,
			InvoiceNumber: deref(a.InvoiceNumber),
			InvoiceStatus: a.InvoiceStatus,
			Currency:      c.Code,
			Amount:        amountString(c, a.Amount),
			Released:      row.VoidedAt != nil,
			CreatedAt:     a.CreatedAt,
		})
	}
	return out, nil
}

func audit(ctx context.Context, q *dbq.Queries, action, entityType string, id uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.AddPaymentAudit(ctx, dbq.AddPaymentAuditParams{Action: action, EntityType: entityType, EntityID: &id, Data: raw})
}

// inTx runs fn in a transaction. With dryRun the work is rolled back after fn succeeds.
func (s *Service) inTx(ctx context.Context, dryRun bool, fn func(q *dbq.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(dbq.New(tx)); err != nil {
		return err
	}
	if dryRun {
		return nil
	}
	return tx.Commit(ctx)
}

// lockedInvoice is an invoice row locked for update.
type lockedInvoice = dbq.LockInvoicesRow

func balanceOf(inv lockedInvoice) decimal.Decimal { return inv.Total.Sub(inv.AmountPaid) }

// checkInvoice validates that a locked invoice can take an allocation from a
// payment of clientID in currency c.
func checkInvoice(inv lockedInvoice, clientID uuid.UUID, c money.Currency, field string) error {
	label := invoiceLabel(inv.Number)
	if inv.ClientID != clientID {
		return invalid(field, "%s belongs to a different client. Payments can only be applied to the paying client's invoices.", label)
	}
	switch inv.Status {
	case "draft":
		return invalid(field, "This invoice is still a draft. Issue it before applying payments to it.")
	case "void":
		return invalid(field, "%s is void, so payments can't be applied to it.", label)
	}
	if strings.TrimSpace(inv.Currency) != c.Code {
		return invalid(field, "%s is in %s but the payment is in %s. Payments can only be applied to invoices in the same currency.", label, strings.TrimSpace(inv.Currency), c.Code)
	}
	return nil
}

func lockInvoices(ctx context.Context, q *dbq.Queries, ids []uuid.UUID) (map[uuid.UUID]lockedInvoice, error) {
	rows, err := q.LockInvoices(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]lockedInvoice, len(rows))
	for _, r := range rows {
		out[r.ID] = r
	}
	return out, nil
}

// allocatedTotal returns how much of a payment is allocated.
func allocatedTotal(ctx context.Context, q *dbq.Queries, paymentID uuid.UUID) (decimal.Decimal, error) {
	rows, err := q.PaymentAllocatedTotals(ctx, []uuid.UUID{paymentID})
	if err != nil || len(rows) == 0 {
		return decimal.Zero, err
	}
	return rows[0].Allocated, nil
}
