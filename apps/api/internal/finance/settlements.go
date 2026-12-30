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
	"invoice-studio/api/internal/fx"
	"invoice-studio/api/internal/money"
)

// FinanceSettlement records where (part of) a client payment landed.
type FinanceSettlement struct {
	ID                   uuid.UUID  `json:"id"`
	PaymentID            uuid.UUID  `json:"paymentId"`
	AccountID            uuid.UUID  `json:"accountId"`
	AccountName          string     `json:"accountName"`
	PaymentCurrency      string     `json:"paymentCurrency" example:"USD"`
	PaymentAmount        string     `json:"paymentAmount" example:"1000.00" doc:"The part of the payment that landed, in the payment's currency"`
	SettledCurrency      string     `json:"settledCurrency" example:"EUR" doc:"The account's currency"`
	AmountCredited       string     `json:"amountCredited" doc:"What the account gained"`
	Fee                  string     `json:"fee" doc:"Kept by the bank or provider; its own fee transaction"`
	GrossAmount          string     `json:"grossAmount" doc:"amountCredited + fee"`
	ActualRate           string     `json:"actualRate" doc:"grossAmount ÷ paymentAmount"`
	MarketRate           string     `json:"marketRate" doc:"Payment currency → settled currency on the payment's received date"`
	MarketRateDate       string     `json:"marketRateDate" format:"date"`
	MarketRateSource     string     `json:"marketRateSource"`
	ExpectedAmount       string     `json:"expectedAmount" doc:"paymentAmount at the market rate"`
	FxDifference         string     `json:"fxDifference" doc:"grossAmount − expectedAmount, in the settled currency: positive is a gain, negative a loss"`
	SettledOn            string     `json:"settledOn" format:"date"`
	DepositTransactionID uuid.UUID  `json:"depositTransactionId"`
	FeeTransactionID     *uuid.UUID `json:"feeTransactionId,omitempty"`
	Voided               bool       `json:"voided"`
	VoidedAt             *time.Time `json:"voidedAt,omitempty"`
	VoidReason           string     `json:"voidReason"`
	CreatedAt            time.Time  `json:"createdAt"`
}

// FinanceSettlementInput records where a payment landed.
type FinanceSettlementInput struct {
	AccountID      uuid.UUID `json:"accountId"`
	SettledOn      string    `json:"settledOn" format:"date" doc:"When the money arrived in the account"`
	AmountCredited string    `json:"amountCredited" doc:"Decimal string in the account's currency: what the account actually gained"`
	Fee            string    `json:"fee,omitempty" doc:"Decimal string in the account's currency, kept by the bank or provider"`
	PaymentAmount  string    `json:"paymentAmount,omitempty" doc:"The part of the payment this covers, in the payment's currency. Defaults to everything not yet recorded."`
	MarketRate     string    `json:"marketRate,omitempty" doc:"Payment currency → account currency on the payment's received date. Leave out to use the stored rate; when given it is also saved as a manual rate."`
	DryRun         bool      `json:"dryRun,omitempty" doc:"Work out the settlement and FX difference without saving"`
}

// FinancePaymentSettlements lists where a payment landed.
type FinancePaymentSettlements struct {
	PaymentID   uuid.UUID           `json:"paymentId"`
	Currency    string              `json:"currency"`
	Amount      string              `json:"amount"`
	Settled     string              `json:"settled" doc:"Recorded as landed (settlements not voided)"`
	Unsettled   string              `json:"unsettled"`
	Settlements []FinanceSettlement `json:"settlements"`
}

// FinanceUnsettledPayment is a payment not yet fully recorded as landed.
type FinanceUnsettledPayment struct {
	PaymentID  uuid.UUID `json:"paymentId"`
	ClientID   uuid.UUID `json:"clientId"`
	ClientName string    `json:"clientName"`
	Currency   string    `json:"currency"`
	Amount     string    `json:"amount"`
	Settled    string    `json:"settled"`
	Unsettled  string    `json:"unsettled"`
	ReceivedOn string    `json:"receivedOn" format:"date"`
	Method     string    `json:"method"`
	Reference  string    `json:"reference"`
}

