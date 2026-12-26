package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/finance"
	"invoice-studio/api/internal/money"
)

// PaymentAllocationInput applies part of a payment to one invoice.
type PaymentAllocationInput struct {
	InvoiceID uuid.UUID `json:"invoiceId"`
	Amount    string    `json:"amount" example:"950.00" doc:"Decimal string in the payment's currency"`
}

// PaymentInput describes a payment to record.
type PaymentInput struct {
	ClientID   uuid.UUID `json:"clientId"`
	Currency   string    `json:"currency" example:"USD"`
	Amount     string    `json:"amount" example:"1000.00" doc:"Decimal string, more than zero"`
	ReceivedOn string    `json:"receivedOn" format:"date" example:"2027-01-15"`
	Method     string    `json:"method,omitempty" maxLength:"100" example:"Bank transfer"`
	Reference  string    `json:"reference,omitempty" maxLength:"200"`
	Notes      string    `json:"notes,omitempty" maxLength:"2000"`
	// InvoiceID is a shortcut for one allocation of min(amount, invoice balance).
	InvoiceID *uuid.UUID `json:"invoiceId,omitempty" doc:"Apply as much as the invoice's balance allows; the rest becomes client credit. Use instead of allocations."`
	// Allocations, when given, say exactly how much goes to which invoice.
	Allocations []PaymentAllocationInput `json:"allocations,omitempty" maxItems:"100" doc:"How much goes to which invoice. Whatever is not allocated becomes client credit."`
	DryRun      bool                     `json:"dryRun,omitempty" doc:"Check the payment and return what would be recorded, without saving anything"`
}

// Idempotency identifies a request that may be retried with the same key.
type Idempotency struct {
	Key         string
	Scope       string
	RequestHash string
}

// RecordResult is a recorded (or, for dry runs, checked) payment.
type RecordResult struct {
	Payment PaymentDetail
	// Replayed is true when the response is the stored result of an earlier
	// request with the same idempotency key.
	Replayed bool
}

// Record records a payment and its allocations. Anything not allocated becomes
// the client's credit. With idem set, a retry with the same key and request
// returns the first result instead of recording the payment again.
func (s *Service) Record(ctx context.Context, in PaymentInput, idem *Idempotency) (RecordResult, error) {
	if in.DryRun {
		idem = nil
	}
	res, err := s.record(ctx, in, idem)
	// Two requests with the same key at once: the second waits for the first
	// to commit, fails on the key's primary key, and then replays its result.
	if idem != nil && isUniqueViolation(err, "idempotency_keys_pkey") {
		res, err = s.record(ctx, in, idem)
	}
	return res, err
}

func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

