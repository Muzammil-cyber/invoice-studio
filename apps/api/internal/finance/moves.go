package finance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/fx"
	"invoice-studio/api/internal/money"
)

// FinanceTransfer moves money between two of the owner's accounts.
type FinanceTransfer struct {
	ID              uuid.UUID            `json:"id"`
	FromAccountID   uuid.UUID            `json:"fromAccountId"`
	FromAccountName string               `json:"fromAccountName"`
	FromCurrency    string               `json:"fromCurrency"`
	ToAccountID     uuid.UUID            `json:"toAccountId"`
	ToAccountName   string               `json:"toAccountName"`
	ToCurrency      string               `json:"toCurrency"`
	AmountOut       string               `json:"amountOut" doc:"Taken from the source account, in its currency"`
	AmountIn        string               `json:"amountIn" doc:"Added to the destination account, in its currency"`
	Fee             string               `json:"fee" doc:"Charged on the source account, in its currency; its own fee transaction"`
	Rate            string               `json:"rate,omitempty" doc:"amountIn ÷ amountOut when the currencies differ"`
	OccurredOn      string               `json:"occurredOn" format:"date"`
	Description     string               `json:"description"`
	Voided          bool                 `json:"voided"`
	VoidedAt        *time.Time           `json:"voidedAt,omitempty"`
	VoidReason      string               `json:"voidReason"`
	Transactions    []FinanceTransaction `json:"transactions"`
	CreatedAt       time.Time            `json:"createdAt"`
}

// FinanceTransferInput records a transfer.
type FinanceTransferInput struct {
	FromAccountID uuid.UUID `json:"fromAccountId"`
	ToAccountID   uuid.UUID `json:"toAccountId"`
	AmountOut     string    `json:"amountOut" example:"500.00" doc:"Decimal string in the source account's currency"`
	AmountIn      string    `json:"amountIn,omitempty" doc:"Decimal string in the destination account's currency. Required when the currencies differ; defaults to amountOut when they match."`
	Fee           string    `json:"fee,omitempty" doc:"Decimal string in the source account's currency"`
	OccurredOn    string    `json:"occurredOn" format:"date"`
	Description   string    `json:"description,omitempty" maxLength:"500"`
}

// FinanceConversion exchanges one currency for another between two accounts.
type FinanceConversion struct {
	ID                  uuid.UUID            `json:"id"`
	FromAccountID       uuid.UUID            `json:"fromAccountId"`
	FromAccountName     string               `json:"fromAccountName"`
	ToAccountID         uuid.UUID            `json:"toAccountId"`
	ToAccountName       string               `json:"toAccountName"`
	SourceCurrency      string               `json:"sourceCurrency" example:"USD"`
	SourceAmount        string               `json:"sourceAmount" example:"400.00"`
	DestinationCurrency string               `json:"destinationCurrency" example:"EUR"`
	DestinationAmount   string               `json:"destinationAmount" example:"368.40"`
	Rate                string               `json:"rate" example:"0.921" doc:"Actual rate: destination ÷ source"`
	Fee                 string               `json:"fee" doc:"In the source currency; its own fee transaction"`
	OccurredOn          string               `json:"occurredOn" format:"date"`
	Description         string               `json:"description"`
	Voided              bool                 `json:"voided"`
	VoidedAt            *time.Time           `json:"voidedAt,omitempty"`
	VoidReason          string               `json:"voidReason"`
	Transactions        []FinanceTransaction `json:"transactions"`
	CreatedAt           time.Time            `json:"createdAt"`
}

// FinanceConversionInput records a conversion. Give the destination amount or the rate.
type FinanceConversionInput struct {
	FromAccountID     uuid.UUID `json:"fromAccountId"`
	ToAccountID       uuid.UUID `json:"toAccountId"`
	SourceAmount      string    `json:"sourceAmount" doc:"Decimal string in the source account's currency"`
	DestinationAmount string    `json:"destinationAmount,omitempty" doc:"Decimal string in the destination account's currency"`
	Rate              string    `json:"rate,omitempty" doc:"1 source = rate destination. Used when destinationAmount is left out."`
	Fee               string    `json:"fee,omitempty" doc:"Decimal string in the source account's currency"`
	OccurredOn        string    `json:"occurredOn" format:"date"`
	Description       string    `json:"description,omitempty" maxLength:"500"`
	DryRun            bool      `json:"dryRun,omitempty" doc:"Work out the conversion without saving it"`
}