func toSettlement(r dbq.FinanceGetSettlementRow) FinanceSettlement {
	pc, sc := currencyOf(r.PaymentCurrency), currencyOf(r.SettledCurrency)
	diff := decimal.Zero
	if r.FxDifference != nil {
		diff = *r.FxDifference
	}
	return FinanceSettlement{
		ID: r.ID, PaymentID: r.PaymentID, AccountID: r.AccountID, AccountName: r.AccountName,
		PaymentCurrency: pc.Code, PaymentAmount: amountString(pc, r.PaymentAmount), SettledCurrency: sc.Code,
		AmountCredited: amountString(sc, r.AmountCredited), Fee: amountString(sc, r.Fee), GrossAmount: amountString(sc, r.GrossAmount),
		ActualRate: fx.RateString(r.ActualRate), MarketRate: fx.RateString(r.MarketRate), MarketRateDate: dateString(r.MarketRateDate),
		MarketRateSource: r.MarketRateSource, ExpectedAmount: amountString(sc, r.ExpectedAmount), FxDifference: amountString(sc, diff),
		SettledOn: dateString(r.SettledOn), DepositTransactionID: r.DepositTransactionID, FeeTransactionID: r.FeeTransactionID,
		Voided: r.VoidedAt != nil, VoidedAt: r.VoidedAt, VoidReason: r.VoidReason, CreatedAt: r.CreatedAt,
	}
}

func getSettlement(ctx context.Context, q *dbq.Queries, id uuid.UUID) (FinanceSettlement, error) {
	r, err := q.FinanceGetSettlement(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return FinanceSettlement{}, notFound("Settlement not found. It may have been removed.")
	}
	if err != nil {
		return FinanceSettlement{}, err
	}
	return toSettlement(r), nil
}

// RecordSettlementResult is a recorded (or, for dry runs, worked-out) settlement.
type RecordSettlementResult struct {
	Settlement FinanceSettlement
	Replayed   bool
}