func (s *Service) record(ctx context.Context, in PaymentInput, idem *Idempotency) (RecordResult, error) {
	var out RecordResult
	err := s.inTx(ctx, in.DryRun, func(q *dbq.Queries) error {
		if idem != nil {
			prev, err := q.GetIdempotencyKey(ctx, dbq.GetIdempotencyKeyParams{Scope: idem.Scope, Key: idem.Key})
			switch {
			case err == nil:
				if prev.RequestHash != idem.RequestHash {
					return invalid("header.Idempotency-Key", "This Idempotency-Key was already used for a different payment. Send a new key to record a new payment.")
				}
				out.Replayed = true
				return json.Unmarshal(prev.Response, &out.Payment)
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}

		p, err := recordTx(ctx, q, in)
		if err != nil {
			return err
		}
		out.Payment = p
		if idem != nil {
			raw, err := json.Marshal(p)
			if err != nil {
				return err
			}
			return q.SaveIdempotencyKey(ctx, dbq.SaveIdempotencyKeyParams{
				Key: idem.Key, Scope: idem.Scope, RequestHash: idem.RequestHash, Status: 201, Response: raw,
			})
		}
		return nil
	})
	return out, err
}

func recordTx(ctx context.Context, q *dbq.Queries, in PaymentInput) (PaymentDetail, error) {
	c, err := lookupCurrency("body.currency", in.Currency)
	if err != nil {
		return PaymentDetail{}, err
	}
	amount, err := parseAmount(c, "body.amount", in.Amount)
	if err != nil {
		return PaymentDetail{}, err
	}
	receivedOn, err := parseDate("body.receivedOn", in.ReceivedOn)
	if err != nil {
		return PaymentDetail{}, err
	}
	if in.InvoiceID != nil && len(in.Allocations) > 0 {
		return PaymentDetail{}, invalid("body.invoiceId", "Send either invoiceId or allocations, not both.")
	}
	if _, err := q.PaymentClient(ctx, in.ClientID); errors.Is(err, pgx.ErrNoRows) {
		return PaymentDetail{}, invalid("body.clientId", "Client not found. Pick an existing client.")
	} else if err != nil {
		return PaymentDetail{}, err
	}

	// Which invoices, and how much each (auto amounts are worked out once locked).
	type plan struct {
		invoiceID uuid.UUID
		amount    decimal.Decimal
		auto      bool
		field     string
	}
	var plans []plan
	if in.InvoiceID != nil {
		plans = append(plans, plan{invoiceID: *in.InvoiceID, auto: true, field: "body.invoiceId"})
	}
	seen := map[uuid.UUID]bool{}
	for i, a := range in.Allocations {
		field := fmt.Sprintf("body.allocations[%d]", i)
		if seen[a.InvoiceID] {
			return PaymentDetail{}, invalid(field+".invoiceId", "The same invoice appears twice. Combine its amounts into one allocation.")
		}
		seen[a.InvoiceID] = true
		amt, err := parseAmount(c, field+".amount", a.Amount)
		if err != nil {
			return PaymentDetail{}, err
		}
		plans = append(plans, plan{invoiceID: a.InvoiceID, amount: amt, field: field})
	}

	ids := make([]uuid.UUID, 0, len(plans))
	for _, p := range plans {
		ids = append(ids, p.invoiceID)
	}
	invoices, err := lockInvoices(ctx, q, ids)
	if err != nil {
		return PaymentDetail{}, err
	}
	total := decimal.Zero
	for i := range plans {
		p := &plans[i]
		field := p.field
		if !p.auto {
			field += ".invoiceId"
		}
		inv, ok := invoices[p.invoiceID]
		if !ok {
			return PaymentDetail{}, invalid(field, "Invoice not found. It may have been deleted.")
		}
		if err := checkInvoice(inv, in.ClientID, c, field); err != nil {
			return PaymentDetail{}, err
		}
		balance := balanceOf(inv)
		if p.auto {
			p.amount = decimal.Min(amount, balance)
		} else if p.amount.GreaterThan(balance) {
			return PaymentDetail{}, invalid(p.field+".amount", "%s has %s left to pay. Allocate at most that; the rest of the payment stays as client credit.", invoiceLabel(inv.Number), c.Format(balance))
		}
		total = total.Add(p.amount)
	}
	if total.GreaterThan(amount) {
		return PaymentDetail{}, invalid("body.allocations", "The allocations add up to %s, more than the payment of %s. Lower them so they fit within the payment.", c.Format(total), c.Format(amount))
	}

	pay, err := q.CreatePayment(ctx, dbq.CreatePaymentParams{
		ClientID:   in.ClientID,
		Currency:   c.Code,
		Amount:     amount,
		ReceivedOn: receivedOn,
		Method:     strings.TrimSpace(in.Method),
		Reference:  strings.TrimSpace(in.Reference),
		Notes:      strings.TrimSpace(in.Notes),
	})
	if err != nil {
		return PaymentDetail{}, err
	}
	allocs := []map[string]any{}
	for _, p := range plans {
		if p.amount.IsZero() {
			continue // auto allocation to an invoice that is already paid
		}
		a, err := q.CreateAllocation(ctx, dbq.CreateAllocationParams{PaymentID: pay.ID, InvoiceID: p.invoiceID, Amount: p.amount})
		if err != nil {
			return PaymentDetail{}, err
		}
		allocs = append(allocs, map[string]any{"allocationId": a.ID, "invoiceId": p.invoiceID, "amount": amountString(c, p.amount)})
	}
	if len(ids) > 0 {
		if err := q.RecomputeInvoicePaid(ctx, ids); err != nil {
			return PaymentDetail{}, err
		}
	}
	if err := audit(ctx, q, "payment.recorded", "payment", pay.ID, map[string]any{
		"clientId": in.ClientID, "currency": c.Code, "amount": amountString(c, amount), "allocations": allocs,
	}); err != nil {
		return PaymentDetail{}, err
	}
	return detail(ctx, q, pay.ID)
}

// lockOpenPayment locks a payment that is not voided.
func lockOpenPayment(ctx context.Context, q *dbq.Queries, id uuid.UUID) (dbq.Payment, error) {
	p, err := q.LockPayment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, notFound("Payment not found. It may have been removed.")
	}
	if err != nil {
		return p, err
	}
	if p.VoidedAt != nil {
		return p, conflict("This payment is voided, so it can't be changed.")
	}
	return p, nil
}

