package money

import (
	"errors"
	"fmt"

	"github.com/shopspring/decimal"
)

// Invoice calculation rules (see docs/financial-rules.md):
//
//	line      = round(quantity × unitPrice)            per line, to minor units
//	subtotal  = Σ line
//	discount  = round(subtotal × pct / 100) | fixed      never more than subtotal
//	taxBase   = subtotal − discount   (TaxAfterDiscount, the default)
//	          | subtotal              (TaxBeforeDiscount)
//	tax_i     = round(taxBase × rate_i / 100)            per tax, on the whole invoice; none is fine
//	total     = subtotal − discount + Σ tax_i + Σ charges
//	balance   = total − Σ allocated payments             never negative: allocations cannot
//	                                                     exceed the total; an overpayment stays
//	                                                     unallocated on the payment as client credit
//
// Rounding is half away from zero at each step shown with round().

var hundred = decimal.NewFromInt(100)

// DiscountKind is how a discount is expressed.
type DiscountKind string

const (
	DiscountPercent DiscountKind = "percent"
	DiscountFixed   DiscountKind = "fixed"
)

// TaxBase says what taxes are charged on. Each invoice records its choice.
type TaxBase string

const (
	TaxAfterDiscount  TaxBase = "after_discount"
	TaxBeforeDiscount TaxBase = "before_discount"
)

type Line struct {
	Quantity  decimal.Decimal
	UnitPrice decimal.Decimal
}

type Discount struct {
	Kind  DiscountKind
	Value decimal.Decimal
}

type Tax struct {
	Name string
	Rate decimal.Decimal // percent, e.g. 16 for 16%
}

type Charge struct {
	Name   string
	Amount decimal.Decimal
}

type Input struct {
	Currency Currency
	Lines    []Line
	Discount *Discount
	TaxBase  TaxBase // empty means TaxAfterDiscount
	Taxes    []Tax
	Charges  []Charge
	Payments []decimal.Decimal // amounts allocated to this invoice, in invoice currency
}

type TaxAmount struct {
	Name   string
	Rate   decimal.Decimal
	Amount decimal.Decimal
}

type Result struct {
	Lines       []decimal.Decimal
	Subtotal    decimal.Decimal
	Discount    decimal.Decimal
	Taxable     decimal.Decimal // the amount taxes were charged on
	Taxes       []TaxAmount
	TaxTotal    decimal.Decimal
	ChargeTotal decimal.Decimal
	Total       decimal.Decimal
	Paid        decimal.Decimal
	Balance     decimal.Decimal
}

// ErrInvalid is wrapped by every validation error from Calculate.
var ErrInvalid = errors.New("invalid invoice amounts")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Calculate computes invoice totals. It is pure and deterministic.
func Calculate(in Input) (Result, error) {
	c := in.Currency
	if c.Code == "" {
		return Result{}, invalid("currency is required")
	}
	if len(in.Lines) == 0 {
		return Result{}, invalid("at least one line item is required")
	}

	var r Result
	r.Lines = make([]decimal.Decimal, len(in.Lines))
	for i, l := range in.Lines {
		if !l.Quantity.IsPositive() {
			return Result{}, invalid("line %d: quantity must be greater than 0", i+1)
		}
		if l.UnitPrice.IsNegative() {
			return Result{}, invalid("line %d: unit price cannot be negative", i+1)
		}
		amt := c.Round(l.Quantity.Mul(l.UnitPrice))
		r.Lines[i] = amt
		r.Subtotal = r.Subtotal.Add(amt)
	}

	if d := in.Discount; d != nil {
		switch d.Kind {
		case DiscountPercent:
			if d.Value.IsNegative() || d.Value.GreaterThan(hundred) {
				return Result{}, invalid("discount percent must be between 0 and 100")
			}
			r.Discount = c.Round(r.Subtotal.Mul(d.Value).Div(hundred))
		case DiscountFixed:
			if d.Value.IsNegative() {
				return Result{}, invalid("discount cannot be negative")
			}
			r.Discount = c.Round(d.Value)
			if r.Discount.GreaterThan(r.Subtotal) {
				return Result{}, invalid("discount cannot be more than the subtotal")
			}
		default:
			return Result{}, invalid("unknown discount kind %q", d.Kind)
		}
	}
	switch in.TaxBase {
	case "", TaxAfterDiscount:
		r.Taxable = r.Subtotal.Sub(r.Discount)
	case TaxBeforeDiscount:
		r.Taxable = r.Subtotal
	default:
		return Result{}, invalid("unknown tax base %q", in.TaxBase)
	}

	for _, t := range in.Taxes {
		if t.Rate.IsNegative() || t.Rate.GreaterThan(hundred) {
			return Result{}, invalid("tax %q: rate must be between 0 and 100", t.Name)
		}
		amt := c.Round(r.Taxable.Mul(t.Rate).Div(hundred))
		r.Taxes = append(r.Taxes, TaxAmount{Name: t.Name, Rate: t.Rate, Amount: amt})
		r.TaxTotal = r.TaxTotal.Add(amt)
	}

	for _, ch := range in.Charges {
		if ch.Amount.IsNegative() {
			return Result{}, invalid("charge %q cannot be negative", ch.Name)
		}
		r.ChargeTotal = r.ChargeTotal.Add(c.Round(ch.Amount))
	}

	r.Total = r.Subtotal.Sub(r.Discount).Add(r.TaxTotal).Add(r.ChargeTotal)

	for _, p := range in.Payments {
		if !p.IsPositive() {
			return Result{}, invalid("payment allocations must be greater than 0")
		}
		r.Paid = r.Paid.Add(c.Round(p))
	}
	if r.Paid.GreaterThan(r.Total) {
		return Result{}, invalid("payments allocated (%s) exceed the invoice total (%s); the extra belongs on the payment as client credit", r.Paid, r.Total)
	}
	r.Balance = r.Total.Sub(r.Paid)
	return r, nil
}
