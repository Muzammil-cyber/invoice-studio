// Package money holds currency metadata, rounding and formatting rules, and
// the invoice calculation. It is the only place financial maths happens.
package money

import (
	"fmt"
	"sort"
	"strings"

	"github.com/shopspring/decimal"
)

// Currency describes an ISO 4217 currency.
type Currency struct {
	Code       string `json:"code" doc:"ISO 4217 code" example:"USD"`
	Name       string `json:"name" example:"US dollar"`
	MinorUnits int32  `json:"minorUnits" doc:"Digits after the decimal point" example:"2"`
	// Symbol is used for display only when it is unambiguous enough; otherwise
	// amounts are shown with the code, e.g. "PKR 1,250.00".
	Symbol string `json:"symbol,omitempty" example:"$"`
}

var currencies = map[string]Currency{}

func init() {
	for _, c := range []Currency{
		{"USD", "US dollar", 2, "$"},
		{"EUR", "Euro", 2, "€"},
		{"GBP", "Pound sterling", 2, "£"},
		{"JPY", "Japanese yen", 0, "¥"},
		{"PKR", "Pakistani rupee", 2, ""},
		{"INR", "Indian rupee", 2, "₹"},
		{"BDT", "Bangladeshi taka", 2, ""},
		{"AED", "UAE dirham", 2, ""},
		{"SAR", "Saudi riyal", 2, ""},
		{"QAR", "Qatari riyal", 2, ""},
		{"KWD", "Kuwaiti dinar", 3, ""},
		{"BHD", "Bahraini dinar", 3, ""},
		{"OMR", "Omani rial", 3, ""},
		{"CAD", "Canadian dollar", 2, "CA$"},
		{"AUD", "Australian dollar", 2, "A$"},
		{"NZD", "New Zealand dollar", 2, "NZ$"},
		{"CHF", "Swiss franc", 2, ""},
		{"SEK", "Swedish krona", 2, ""},
		{"NOK", "Norwegian krone", 2, ""},
		{"DKK", "Danish krone", 2, ""},
		{"PLN", "Polish złoty", 2, ""},
		{"TRY", "Turkish lira", 2, ""},
		{"SGD", "Singapore dollar", 2, "S$"},
		{"HKD", "Hong Kong dollar", 2, "HK$"},
		{"CNY", "Chinese yuan", 2, ""},
		{"KRW", "South Korean won", 0, "₩"},
		{"MYR", "Malaysian ringgit", 2, ""},
		{"IDR", "Indonesian rupiah", 2, ""},
		{"PHP", "Philippine peso", 2, "₱"},
		{"ZAR", "South African rand", 2, ""},
		{"NGN", "Nigerian naira", 2, "₦"},
		{"KES", "Kenyan shilling", 2, ""},
		{"EGP", "Egyptian pound", 2, ""},
		{"BRL", "Brazilian real", 2, "R$"},
		{"MXN", "Mexican peso", 2, "MX$"},
	} {
		currencies[c.Code] = c
	}
}

// Lookup returns a supported currency by code (case-insensitive).
func Lookup(code string) (Currency, error) {
	c, ok := currencies[strings.ToUpper(strings.TrimSpace(code))]
	if !ok {
		return Currency{}, fmt.Errorf("unsupported currency %q", code)
	}
	return c, nil
}

// All returns every supported currency, sorted by code.
func All() []Currency {
	out := make([]Currency, 0, len(currencies))
	for _, c := range currencies {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Round rounds to the currency's minor units, half away from zero.
func (c Currency) Round(d decimal.Decimal) decimal.Decimal {
	return d.Round(c.MinorUnits)
}

// Format renders an amount for documents: "$1,234.50", "PKR 1,234.50",
// negatives with a true minus sign: "−$427.50".
func (c Currency) Format(d decimal.Decimal) string {
	d = c.Round(d)
	neg := d.IsNegative()
	s := d.Abs().StringFixed(c.MinorUnits)
	intPart, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	num := b.String()
	if frac != "" {
		num += "." + frac
	}
	sign := ""
	if neg {
		sign = "\u2212"
	}
	if c.Symbol != "" {
		return sign + c.Symbol + num
	}
	return sign + c.Code + "\u00a0" + num
}
