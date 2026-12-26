package money

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func cur(t *testing.T, code string) Currency {
	t.Helper()
	c, err := Lookup(code)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFormat(t *testing.T) {
	cases := []struct {
		code, in, want string
	}{
		{"USD", "950", "$950.00"},
		{"USD", "1234567.891", "$1,234,567.89"},
		{"USD", "-427.5", "\u2212$427.50"},
		{"PKR", "265430.5", "PKR\u00a0265,430.50"},
		{"JPY", "1234.5", "¥1,235"},
		{"KWD", "12.3456", "KWD\u00a012.346"},
		{"EUR", "0", "€0.00"},
		{"USD", "999.995", "$1,000.00"},
	}
	for _, tc := range cases {
		if got := cur(t, tc.code).Format(d(tc.in)); got != tc.want {
			t.Errorf("%s %s: got %q, want %q", tc.code, tc.in, got, tc.want)
		}
	}
}

func TestRoundHalfAwayFromZero(t *testing.T) {
	usd := cur(t, "USD")
	for in, want := range map[string]string{"0.005": "0.01", "0.004": "0", "-0.005": "-0.01", "2.675": "2.68"} {
		if got := usd.Round(d(in)); !got.Equal(d(want)) {
			t.Errorf("Round(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestLookup(t *testing.T) {
	if _, err := Lookup("usd"); err != nil {
		t.Errorf("lowercase lookup failed: %v", err)
	}
	if _, err := Lookup("XXX"); err == nil {
		t.Error("expected error for unknown currency")
	}
}

func TestCalculate(t *testing.T) {
	usd := cur(t, "USD")

	t.Run("reference engagement: 20 hrs at 47.50", func(t *testing.T) {
		r, err := Calculate(Input{Currency: usd, Lines: []Line{{d("20"), d("47.50")}}})
		if err != nil {
			t.Fatal(err)
		}
		want := d("950")
		if !r.Total.Equal(want) || !r.Balance.Equal(want) {
			t.Fatalf("total %s balance %s, want 950", r.Total, r.Balance)
		}
	})

	t.Run("rounds each line before summing", func(t *testing.T) {
		// 3 × 0.335 = 1.005 → 1.01 per line; two lines → 2.02 (not round(2.01) = 2.01)
		r, err := Calculate(Input{Currency: usd, Lines: []Line{{d("3"), d("0.335")}, {d("3"), d("0.335")}}})
		if err != nil {
			t.Fatal(err)
		}
		if !r.Subtotal.Equal(d("2.02")) {
			t.Fatalf("subtotal %s, want 2.02", r.Subtotal)
		}
	})

	t.Run("discount, taxes, charges, partial payment", func(t *testing.T) {
		r, err := Calculate(Input{
			Currency: usd,
			Lines:    []Line{{d("10"), d("100")}, {d("1.5"), d("33.33")}},
			Discount: &Discount{Kind: DiscountPercent, Value: d("5")},
			Taxes:    []Tax{{"GST", d("16")}, {"Levy", d("0.5")}},
			Charges:  []Charge{{"Courier", d("12.40")}},
			Payments: []decimal.Decimal{d("500")},
		})
		if err != nil {
			t.Fatal(err)
		}
		// lines: 1000.00 + round(49.995)=50.00 → subtotal 1050.00
		// discount round(52.5)=52.50 → taxable 997.50
		// GST round(159.6)=159.60, levy round(4.9875)=4.99 → taxes 164.59
		// total 997.50 + 164.59 + 12.40 = 1174.49, balance 674.49
		checks := map[string][2]decimal.Decimal{
			"subtotal": {r.Subtotal, d("1050")},
			"discount": {r.Discount, d("52.50")},
			"taxable":  {r.Taxable, d("997.50")},
			"taxTotal": {r.TaxTotal, d("164.59")},
			"total":    {r.Total, d("1174.49")},
			"balance":  {r.Balance, d("674.49")},
		}
		for name, c := range checks {
			if !c[0].Equal(c[1]) {
				t.Errorf("%s = %s, want %s", name, c[0], c[1])
			}
		}
	})

	t.Run("allocations cannot exceed the total", func(t *testing.T) {
		_, err := Calculate(Input{Currency: usd, Lines: []Line{{d("1"), d("100")}}, Payments: []decimal.Decimal{d("60"), d("50")}})
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("over-allocation: got %v, want ErrInvalid", err)
		}
		r, err := Calculate(Input{Currency: usd, Lines: []Line{{d("1"), d("100")}}, Payments: []decimal.Decimal{d("60"), d("40")}})
		if err != nil || !r.Balance.IsZero() {
			t.Fatalf("exact payment: balance %s, err %v", r.Balance, err)
		}
	})

	t.Run("tax base before or after discount", func(t *testing.T) {
		in := Input{
			Currency: usd,
			Lines:    []Line{{d("1"), d("1000")}},
			Discount: &Discount{Kind: DiscountPercent, Value: d("10")},
			Taxes:    []Tax{{"GST", d("10")}},
		}
		after, err := Calculate(in) // default: tax on 900
		if err != nil {
			t.Fatal(err)
		}
		if !after.TaxTotal.Equal(d("90")) || !after.Total.Equal(d("990")) {
			t.Fatalf("after discount: tax %s total %s, want 90 / 990", after.TaxTotal, after.Total)
		}
		in.TaxBase = TaxBeforeDiscount // tax on 1000
		before, err := Calculate(in)
		if err != nil {
			t.Fatal(err)
		}
		if !before.TaxTotal.Equal(d("100")) || !before.Total.Equal(d("1000")) || !before.Taxable.Equal(d("1000")) {
			t.Fatalf("before discount: tax %s total %s taxable %s, want 100 / 1000 / 1000", before.TaxTotal, before.Total, before.Taxable)
		}
		in.TaxBase = "sideways"
		if _, err := Calculate(in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("unknown tax base: got %v", err)
		}
	})

	t.Run("no tax at all", func(t *testing.T) {
		r, err := Calculate(Input{Currency: usd, Lines: []Line{{d("2"), d("50")}}})
		if err != nil || !r.TaxTotal.IsZero() || !r.Total.Equal(d("100")) || len(r.Taxes) != 0 {
			t.Fatalf("untaxed: %+v, %v", r, err)
		}
	})

	t.Run("zero-decimal currency", func(t *testing.T) {
		r, err := Calculate(Input{Currency: cur(t, "JPY"), Lines: []Line{{d("3"), d("333.5")}}, Taxes: []Tax{{"VAT", d("10")}}})
		if err != nil {
			t.Fatal(err)
		}
		// line round(1000.5)=1001, tax round(100.1)=100, total 1101
		if !r.Total.Equal(d("1101")) {
			t.Fatalf("total %s, want 1101", r.Total)
		}
	})

	t.Run("rejects invalid input", func(t *testing.T) {
		bad := []Input{
			{Currency: usd},
			{Lines: []Line{{d("1"), d("1")}}},
			{Currency: usd, Lines: []Line{{d("0"), d("1")}}},
			{Currency: usd, Lines: []Line{{d("1"), d("-1")}}},
			{Currency: usd, Lines: []Line{{d("1"), d("10")}}, Discount: &Discount{Kind: DiscountFixed, Value: d("11")}},
			{Currency: usd, Lines: []Line{{d("1"), d("10")}}, Discount: &Discount{Kind: DiscountPercent, Value: d("101")}},
			{Currency: usd, Lines: []Line{{d("1"), d("10")}}, Taxes: []Tax{{"X", d("-1")}}},
			{Currency: usd, Lines: []Line{{d("1"), d("10")}}, Payments: []decimal.Decimal{d("0")}},
		}
		for i, in := range bad {
			if _, err := Calculate(in); !errors.Is(err, ErrInvalid) {
				t.Errorf("case %d: want ErrInvalid, got %v", i, err)
			}
		}
	})
}
