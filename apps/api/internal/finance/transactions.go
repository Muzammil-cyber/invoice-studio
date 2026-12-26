package finance

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// Transaction kinds entered by hand. transfer and conversion transactions are
// made by transfers and conversions; settlements make deposits and fees.
var manualKinds = map[string]bool{"deposit": true, "withdrawal": true, "fee": true, "adjustment": true}

// FinanceTransaction is money in (positive) or out (negative) of one account.
type FinanceTransaction struct {
	ID                   uuid.UUID  `json:"id"`
	AccountID            uuid.UUID  `json:"accountId"`
	AccountName          string     `json:"accountName"`
	Currency             string     `json:"currency" doc:"The account's currency"`
	Kind                 string     `json:"kind" enum:"deposit,withdrawal,fee,adjustment,transfer,conversion"`
	OccurredOn           string     `json:"occurredOn" format:"date"`
	Amount               string     `json:"amount" example:"-25.00" doc:"Signed: money in is positive, money out negative"`
	Description          string     `json:"description"`
	Counterparty         string     `json:"counterparty"`
	Category             string     `json:"category"`
	PaymentID            *uuid.UUID `json:"paymentId,omitempty" doc:"The client payment this deposit or fee belongs to"`
	TransferID           *uuid.UUID `json:"transferId,omitempty"`
	ConversionID         *uuid.UUID `json:"conversionId,omitempty"`
	RelatedTransactionID *uuid.UUID `json:"relatedTransactionId,omitempty" doc:"For fees: the transaction the fee was charged on"`
	Editable             bool       `json:"editable" doc:"Entered by hand, so it can be edited or voided on its own"`
	Voided               bool       `json:"voided"`
	VoidedAt             *time.Time `json:"voidedAt,omitempty"`
	VoidReason           string     `json:"voidReason"`
	BalanceAfter         string     `json:"balanceAfter,omitempty" doc:"Account balance after this transaction (account lists only; empty for voided ones)"`
	Source               string     `json:"source" enum:"entered,import" doc:"entered: recorded in the app; import: a row of an imported bank statement"`
	Reference            string     `json:"reference" doc:"The statement's reference, for imported rows"`
	StatementBalance     string     `json:"statementBalance,omitempty" doc:"The running balance the statement showed after this row, when it had one"`
	BankImportID         *uuid.UUID `json:"bankImportId,omitempty"`
	Reconciled           bool       `json:"reconciled" doc:"Checked against the bank statement"`
	ReconciledAt         *time.Time `json:"reconciledAt,omitempty"`
	MatchedTransactionID *uuid.UUID `json:"matchedTransactionId,omitempty" doc:"For an imported row reconciled with a record already in the books: that record's transaction. The imported copy is voided so the money counts once."`
	CreatedAt            time.Time  `json:"createdAt"`
	UpdatedAt            time.Time  `json:"updatedAt"`
}

// FinanceTransactionInput records a transaction by hand.
type FinanceTransactionInput struct {
	AccountID            uuid.UUID  `json:"accountId"`
	Kind                 string     `json:"kind" enum:"deposit,withdrawal,fee,adjustment"`
	OccurredOn           string     `json:"occurredOn" format:"date"`
	Amount               string     `json:"amount" example:"-25.00" doc:"Signed decimal string in the account's currency: deposits positive, withdrawals and fees negative, adjustments either"`
	Description          string     `json:"description,omitempty" maxLength:"500"`
	Counterparty         string     `json:"counterparty,omitempty" maxLength:"200"`
	Category             string     `json:"category,omitempty" maxLength:"100"`
	RelatedTransactionID *uuid.UUID `json:"relatedTransactionId,omitempty" doc:"For a fee: the deposit, transfer or conversion transaction it was charged on (same account)"`
}

// FinanceTransactionUpdate edits a transaction entered by hand.
type FinanceTransactionUpdate struct {
	OccurredOn   string `json:"occurredOn" format:"date"`
	Amount       string `json:"amount" doc:"Signed decimal string in the account's currency"`
	Description  string `json:"description,omitempty" maxLength:"500"`
	Counterparty string `json:"counterparty,omitempty" maxLength:"200"`
	Category     string `json:"category,omitempty" maxLength:"100"`
}

// FinanceTransactionPage is one page of an account's transactions, newest first.
type FinanceTransactionPage struct {
	Items      []FinanceTransaction `json:"items"`
	NextCursor string               `json:"nextCursor" doc:"Pass as cursor to get the next page; empty on the last page"`
}