// Allocate applies unallocated credit of a payment to an invoice. With amount
// nil, as much as possible is applied: the smaller of the payment's credit and
// the invoice's balance.
func (s *Service) Allocate(ctx context.Context, paymentID, invoiceID uuid.UUID, amount *string) (PaymentDetail, error) {
	var out PaymentDetail
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		pay, err := lockOpenPayment(ctx, q, paymentID)
		if err != nil {
			return err
		}
		c := currencyOf(pay.Currency)
		allocated, err := allocatedTotal(ctx, q, pay.ID)
		if err != nil {
			return err
		}
		credit := pay.Amount.Sub(allocated)
		invoices, err := lockInvoices(ctx, q, []uuid.UUID{invoiceID})
		if err != nil {
			return err
		}
		inv, ok := invoices[invoiceID]
		if !ok {
			return invalid("body.invoiceId", "Invoice not found. It may have been deleted.")
		}
		if err := checkInvoice(inv, pay.ClientID, c, "body.invoiceId"); err != nil {
			return err
		}
		amt, err := allocationAmount(c, amount, credit, balanceOf(inv), invoiceLabel(inv.Number), "This payment")
		if err != nil {
			return err
		}
		a, err := q.CreateAllocation(ctx, dbq.CreateAllocationParams{PaymentID: pay.ID, InvoiceID: inv.ID, Amount: amt})
		if err != nil {
			return err
		}
		if err := q.RecomputeInvoicePaid(ctx, []uuid.UUID{inv.ID}); err != nil {
			return err
		}
		if err := audit(ctx, q, "payment.allocated", "payment", pay.ID, map[string]any{
			"allocationId": a.ID, "invoiceId": inv.ID, "amount": amountString(c, amt), "source": "payment",
		}); err != nil {
			return err
		}
		out, err = detail(ctx, q, pay.ID)
		return err
	})
	return out, err
}

// allocationAmount works out how much to allocate given the credit available
// and the invoice's balance. requested nil means as much as possible.
func allocationAmount(c money.Currency, requested *string, credit, balance decimal.Decimal, invoice, source string) (decimal.Decimal, error) {
	if !balance.IsPositive() {
		return decimal.Zero, invalid("body.invoiceId", "%s is already paid in full.", invoice)
	}
	if !credit.IsPositive() {
		return decimal.Zero, invalid("body.amount", "%s has no %s credit left to apply.", source, c.Code)
	}
	if requested == nil || strings.TrimSpace(*requested) == "" {
		return decimal.Min(credit, balance), nil
	}
	amt, err := parseAmount(c, "body.amount", *requested)
	if err != nil {
		return decimal.Zero, err
	}
	if amt.GreaterThan(credit) {
		return decimal.Zero, invalid("body.amount", "%s has %s of credit available. Apply at most that.", source, c.Format(credit))
	}
	if amt.GreaterThan(balance) {
		return decimal.Zero, invalid("body.amount", "%s has %s left to pay. Apply at most that.", invoice, c.Format(balance))
	}
	return amt, nil
}

// RemoveAllocation removes one allocation; its amount returns to the payment as credit.
func (s *Service) RemoveAllocation(ctx context.Context, paymentID, allocationID uuid.UUID) (PaymentDetail, error) {
	var out PaymentDetail
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		pay, err := lockOpenPayment(ctx, q, paymentID)
		if err != nil {
			return err
		}
		a, err := q.GetAllocation(ctx, dbq.GetAllocationParams{ID: allocationID, PaymentID: pay.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("PaymentAllocation not found on this payment. It may already have been removed.")
		}
		if err != nil {
			return err
		}
		if _, err := q.LockInvoices(ctx, []uuid.UUID{a.InvoiceID}); err != nil {
			return err
		}
		if err := q.DeleteAllocation(ctx, a.ID); err != nil {
			return err
		}
		if err := q.RecomputeInvoicePaid(ctx, []uuid.UUID{a.InvoiceID}); err != nil {
			return err
		}
		c := currencyOf(pay.Currency)
		if err := audit(ctx, q, "payment.allocation_removed", "payment", pay.ID, map[string]any{
			"allocationId": a.ID, "invoiceId": a.InvoiceID, "amount": amountString(c, a.Amount),
		}); err != nil {
			return err
		}
		out, err = detail(ctx, q, pay.ID)
		return err
	})
	return out, err
}

