package money

import (
	"errors"

	"github.com/shopspring/decimal"
)

// Foreign-exchange rules (see docs/financial-rules.md, "International finance"):
//
//	converted     = round(amount × rate)          to the target currency's minor units
//	inverse       = 1 ÷ rate                       RatePrecision decimal places
//	cross         = quoteRate ÷ baseRate           both against the same pivot currency
//	implied rate  = destination ÷ source           RatePrecision decimal places
//	gross         = credited + fee                 settlement currency
//	expected      = round(paid × market rate)
//	FX difference = gross − expected               positive is a gain, negative a loss
//
// Rates are never rounded to minor units; only amounts are.

// RatePrecision is how many decimal places derived rates keep. It matches the
// scale of rate columns in the database (numeric(30,12)).
const RatePrecision = 12

// ErrRate is returned for a rate that is zero or negative.
var ErrRate = errors.New("rate must be more than zero")

// Convert converts amount at rate (1 unit of the amount's currency = rate units
// of to) and rounds the result to to's minor units.
func Convert(amount, rate decimal.Decimal, to Currency) (decimal.Decimal, error) {
	if !rate.IsPositive() {
		return decimal.Zero, ErrRate
	}
	return to.Round(amount.Mul(rate)), nil
}

// InverseRate returns 1 ÷ rate.
func InverseRate(rate decimal.Decimal) (decimal.Decimal, error) {
	if !rate.IsPositive() {
		return decimal.Zero, ErrRate
	}
	return decimal.NewFromInt(1).DivRound(rate, RatePrecision+4).Round(RatePrecision), nil
}

// CrossRate returns the A→B rate from pivot→A (baseRate) and pivot→B (quoteRate).
func CrossRate(baseRate, quoteRate decimal.Decimal) (decimal.Decimal, error) {
	if !baseRate.IsPositive() || !quoteRate.IsPositive() {
		return decimal.Zero, ErrRate
	}
	return quoteRate.DivRound(baseRate, RatePrecision+4).Round(RatePrecision), nil
}

// ImpliedRate is the actual rate of an exchange: destination ÷ source.
func ImpliedRate(source, destination decimal.Decimal) (decimal.Decimal, error) {
	if !source.IsPositive() || !destination.IsPositive() {
		return decimal.Zero, ErrRate
	}
	return destination.DivRound(source, RatePrecision+4).Round(RatePrecision), nil
}

// Settlement is the result of recording where a payment landed.
type Settlement struct {
	Gross      decimal.Decimal // credited + fee, settlement currency
	ActualRate decimal.Decimal // gross ÷ paid
	Expected   decimal.Decimal // round(paid × market rate), settlement currency
	Difference decimal.Decimal // gross − expected: positive gain, negative loss
}

// Settle works out a settlement of paid (in the payment's currency) that
// credited credited and charged fee (both in settlement currency to), against
// marketRate (payment currency → settlement currency).
func Settle(paid, credited, fee, marketRate decimal.Decimal, to Currency) (Settlement, error) {
	gross := to.Round(credited.Add(fee))
	actual, err := ImpliedRate(paid, gross)
	if err != nil {
		return Settlement{}, err
	}
	expected, err := Convert(paid, marketRate, to)
	if err != nil {
		return Settlement{}, err
	}
	return Settlement{Gross: gross, ActualRate: actual, Expected: expected, Difference: gross.Sub(expected)}, nil
}

// Balance is an opening balance plus signed transaction amounts, rounded to
// the account currency's minor units.
func Balance(c Currency, opening decimal.Decimal, amounts ...decimal.Decimal) decimal.Decimal {
	b := opening
	for _, a := range amounts {
		b = b.Add(a)
	}
	return c.Round(b)
}