// FinanceTransactionDetail is a transaction with what it is linked to.
type FinanceTransactionDetail struct {
	FinanceTransaction
	Fees       []FinanceTransaction `json:"fees" doc:"Fee transactions charged on this one"`
	Transfer   *FinanceTransfer     `json:"transfer,omitempty"`
	Conversion *FinanceConversion   `json:"conversion,omitempty"`
	Settlement *FinanceSettlement   `json:"settlement,omitempty"`
	RawRow     *BankImportRawRow    `json:"rawRow,omitempty" doc:"For imported rows: the statement row exactly as it was in the file"`
	ExpenseID  *uuid.UUID           `json:"expenseId,omitempty" doc:"The expense this transaction paid, if linked"`
	MatchedBy  []FinanceTransaction `json:"matchedBy" doc:"Imported statement rows reconciled with this transaction"`
}

type txRow = dbq.FinanceGetTransactionRow

func toTransaction(r txRow) FinanceTransaction {
	c := currencyOf(r.AccountCurrency)
	t := FinanceTransaction{
		ID: r.ID, AccountID: r.AccountID, AccountName: r.AccountName, Currency: c.Code, Kind: r.Kind,
		OccurredOn: dateString(r.OccurredOn), Amount: amountString(c, r.Amount), Description: r.Description,
		Counterparty: r.Counterparty, Category: r.Category, PaymentID: r.PaymentID, TransferID: r.TransferID,
		ConversionID: r.ConversionID, RelatedTransactionID: r.RelatedTransactionID,
		Editable: isManual(r), Voided: r.VoidedAt != nil, VoidedAt: r.VoidedAt, VoidReason: r.VoidReason,
		Source: r.Source, Reference: r.Reference, BankImportID: r.BankImportID, Reconciled: r.ReconciledAt != nil,
		ReconciledAt: r.ReconciledAt, MatchedTransactionID: r.MatchedTransactionID,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.StatementBalance != nil {
		t.StatementBalance = amountString(c, *r.StatementBalance)
	}
	return t
}

func isManual(r txRow) bool {
	return manualKinds[r.Kind] && r.PaymentID == nil && r.TransferID == nil && r.ConversionID == nil
}

// checkSign enforces the sign rules for a kind.
func checkSign(kind, field string, amount decimal.Decimal) error {
	switch {
	case amount.IsZero():
		return invalid(field, "The amount can't be zero.")
	case kind == "deposit" && amount.IsNegative():
		return invalid(field, "A deposit is money in, so its amount is positive. Record money out as a withdrawal.")
	case (kind == "withdrawal" || kind == "fee") && amount.IsPositive():
		return invalid(field, "A %s is money out, so its amount is negative, for example -%s.", kind, amount.String())
	}
	return nil
}

// RecordTransactionResult is a recorded transaction.
type RecordTransactionResult struct {
	Transaction FinanceTransaction
	Replayed    bool
}

// RecordTransaction records a transaction entered by hand.
func (s *Service) RecordTransaction(ctx context.Context, in FinanceTransactionInput, idem *Idempotency) (RecordTransactionResult, error) {
	kind := strings.TrimSpace(in.Kind)
	if !manualKinds[kind] {
		return RecordTransactionResult{}, invalid("body.kind", "Pick deposit, withdrawal, fee or adjustment. Transfers, conversions and client payments have their own forms.")
	}
	on, err := parseDate("body.occurredOn", in.OccurredOn)
	if err != nil {
		return RecordTransactionResult{}, err
	}
	if in.RelatedTransactionID != nil && kind != "fee" {
		return RecordTransactionResult{}, invalid("body.relatedTransactionId", "Only fees can be linked to another transaction.")
	}
	t, replayed, err := idempotent(ctx, s, idem, false, func(q *dbq.Queries) (FinanceTransaction, error) {
		_, c, err := openAccount(ctx, q, in.AccountID, "body.accountId", "body.occurredOn", on)
		if err != nil {
			return FinanceTransaction{}, err
		}
		amount, err := parseSigned(c, "body.amount", in.Amount)
		if err != nil {
			return FinanceTransaction{}, err
		}
		if err := checkSign(kind, "body.amount", amount); err != nil {
			return FinanceTransaction{}, err
		}
		if in.RelatedTransactionID != nil {
			rel, err := q.FinanceGetTransaction(ctx, *in.RelatedTransactionID)
			if errors.Is(err, pgx.ErrNoRows) {
				return FinanceTransaction{}, invalid("body.relatedTransactionId", "The transaction this fee belongs to was not found.")
			}
			if err != nil {
				return FinanceTransaction{}, err
			}
			if rel.AccountID != in.AccountID || rel.VoidedAt != nil || rel.Kind == "fee" {
				return FinanceTransaction{}, invalid("body.relatedTransactionId", "Link a fee to a deposit, transfer or conversion on the same account that is not voided.")
			}
		}
		row, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
			AccountID: in.AccountID, Kind: kind, OccurredOn: on, Amount: amount,
			Description: strings.TrimSpace(in.Description), Counterparty: strings.TrimSpace(in.Counterparty),
			Category: strings.TrimSpace(in.Category), RelatedTransactionID: in.RelatedTransactionID,
		})
		if err != nil {
			return FinanceTransaction{}, err
		}
		if err := audit(ctx, q, "transaction.recorded", "transaction", row.ID, map[string]any{
			"accountId": in.AccountID, "kind": kind, "amount": amountString(c, amount), "currency": c.Code, "occurredOn": dateString(on),
		}); err != nil {
			return FinanceTransaction{}, err
		}
		return getTransaction(ctx, q, row.ID)
	})
	return RecordTransactionResult{Transaction: t, Replayed: replayed}, err
}