// shareBoth shares two accounts in id order (so concurrent requests never deadlock).
func shareBoth(ctx context.Context, q *dbq.Queries, from, to uuid.UUID, on time.Time) (dbq.FinancialAccount, money.Currency, dbq.FinancialAccount, money.Currency, error) {
	if from == to {
		return dbq.FinancialAccount{}, money.Currency{}, dbq.FinancialAccount{}, money.Currency{}, invalid("body.toAccountId", "Pick two different accounts.")
	}
	type res struct {
		a dbq.FinancialAccount
		c money.Currency
	}
	open := func(id uuid.UUID, field string) (res, error) {
		a, c, err := openAccount(ctx, q, id, field, "body.occurredOn", on)
		return res{a, c}, err
	}
	var f, t res
	var err error
	if bytes.Compare(from[:], to[:]) < 0 {
		if f, err = open(from, "body.fromAccountId"); err == nil {
			t, err = open(to, "body.toAccountId")
		}
	} else {
		if t, err = open(to, "body.toAccountId"); err == nil {
			f, err = open(from, "body.fromAccountId")
		}
	}
	return f.a, f.c, t.a, t.c, err
}

// RecordTransferResult is a recorded transfer.
type RecordTransferResult struct {
	Transfer FinanceTransfer
	Replayed bool
}

// RecordTransfer moves money between two accounts: a transfer transaction out
// of one, a transfer transaction into the other, and a fee transaction if any.
func (s *Service) RecordTransfer(ctx context.Context, in FinanceTransferInput, idem *Idempotency) (RecordTransferResult, error) {
	on, err := parseDate("body.occurredOn", in.OccurredOn)
	if err != nil {
		return RecordTransferResult{}, err
	}
	tr, replayed, err := idempotent(ctx, s, idem, false, func(q *dbq.Queries) (FinanceTransfer, error) {
		from, fc, to, tc, err := shareBoth(ctx, q, in.FromAccountID, in.ToAccountID, on)
		if err != nil {
			return FinanceTransfer{}, err
		}
		out, err := parsePositive(fc, "body.amountOut", in.AmountOut)
		if err != nil {
			return FinanceTransfer{}, err
		}
		var amountIn decimal.Decimal
		switch {
		case strings.TrimSpace(in.AmountIn) != "":
			if amountIn, err = parsePositive(tc, "body.amountIn", in.AmountIn); err != nil {
				return FinanceTransfer{}, err
			}
			if fc.Code == tc.Code && !amountIn.Equal(out) {
				return FinanceTransfer{}, invalid("body.amountIn", "Both accounts are in %s, so the amount in must equal the amount out. Record any charge as the fee.", fc.Code)
			}
		case fc.Code == tc.Code:
			amountIn = out
		default:
			return FinanceTransfer{}, invalid("body.amountIn", "The accounts are in %s and %s. Enter how much arrived in %s.", fc.Code, tc.Code, tc.Code)
		}
		fee, err := parseFee(fc, "body.fee", in.Fee)
		if err != nil {
			return FinanceTransfer{}, err
		}
		desc := strings.TrimSpace(in.Description)
		row, err := q.FinanceCreateTransfer(ctx, dbq.FinanceCreateTransferParams{
			FromAccountID: from.ID, ToAccountID: to.ID, AmountOut: out, AmountIn: amountIn, Fee: fee, OccurredOn: on, Description: desc,
		})
		if err != nil {
			return FinanceTransfer{}, err
		}
		outTx, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
			AccountID: from.ID, Kind: "transfer", OccurredOn: on, Amount: out.Neg(), Description: orDefault(desc, "Transfer to "+to.Name),
			Counterparty: to.Name, TransferID: &row.ID,
		})
		if err != nil {
			return FinanceTransfer{}, err
		}
		if _, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
			AccountID: to.ID, Kind: "transfer", OccurredOn: on, Amount: amountIn, Description: orDefault(desc, "Transfer from "+from.Name),
			Counterparty: from.Name, TransferID: &row.ID,
		}); err != nil {
			return FinanceTransfer{}, err
		}
		if fee.IsPositive() {
			if _, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
				AccountID: from.ID, Kind: "fee", OccurredOn: on, Amount: fee.Neg(), Description: "Transfer fee",
				Category: "Fees", TransferID: &row.ID, RelatedTransactionID: &outTx.ID,
			}); err != nil {
				return FinanceTransfer{}, err
			}
		}
		if err := audit(ctx, q, "transfer.recorded", "transfer", row.ID, map[string]any{
			"from": from.ID, "to": to.ID, "amountOut": amountString(fc, out), "amountIn": amountString(tc, amountIn), "fee": amountString(fc, fee),
		}); err != nil {
			return FinanceTransfer{}, err
		}
		return getTransfer(ctx, q, row.ID)
	})
	return RecordTransferResult{Transfer: tr, Replayed: replayed}, err
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func linked(ctx context.Context, q *dbq.Queries, p dbq.FinanceLinkedTransactionsParams) ([]FinanceTransaction, error) {
	rows, err := q.FinanceLinkedTransactions(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]FinanceTransaction, 0, len(rows))
	for _, r := range rows {
		out = append(out, toTransaction(txRow(r)))
	}
	return out, nil
}