// PaymentUpdate holds the editable fields of a payment. Amount and currency can
// change only while nothing is allocated; leave them empty to keep them.
type PaymentUpdate struct {
	ReceivedOn string `json:"receivedOn" format:"date" example:"2027-01-15"`
	Method     string `json:"method" maxLength:"100"`
	Reference  string `json:"reference" maxLength:"200"`
	Notes      string `json:"notes" maxLength:"2000"`
	Amount     string `json:"amount,omitempty" doc:"New amount; only while nothing is allocated"`
	Currency   string `json:"currency,omitempty" doc:"New currency; only while nothing is allocated"`
}

// Update edits a payment that is not voided.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in PaymentUpdate) (PaymentDetail, error) {
	var out PaymentDetail
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		pay, err := lockOpenPayment(ctx, q, id)
		if err != nil {
			return err
		}
		receivedOn, err := parseDate("body.receivedOn", in.ReceivedOn)
		if err != nil {
			return err
		}
		c := currencyOf(pay.Currency)
		if strings.TrimSpace(in.Currency) != "" {
			if c, err = lookupCurrency("body.currency", in.Currency); err != nil {
				return err
			}
		}
		amount := pay.Amount
		if strings.TrimSpace(in.Amount) != "" {
			if amount, err = parseAmount(c, "body.amount", in.Amount); err != nil {
				return err
			}
		} else if !c.Round(amount).Equal(amount) {
			return invalid("body.amount", "The amount has more decimal places than %s allows. Enter the amount again.", c.Code)
		}
		if c.Code != currencyOf(pay.Currency).Code || !amount.Equal(pay.Amount) {
			allocated, err := allocatedTotal(ctx, q, pay.ID)
			if err != nil {
				return err
			}
			if !allocated.IsZero() {
				return conflict("This payment is applied to invoices, so its amount and currency can't change. Remove its allocations first, or void it and record it again.")
			}
		}
		if _, err := q.UpdatePayment(ctx, dbq.UpdatePaymentParams{
			ID: pay.ID, Currency: c.Code, Amount: amount, ReceivedOn: receivedOn,
			Method: strings.TrimSpace(in.Method), Reference: strings.TrimSpace(in.Reference), Notes: strings.TrimSpace(in.Notes),
		}); err != nil {
			return err
		}
		if err := audit(ctx, q, "payment.updated", "payment", pay.ID, map[string]any{
			"currency": c.Code, "amount": amountString(c, amount), "receivedOn": dateString(receivedOn),
		}); err != nil {
			return err
		}
		out, err = detail(ctx, q, pay.ID)
		return err
	})
	return out, err
}

// Void voids a payment and releases its allocations: the invoices it paid owe
// that money again. Its settlements (where it landed) are voided with it, with
// their transactions and FX differences. Everything stays on record.
func (s *Service) Void(ctx context.Context, id uuid.UUID, reason string) (PaymentDetail, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return PaymentDetail{}, invalid("body.reason", "Say why this payment is being voided, for example \"Payment bounced\".")
	}
	var out PaymentDetail
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		pay, err := lockOpenPayment(ctx, q, id)
		if err != nil {
			return err
		}
		allocs, err := q.ListPaymentAllocations(ctx, pay.ID)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(allocs))
		for _, a := range allocs {
			if !slices.Contains(ids, a.InvoiceID) {
				ids = append(ids, a.InvoiceID)
			}
		}
		if len(ids) > 0 {
			if _, err := q.LockInvoices(ctx, ids); err != nil {
				return err
			}
		}
		if _, err := q.VoidPayment(ctx, dbq.VoidPaymentParams{ID: pay.ID, VoidReason: reason}); err != nil {
			return err
		}
		if len(ids) > 0 {
			if err := q.RecomputeInvoicePaid(ctx, ids); err != nil {
				return err
			}
		}
		// Where it landed goes too: its settlements, their deposit and fee
		// transactions and FX differences, each with its own audit entry.
		settlements, err := finance.VoidPaymentSettlements(ctx, q, pay.ID, "Payment voided: "+reason)
		if err != nil {
			return err
		}
		if err := audit(ctx, q, "payment.voided", "payment", pay.ID, map[string]any{
			"reason": reason, "releasedInvoiceIds": ids, "voidedSettlements": settlements,
		}); err != nil {
			return err
		}
		out, err = detail(ctx, q, pay.ID)
		return err
	})
	return out, err
}