func getTransaction(ctx context.Context, q *dbq.Queries, id uuid.UUID) (FinanceTransaction, error) {
	r, err := q.FinanceGetTransaction(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return FinanceTransaction{}, notFound("Transaction not found. It may have been removed.")
	}
	if err != nil {
		return FinanceTransaction{}, err
	}
	return toTransaction(r), nil
}

// GetTransaction returns a transaction with its fees and the record that made it.
func (s *Service) GetTransaction(ctx context.Context, id uuid.UUID) (FinanceTransactionDetail, error) {
	q := dbq.New(s.pool)
	t, err := getTransaction(ctx, q, id)
	if err != nil {
		return FinanceTransactionDetail{}, err
	}
	out := FinanceTransactionDetail{FinanceTransaction: t, Fees: []FinanceTransaction{}, MatchedBy: []FinanceTransaction{}}
	if err := addReconDetail(ctx, q, &out); err != nil {
		return out, err
	}
	fees, err := q.FinanceLinkedTransactions(ctx, dbq.FinanceLinkedTransactionsParams{RelatedID: &id})
	if err != nil {
		return out, err
	}
	for _, f := range fees {
		out.Fees = append(out.Fees, toTransaction(txRow(f)))
	}
	if t.TransferID != nil {
		tr, err := getTransfer(ctx, q, *t.TransferID)
		if err != nil {
			return out, err
		}
		out.Transfer = &tr
	}
	if t.ConversionID != nil {
		cv, err := getConversion(ctx, q, *t.ConversionID)
		if err != nil {
			return out, err
		}
		out.Conversion = &cv
	}
	if t.PaymentID != nil {
		sid, err := q.FinanceSettlementByTransaction(ctx, id)
		if err == nil {
			st, err := getSettlement(ctx, q, sid)
			if err != nil {
				return out, err
			}
			out.Settlement = &st
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return out, err
		}
	}
	return out, nil
}

// TransactionFilter selects an account's transactions.
type TransactionFilter struct {
	From, To      string
	IncludeVoided bool
	Cursor        string
	Limit         int
}

// ListAccountTransactions returns an account's transactions newest first, each
// with the balance after it.
func (s *Service) ListAccountTransactions(ctx context.Context, accountID uuid.UUID, f TransactionFilter) (FinanceTransactionPage, error) {
	q := dbq.New(s.pool)
	acct, err := q.FinanceGetAccount(ctx, accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return FinanceTransactionPage{}, notFound("Account not found. It may have been removed.")
	}
	if err != nil {
		return FinanceTransactionPage{}, err
	}
	limit := pageLimit(f.Limit)
	p := dbq.FinanceListAccountTransactionsParams{AccountID: accountID, IncludeVoided: f.IncludeVoided, RowLimit: int32(limit + 1)} //nolint:gosec // at most 201
	if f.From != "" {
		t, err := parseDate("query.from", f.From)
		if err != nil {
			return FinanceTransactionPage{}, err
		}
		p.FromDate = &t
	}
	if f.To != "" {
		t, err := parseDate("query.to", f.To)
		if err != nil {
			return FinanceTransactionPage{}, err
		}
		p.ToDate = &t
	}
	if f.Cursor != "" {
		on, at, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return FinanceTransactionPage{}, invalid("query.cursor", "This page link has expired. Start again from the first page.")
		}
		p.CursorOn, p.CursorAt, p.CursorID = &on, &at, &id
	}
	rows, err := q.FinanceListAccountTransactions(ctx, p)
	if err != nil {
		return FinanceTransactionPage{}, err
	}
	out := FinanceTransactionPage{Items: make([]FinanceTransaction, 0, len(rows))}
	if len(rows) == 0 {
		return out, nil
	}
	// Running balance: the balance now, minus everything newer than the first row.
	c := currencyOf(acct.Currency)
	newer, err := q.FinanceSumNewerTransactions(ctx, dbq.FinanceSumNewerTransactionsParams{
		AccountID: accountID, OnDate: rows[0].OccurredOn, At: rows[0].CreatedAt, ID: rows[0].ID,
	})
	if err != nil {
		return FinanceTransactionPage{}, err
	}
	running := money.Balance(c, acct.OpeningBalance, acct.TransactionsTotal, newer.Neg())
	for i, r := range rows {
		if i == limit {
			last := rows[limit-1]
			out.NextCursor = encodeCursor(last.OccurredOn, last.CreatedAt, last.ID)
			break
		}
		t := toTransaction(txRow(r))
		if r.VoidedAt == nil {
			t.BalanceAfter = amountString(c, running)
			running = money.Balance(c, running, r.Amount.Neg())
		}
		out.Items = append(out.Items, t)
	}
	return out, nil
}