func getTransfer(ctx context.Context, q *dbq.Queries, id uuid.UUID) (FinanceTransfer, error) {
	r, err := q.FinanceGetTransfer(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return FinanceTransfer{}, notFound("Transfer not found. It may have been removed.")
	}
	if err != nil {
		return FinanceTransfer{}, err
	}
	fc, tc := currencyOf(r.FromCurrency), currencyOf(r.ToCurrency)
	out := FinanceTransfer{
		ID: r.ID, FromAccountID: r.FromAccountID, FromAccountName: r.FromAccountName, FromCurrency: fc.Code,
		ToAccountID: r.ToAccountID, ToAccountName: r.ToAccountName, ToCurrency: tc.Code,
		AmountOut: amountString(fc, r.AmountOut), AmountIn: amountString(tc, r.AmountIn), Fee: amountString(fc, r.Fee),
		OccurredOn: dateString(r.OccurredOn), Description: r.Description, Voided: r.VoidedAt != nil, VoidedAt: r.VoidedAt,
		VoidReason: r.VoidReason, CreatedAt: r.CreatedAt,
	}
	if fc.Code != tc.Code {
		if rate, err := money.ImpliedRate(r.AmountOut, r.AmountIn); err == nil {
			out.Rate = fx.RateString(rate)
		}
	}
	out.Transactions, err = linked(ctx, q, dbq.FinanceLinkedTransactionsParams{TransferID: &id})
	return out, err
}

// GetTransfer returns a transfer with its transactions.
func (s *Service) GetTransfer(ctx context.Context, id uuid.UUID) (FinanceTransfer, error) {
	return getTransfer(ctx, dbq.New(s.pool), id)
}

// VoidTransfer voids a transfer and all of its transactions.
func (s *Service) VoidTransfer(ctx context.Context, id uuid.UUID, reason string) (FinanceTransfer, error) {
	var out FinanceTransfer
	reason = strings.TrimSpace(reason)
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		if _, err := q.FinanceVoidTransfer(ctx, dbq.FinanceVoidTransferParams{ID: id, VoidReason: reason}); errors.Is(err, pgx.ErrNoRows) {
			if _, err := getTransfer(ctx, q, id); err != nil {
				return err
			}
			return conflict("This transfer is already voided.")
		} else if err != nil {
			return err
		}
		if err := voidLinked(ctx, q, dbq.FinanceLinkedTransactionsParams{TransferID: &id}, reason); err != nil {
			return err
		}
		if err := audit(ctx, q, "transfer.voided", "transfer", id, map[string]any{"reason": reason}); err != nil {
			return err
		}
		var err error
		out, err = getTransfer(ctx, q, id)
		return err
	})
	return out, err
}