// ApplyCreditResult describes credit applied to an invoice.
type ApplyCreditResult struct {
	InvoiceID       uuid.UUID           `json:"invoiceId"`
	Currency        string              `json:"currency"`
	Applied         string              `json:"applied" example:"50.00" doc:"Total credit applied"`
	Allocations     []PaymentAllocation `json:"allocations" doc:"One per payment the credit was drawn from, oldest first"`
	AmountPaid      string              `json:"amountPaid"`
	Balance         string              `json:"balance" doc:"Left to pay on the invoice"`
	RemainingCredit string              `json:"remainingCredit" doc:"The client's credit in this currency afterwards"`
}

// ApplyCredit applies a client's credit in the invoice's currency to the
// invoice, drawing from the oldest payments first. With amount nil, as much as
// possible is applied.
func (s *Service) ApplyCredit(ctx context.Context, clientID, invoiceID uuid.UUID, amount *string) (ApplyCreditResult, error) {
	var out ApplyCreditResult
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		if _, err := q.PaymentClient(ctx, clientID); errors.Is(err, pgx.ErrNoRows) {
			return notFound("Client not found.")
		} else if err != nil {
			return err
		}
		peek, err := q.GetPaymentInvoice(ctx, invoiceID)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("body.invoiceId", "Invoice not found. It may have been deleted.")
		}
		if err != nil {
			return err
		}
		c := currencyOf(peek.Currency)

		// Payments first, then the invoice: the same lock order as every other change.
		pays, err := q.LockClientPayments(ctx, dbq.LockClientPaymentsParams{ClientID: clientID, Currency: c.Code})
		if err != nil {
			return err
		}
		payIDs := make([]uuid.UUID, 0, len(pays))
		for _, p := range pays {
			payIDs = append(payIDs, p.ID)
		}
		totals, err := q.PaymentAllocatedTotals(ctx, payIDs)
		if err != nil {
			return err
		}
		allocated := make(map[uuid.UUID]decimal.Decimal, len(totals))
		for _, t := range totals {
			allocated[t.PaymentID] = t.Allocated
		}
		credit := decimal.Zero
		for _, p := range pays {
			credit = credit.Add(p.Amount.Sub(allocated[p.ID]))
		}

		invoices, err := lockInvoices(ctx, q, []uuid.UUID{invoiceID})
		if err != nil {
			return err
		}
		inv := invoices[invoiceID]
		if err := checkInvoice(inv, clientID, c, "body.invoiceId"); err != nil {
			return err
		}
		want, err := allocationAmount(c, amount, credit, balanceOf(inv), invoiceLabel(inv.Number), "This client")
		if err != nil {
			return err
		}

		out = ApplyCreditResult{InvoiceID: inv.ID, Currency: c.Code, Allocations: []PaymentAllocation{}}
		left := want
		for _, p := range pays {
			if !left.IsPositive() {
				break
			}
			avail := p.Amount.Sub(allocated[p.ID])
			if !avail.IsPositive() {
				continue
			}
			take := decimal.Min(avail, left)
			a, err := q.CreateAllocation(ctx, dbq.CreateAllocationParams{PaymentID: p.ID, InvoiceID: inv.ID, Amount: take})
			if err != nil {
				return err
			}
			if err := audit(ctx, q, "payment.allocated", "payment", p.ID, map[string]any{
				"allocationId": a.ID, "invoiceId": inv.ID, "amount": amountString(c, take), "source": "credit",
			}); err != nil {
				return err
			}
			out.Allocations = append(out.Allocations, PaymentAllocation{
				ID: a.ID, PaymentID: p.ID, InvoiceID: inv.ID, InvoiceNumber: deref(inv.Number), InvoiceStatus: inv.Status,
				Currency: c.Code, Amount: amountString(c, take), CreatedAt: a.CreatedAt,
			})
			left = left.Sub(take)
		}
		if err := q.RecomputeInvoicePaid(ctx, []uuid.UUID{inv.ID}); err != nil {
			return err
		}
		paid := inv.AmountPaid.Add(want)
		out.Applied = amountString(c, want)
		out.AmountPaid = amountString(c, paid)
		out.Balance = amountString(c, inv.Total.Sub(paid))
		out.RemainingCredit = amountString(c, credit.Sub(want))
		return nil
	})
	return out, err
}