// Settle records where (part of) a payment landed: a deposit of the gross
// amount, a fee transaction, and the FX difference against the market rate on
// the payment's received date.
func (s *Service) Settle(ctx context.Context, paymentID uuid.UUID, in FinanceSettlementInput, idem *Idempotency) (RecordSettlementResult, error) {
	on, err := parseDate("body.settledOn", in.SettledOn)
	if err != nil {
		return RecordSettlementResult{}, err
	}
	// Look up currencies first, so the market rate (which may call the rate
	// provider) is resolved before any rows are locked.
	q0 := dbq.New(s.pool)
	pay, err := q0.FinanceLockPayment(ctx, paymentID) // no transaction here: just a read
	if errors.Is(err, pgx.ErrNoRows) {
		return RecordSettlementResult{}, notFound("Payment not found. It may have been removed.")
	}
	if err != nil {
		return RecordSettlementResult{}, err
	}
	acct, err := q0.FinanceGetAccount(ctx, in.AccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RecordSettlementResult{}, invalid("body.accountId", "Account not found. Pick an existing account.")
	}
	if err != nil {
		return RecordSettlementResult{}, err
	}
	pc, sc := currencyOf(pay.Currency), currencyOf(acct.Currency)

	var manual *fx.FxManualRateInput
	var market fx.Rate
	switch {
	case pc.Code == sc.Code:
		market = fx.Rate{Base: pc.Code, Quote: sc.Code, Rate: decimal.NewFromInt(1), Date: pay.ReceivedOn, Source: "identity", Method: "identity"}
	case strings.TrimSpace(in.MarketRate) != "":
		r, err := fx.ParseRate("body.marketRate", in.MarketRate)
		if err != nil {
			return RecordSettlementResult{}, fieldErr(err)
		}
		market = fx.Rate{Base: pc.Code, Quote: sc.Code, Rate: r, Date: pay.ReceivedOn, Source: fx.SourceManual, Method: "direct"}
		manual = &fx.FxManualRateInput{Base: pc.Code, Quote: sc.Code, Rate: in.MarketRate, Date: dateString(pay.ReceivedOn)}
	default:
		market, err = s.fx.Resolve(ctx, pc.Code, sc.Code, pay.ReceivedOn)
		var missing *fx.MissingRateError
		if errors.As(err, &missing) {
			return RecordSettlementResult{}, invalid("body.marketRate", "There is no %s→%s rate for %s, the day the payment was received. Enter the market rate for that day, or add one in Settings → Finance.", pc.Code, sc.Code, formatDate(pay.ReceivedOn))
		}
		if err != nil {
			return RecordSettlementResult{}, err
		}
	}

	st, replayed, err := idempotent(ctx, s, idem, in.DryRun, func(q *dbq.Queries) (FinanceSettlement, error) {
		pay, err := q.FinanceLockPayment(ctx, paymentID)
		if err != nil {
			return FinanceSettlement{}, err
		}
		if pay.VoidedAt != nil {
			return FinanceSettlement{}, conflict("This payment is voided, so it can't be recorded as landed.")
		}
		a, c, err := openAccount(ctx, q, in.AccountID, "body.accountId", "body.settledOn", on)
		if err != nil {
			return FinanceSettlement{}, err
		}
		if c.Code != sc.Code {
			return FinanceSettlement{}, conflict("The account's currency changed. Try again.")
		}
		settled, err := q.FinanceSettledTotal(ctx, paymentID)
		if err != nil {
			return FinanceSettlement{}, err
		}
		remaining := pay.Amount.Sub(settled)
		if !remaining.IsPositive() {
			return FinanceSettlement{}, conflict("All of this payment is already recorded as landed. Void a settlement first to record it again.")
		}
		part := remaining
		if strings.TrimSpace(in.PaymentAmount) != "" {
			if part, err = parsePositive(pc, "body.paymentAmount", in.PaymentAmount); err != nil {
				return FinanceSettlement{}, err
			}
			if part.GreaterThan(remaining) {
				return FinanceSettlement{}, invalid("body.paymentAmount", "Only %s of this payment is not yet recorded as landed. Enter that or less.", pc.Format(remaining))
			}
		}
		credited, err := parsePositive(sc, "body.amountCredited", in.AmountCredited)
		if err != nil {
			return FinanceSettlement{}, err
		}
		fee, err := parseFee(sc, "body.fee", in.Fee)
		if err != nil {
			return FinanceSettlement{}, err
		}
		calc, err := money.Settle(part, credited, fee, market.Rate, sc)
		if err != nil {
			return FinanceSettlement{}, err
		}
		if pc.Code == sc.Code && !calc.Gross.Equal(part) {
			if calc.Gross.LessThan(part) {
				return FinanceSettlement{}, invalid("body.fee", "The payment and the account are both in %s, so the amount credited plus the fee must equal %s. If the bank kept the difference, enter %s as the fee.", sc.Code, sc.Format(part), sc.Format(part.Sub(credited)))
			}
			return FinanceSettlement{}, invalid("body.amountCredited", "The payment and the account are both in %s, so the amount credited plus the fee can't be more than %s.", sc.Code, sc.Format(part))
		}
		if manual != nil {
			if _, err := s.fx.AddManualRateTx(ctx, q, *manual, "body.marketRate."); err != nil {
				return FinanceSettlement{}, fieldErr(err)
			}
		}
		dep, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
			AccountID: a.ID, Kind: "deposit", OccurredOn: on, Amount: calc.Gross, Description: "Payment from " + pay.ClientName,
			Counterparty: pay.ClientName, Category: "Client payment", PaymentID: &paymentID,
		})
		if err != nil {
			return FinanceSettlement{}, err
		}
		var feeID *uuid.UUID
		if fee.IsPositive() {
			ft, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
				AccountID: a.ID, Kind: "fee", OccurredOn: on, Amount: fee.Neg(), Description: "Fee on payment from " + pay.ClientName,
				Category: "Fees", PaymentID: &paymentID, RelatedTransactionID: &dep.ID,
			})
			if err != nil {
				return FinanceSettlement{}, err
			}
			feeID = &ft.ID
		}
		row, err := q.FinanceCreateSettlement(ctx, dbq.FinanceCreateSettlementParams{
			PaymentID: paymentID, AccountID: a.ID, DepositTransactionID: dep.ID, FeeTransactionID: feeID,
			PaymentCurrency: pc.Code, PaymentAmount: part, SettledCurrency: sc.Code, AmountCredited: credited, Fee: fee,
			GrossAmount: calc.Gross, ActualRate: calc.ActualRate, MarketRate: market.Rate, MarketRateDate: market.Date,
			MarketRateSource: market.Source, ExpectedAmount: calc.Expected, SettledOn: on,
		})
		if err != nil {
			return FinanceSettlement{}, err
		}
		if pc.Code != sc.Code {
			if _, err := q.FinanceCreateFxDifference(ctx, dbq.FinanceCreateFxDifferenceParams{
				SettlementID: row.ID, Currency: sc.Code, Amount: calc.Difference, OccurredOn: on,
			}); err != nil {
				return FinanceSettlement{}, err
			}
		}
		if err := audit(ctx, q, "payment.settled", "payment_settlement", row.ID, map[string]any{
			"paymentId": paymentID, "accountId": a.ID, "paymentAmount": amountString(pc, part), "gross": amountString(sc, calc.Gross),
			"fee": amountString(sc, fee), "marketRate": market.Rate.String(), "fxDifference": amountString(sc, calc.Difference),
		}); err != nil {
			return FinanceSettlement{}, err
		}
		return getSettlement(ctx, q, row.ID)
	})
	return RecordSettlementResult{Settlement: st, Replayed: replayed}, err
}