func voidLinked(ctx context.Context, q *dbq.Queries, p dbq.FinanceLinkedTransactionsParams, reason string) error {
	rows, err := q.FinanceLinkedTransactions(ctx, p)
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return voidTransactions(ctx, q, ids, reason)
}

// RecordConversionResult is a recorded (or, for dry runs, worked-out) conversion.
type RecordConversionResult struct {
	Conversion FinanceConversion
	Replayed   bool
}

// RecordConversion exchanges currency between two accounts: a conversion
// transaction out of the source, one into the destination, and a fee
// transaction if any.
func (s *Service) RecordConversion(ctx context.Context, in FinanceConversionInput, idem *Idempotency) (RecordConversionResult, error) {
	on, err := parseDate("body.occurredOn", in.OccurredOn)
	if err != nil {
		return RecordConversionResult{}, err
	}
	cv, replayed, err := idempotent(ctx, s, idem, in.DryRun, func(q *dbq.Queries) (FinanceConversion, error) {
		from, fc, to, tc, err := shareBoth(ctx, q, in.FromAccountID, in.ToAccountID, on)
		if err != nil {
			return FinanceConversion{}, err
		}
		if fc.Code == tc.Code {
			return FinanceConversion{}, invalid("body.toAccountId", "Both accounts are in %s. Use a transfer to move money between accounts in the same currency.", fc.Code)
		}
		src, err := parsePositive(fc, "body.sourceAmount", in.SourceAmount)
		if err != nil {
			return FinanceConversion{}, err
		}
		var dst decimal.Decimal
		hasDst, hasRate := strings.TrimSpace(in.DestinationAmount) != "", strings.TrimSpace(in.Rate) != ""
		switch {
		case hasDst:
			if dst, err = parsePositive(tc, "body.destinationAmount", in.DestinationAmount); err != nil {
				return FinanceConversion{}, err
			}
			if hasRate {
				rate, err := fx.ParseRate("body.rate", in.Rate)
				if err != nil {
					return FinanceConversion{}, fieldErr(err)
				}
				if want, _ := money.Convert(src, rate, tc); !want.Equal(dst) {
					return FinanceConversion{}, invalid("body.rate", "At that rate %s would be %s, not %s. Enter either the amount received or the rate.", fc.Format(src), tc.Format(want), tc.Format(dst))
				}
			}
		case hasRate:
			rate, err := fx.ParseRate("body.rate", in.Rate)
			if err != nil {
				return FinanceConversion{}, fieldErr(err)
			}
			if dst, _ = money.Convert(src, rate, tc); !dst.IsPositive() {
				return FinanceConversion{}, invalid("body.rate", "At that rate nothing would arrive. Check the rate.")
			}
		default:
			return FinanceConversion{}, invalid("body.destinationAmount", "Enter how much %s you received, or the rate.", tc.Code)
		}
		rate, err := money.ImpliedRate(src, dst)
		if err != nil {
			return FinanceConversion{}, err
		}
		fee, err := parseFee(fc, "body.fee", in.Fee)
		if err != nil {
			return FinanceConversion{}, err
		}
		desc := strings.TrimSpace(in.Description)
		row, err := q.FinanceCreateConversion(ctx, dbq.FinanceCreateConversionParams{
			FromAccountID: from.ID, ToAccountID: to.ID, SourceCurrency: fc.Code, SourceAmount: src,
			DestinationCurrency: tc.Code, DestinationAmount: dst, Rate: rate, Fee: fee, OccurredOn: on, Description: desc,
		})
		if err != nil {
			return FinanceConversion{}, err
		}
		label := fmt.Sprintf("%s → %s", fc.Code, tc.Code)
		outTx, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
			AccountID: from.ID, Kind: "conversion", OccurredOn: on, Amount: src.Neg(), Description: orDefault(desc, "Converted "+label),
			Counterparty: to.Name, ConversionID: &row.ID,
		})
		if err != nil {
			return FinanceConversion{}, err
		}
		if _, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
			AccountID: to.ID, Kind: "conversion", OccurredOn: on, Amount: dst, Description: orDefault(desc, "Converted "+label),
			Counterparty: from.Name, ConversionID: &row.ID,
		}); err != nil {
			return FinanceConversion{}, err
		}
		if fee.IsPositive() {
			if _, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
				AccountID: from.ID, Kind: "fee", OccurredOn: on, Amount: fee.Neg(), Description: "Conversion fee",
				Category: "Fees", ConversionID: &row.ID, RelatedTransactionID: &outTx.ID,
			}); err != nil {
				return FinanceConversion{}, err
			}
		}
		if err := audit(ctx, q, "conversion.recorded", "currency_conversion", row.ID, map[string]any{
			"from": from.ID, "to": to.ID, "source": amountString(fc, src), "destination": amountString(tc, dst), "rate": rate.String(), "fee": amountString(fc, fee),
		}); err != nil {
			return FinanceConversion{}, err
		}
		return getConversion(ctx, q, row.ID)
	})
	return RecordConversionResult{Conversion: cv, Replayed: replayed}, err
}