// UpdateTransaction edits a transaction entered by hand.
func (s *Service) UpdateTransaction(ctx context.Context, id uuid.UUID, in FinanceTransactionUpdate) (FinanceTransaction, error) {
	on, err := parseDate("body.occurredOn", in.OccurredOn)
	if err != nil {
		return FinanceTransaction{}, err
	}
	var out FinanceTransaction
	err = s.inTx(ctx, false, func(q *dbq.Queries) error {
		cur, err := lockManual(ctx, q, id, "edited")
		if err != nil {
			return err
		}
		_, c, err := openAccount(ctx, q, cur.AccountID, "body.accountId", "body.occurredOn", on)
		if err != nil {
			return err
		}
		amount, err := parseSigned(c, "body.amount", in.Amount)
		if err != nil {
			return err
		}
		if err := checkSign(cur.Kind, "body.amount", amount); err != nil {
			return err
		}
		if _, err := q.FinanceUpdateTransaction(ctx, dbq.FinanceUpdateTransactionParams{
			ID: id, OccurredOn: on, Amount: amount, Description: strings.TrimSpace(in.Description),
			Counterparty: strings.TrimSpace(in.Counterparty), Category: strings.TrimSpace(in.Category),
		}); err != nil {
			return err
		}
		if err := audit(ctx, q, "transaction.updated", "transaction", id, map[string]any{
			"before": map[string]any{"amount": amountString(c, cur.Amount), "occurredOn": dateString(cur.OccurredOn), "description": cur.Description},
			"after":  map[string]any{"amount": amountString(c, amount), "occurredOn": dateString(on), "description": strings.TrimSpace(in.Description)},
		}); err != nil {
			return err
		}
		out, err = getTransaction(ctx, q, id)
		return err
	})
	return out, err
}

// lockManual locks a transaction that may be changed on its own.
func lockManual(ctx context.Context, q *dbq.Queries, id uuid.UUID, verb string) (dbq.Transaction, error) {
	cur, err := q.FinanceLockTransaction(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return cur, notFound("Transaction not found. It may have been removed.")
	}
	if err != nil {
		return cur, err
	}
	switch {
	case cur.VoidedAt != nil:
		return cur, conflict("This transaction is voided, so it can't be %s.", verb)
	case cur.TransferID != nil:
		return cur, conflict("This transaction belongs to a transfer. Void the transfer instead; it voids all of its transactions together.")
	case cur.ConversionID != nil:
		return cur, conflict("This transaction belongs to a currency conversion. Void the conversion instead; it voids all of its transactions together.")
	case cur.PaymentID != nil:
		return cur, conflict("This transaction records where a client payment landed. Void that settlement from the payment instead.")
	}
	return cur, nil
}

// VoidTransaction voids a transaction entered by hand, and any fees charged on it.
func (s *Service) VoidTransaction(ctx context.Context, id uuid.UUID, reason string) (FinanceTransaction, error) {
	var out FinanceTransaction
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		cur, err := lockManual(ctx, q, id, "voided")
		if err != nil {
			return err
		}
		ids := []uuid.UUID{id}
		fees, err := q.FinanceLinkedTransactions(ctx, dbq.FinanceLinkedTransactionsParams{RelatedID: &id})
		if err != nil {
			return err
		}
		for _, f := range fees {
			ids = append(ids, f.ID)
		}
		reason = strings.TrimSpace(reason)
		if err := voidTransactions(ctx, q, ids, reason); err != nil {
			return err
		}
		if err := audit(ctx, q, "transaction.voided", "transaction", id, map[string]any{"reason": reason, "accountId": cur.AccountID, "voidedFees": len(ids) - 1}); err != nil {
			return err
		}
		out, err = getTransaction(ctx, q, id)
		return err
	})
	return out, err
}