// PaymentSettlements lists where a payment landed.
func (s *Service) PaymentSettlements(ctx context.Context, paymentID uuid.UUID) (FinancePaymentSettlements, error) {
	q := dbq.New(s.pool)
	pay, err := q.FinanceLockPayment(ctx, paymentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return FinancePaymentSettlements{}, notFound("Payment not found. It may have been removed.")
	}
	if err != nil {
		return FinancePaymentSettlements{}, err
	}
	settled, err := q.FinanceSettledTotal(ctx, paymentID)
	if err != nil {
		return FinancePaymentSettlements{}, err
	}
	rows, err := q.FinanceListPaymentSettlements(ctx, paymentID)
	if err != nil {
		return FinancePaymentSettlements{}, err
	}
	c := currencyOf(pay.Currency)
	unsettled := pay.Amount.Sub(settled)
	if pay.VoidedAt != nil {
		unsettled = decimal.Zero
	}
	out := FinancePaymentSettlements{
		PaymentID: paymentID, Currency: c.Code, Amount: amountString(c, pay.Amount), Settled: amountString(c, settled),
		Unsettled: amountString(c, unsettled), Settlements: make([]FinanceSettlement, 0, len(rows)),
	}
	for _, r := range rows {
		out.Settlements = append(out.Settlements, toSettlement(dbq.FinanceGetSettlementRow(r)))
	}
	return out, nil
}

// VoidSettlement voids a settlement, its deposit and fee transactions, and its FX difference.
func (s *Service) VoidSettlement(ctx context.Context, id uuid.UUID, reason string) (FinanceSettlement, error) {
	var out FinanceSettlement
	reason = strings.TrimSpace(reason)
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		st, err := q.FinanceLockSettlement(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("Settlement not found. It may have been removed.")
		}
		if err != nil {
			return err
		}
		if st.VoidedAt != nil {
			return conflict("This settlement is already voided.")
		}
		if err := voidSettlementTx(ctx, q, st, reason, nil); err != nil {
			return err
		}
		out, err = getSettlement(ctx, q, id)
		return err
	})
	return out, err
}

// UnsettledPayments lists payments not yet fully recorded as landed, newest first.
func (s *Service) UnsettledPayments(ctx context.Context) ([]FinanceUnsettledPayment, error) {
	rows, err := dbq.New(s.pool).FinanceUnsettledPayments(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]FinanceUnsettledPayment, 0, len(rows))
	for _, r := range rows {
		c := currencyOf(r.Currency)
		out = append(out, FinanceUnsettledPayment{
			PaymentID: r.ID, ClientID: r.ClientID, ClientName: r.ClientName, Currency: c.Code,
			Amount: amountString(c, r.Amount), Settled: amountString(c, r.Settled), Unsettled: amountString(c, r.Amount.Sub(r.Settled)),
			ReceivedOn: dateString(r.ReceivedOn), Method: r.Method, Reference: r.Reference,
		})
	}
	return out, nil
}