// fieldErr turns an fx validation error into a finance one.
func fieldErr(err error) error {
	var fe *fx.Error
	if errors.As(err, &fe) {
		return invalid(fe.Field, "%s", fe.Message)
	}
	return err
}

func getConversion(ctx context.Context, q *dbq.Queries, id uuid.UUID) (FinanceConversion, error) {
	r, err := q.FinanceGetConversion(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return FinanceConversion{}, notFound("Conversion not found. It may have been removed.")
	}
	if err != nil {
		return FinanceConversion{}, err
	}
	sc, dc := currencyOf(r.SourceCurrency), currencyOf(r.DestinationCurrency)
	out := FinanceConversion{
		ID: r.ID, FromAccountID: r.FromAccountID, FromAccountName: r.FromAccountName, ToAccountID: r.ToAccountID,
		ToAccountName: r.ToAccountName, SourceCurrency: sc.Code, SourceAmount: amountString(sc, r.SourceAmount),
		DestinationCurrency: dc.Code, DestinationAmount: amountString(dc, r.DestinationAmount), Rate: fx.RateString(r.Rate),
		Fee: amountString(sc, r.Fee), OccurredOn: dateString(r.OccurredOn), Description: r.Description,
		Voided: r.VoidedAt != nil, VoidedAt: r.VoidedAt, VoidReason: r.VoidReason, CreatedAt: r.CreatedAt,
	}
	out.Transactions, err = linked(ctx, q, dbq.FinanceLinkedTransactionsParams{ConversionID: &id})
	return out, err
}

// GetConversion returns a conversion with its transactions.
func (s *Service) GetConversion(ctx context.Context, id uuid.UUID) (FinanceConversion, error) {
	return getConversion(ctx, dbq.New(s.pool), id)
}

// VoidConversion voids a conversion and all of its transactions.
func (s *Service) VoidConversion(ctx context.Context, id uuid.UUID, reason string) (FinanceConversion, error) {
	var out FinanceConversion
	reason = strings.TrimSpace(reason)
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		if _, err := q.FinanceVoidConversion(ctx, dbq.FinanceVoidConversionParams{ID: id, VoidReason: reason}); errors.Is(err, pgx.ErrNoRows) {
			if _, err := getConversion(ctx, q, id); err != nil {
				return err
			}
			return conflict("This conversion is already voided.")
		} else if err != nil {
			return err
		}
		if err := voidLinked(ctx, q, dbq.FinanceLinkedTransactionsParams{ConversionID: &id}, reason); err != nil {
			return err
		}
		if err := audit(ctx, q, "conversion.voided", "currency_conversion", id, map[string]any{"reason": reason}); err != nil {
			return err
		}
		var err error
		out, err = getConversion(ctx, q, id)
		return err
	})
	return out, err
}