// MoveSettlement records that the money is in another account after all: the
// old deposit and fee are voided and recorded again in accountID, in one
// transaction. The new account must use the same currency, so no amount or
// rate changes.
func (s *Service) MoveSettlement(ctx context.Context, id, accountID uuid.UUID) (FinanceSettlement, error) {
	var out FinanceSettlement
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		st, err := q.FinanceLockSettlement(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("Settlement not found. It may have been removed.")
		}
		if err != nil {
			return err
		}
		if st.VoidedAt != nil {
			return conflict("This settlement is already voided.")
		}
		if st.AccountID == accountID {
			return invalid("body.accountId", "The money is already recorded in this account.")
		}
		pay, err := q.FinanceLockPayment(ctx, st.PaymentID)
		if err != nil {
			return err
		}
		a, c, err := openAccount(ctx, q, accountID, "body.accountId", "body.accountId", st.SettledOn)
		if err != nil {
			return err
		}
		if c.Code != currencyOf(st.SettledCurrency).Code {
			return invalid("body.accountId", "That account is in %s, but this money arrived in %s. Void this record and record it again with the amount that arrived.", c.Code, currencyOf(st.SettledCurrency).Code)
		}
		var fxRows []dbq.FinanceCreateFxDifferenceParams
		if currencyOf(st.PaymentCurrency).Code != c.Code {
			fxRows = append(fxRows, dbq.FinanceCreateFxDifferenceParams{
				Currency: c.Code, Amount: st.GrossAmount.Sub(st.ExpectedAmount), OccurredOn: st.SettledOn,
			})
		}
		if err := voidSettlementTx(ctx, q, st, "Moved to "+a.Name, map[string]any{"cause": "moved"}); err != nil {
			return err
		}
		dep, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
			AccountID: a.ID, Kind: "deposit", OccurredOn: st.SettledOn, Amount: st.GrossAmount, Description: "Payment from " + pay.ClientName,
			Counterparty: pay.ClientName, Category: "Client payment", PaymentID: &st.PaymentID,
		})
		if err != nil {
			return err
		}
		var feeID *uuid.UUID
		if st.Fee.IsPositive() {
			ft, err := q.FinanceCreateTransaction(ctx, dbq.FinanceCreateTransactionParams{
				AccountID: a.ID, Kind: "fee", OccurredOn: st.SettledOn, Amount: st.Fee.Neg(), Description: "Fee on payment from " + pay.ClientName,
				Category: "Fees", PaymentID: &st.PaymentID, RelatedTransactionID: &dep.ID,
			})
			if err != nil {
				return err
			}
			feeID = &ft.ID
		}
		row, err := q.FinanceCreateSettlement(ctx, dbq.FinanceCreateSettlementParams{
			PaymentID: st.PaymentID, AccountID: a.ID, DepositTransactionID: dep.ID, FeeTransactionID: feeID,
			PaymentCurrency: st.PaymentCurrency, PaymentAmount: st.PaymentAmount, SettledCurrency: st.SettledCurrency,
			AmountCredited: st.AmountCredited, Fee: st.Fee, GrossAmount: st.GrossAmount, ActualRate: st.ActualRate,
			MarketRate: st.MarketRate, MarketRateDate: st.MarketRateDate, MarketRateSource: st.MarketRateSource,
			ExpectedAmount: st.ExpectedAmount, SettledOn: st.SettledOn,
		})
		if err != nil {
			return err
		}
		for _, d := range fxRows {
			d.SettlementID = row.ID
			if _, err := q.FinanceCreateFxDifference(ctx, d); err != nil {
				return err
			}
		}
		if err := audit(ctx, q, "payment.settlement_moved", "payment_settlement", row.ID, map[string]any{
			"paymentId": st.PaymentID, "from": st.AccountID, "to": a.ID,
		}); err != nil {
			return err
		}
		out, err = getSettlement(ctx, q, row.ID)
		return err
	})
	return out, err
}
