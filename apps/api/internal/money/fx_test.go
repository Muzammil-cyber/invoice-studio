package money

import (
	"testing"

	"github.com/shopspring/decimal"
)

func fxCur(t *testing.T, code string) Currency {
	t.Helper()
	c, err := Lookup(code)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConvert(t *testing.T) {
	tests := []struct {
		name, amount, rate, to, want string
	}{
		{"USD to EUR, two decimals", "1000.00", "0.921", "EUR", "921.00"},
		{"rounds half away from zero", "10.00", "0.12345", "USD", "1.23"},
		{"half rounds up", "1.00", "2.675", "USD", "2.68"},
		{"negative half rounds away from zero", "-1.00", "0.005", "USD", "-0.01"},
		{"to JPY has no decimals", "100.00", "155.555", "JPY", "15556"},
		{"to KWD has three decimals", "1000.00", "0.30712345", "KWD", "307.123"},
		{"from JPY", "15556", "0.0064286", "USD", "100.00"},
		{"tiny rate", "1000000", "0.0000187", "KWD", "18.700"},
		{"large rate to PKR", "950.00", "278.4567", "PKR", "264533.87"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Convert(decimal.RequireFromString(tt.amount), decimal.RequireFromString(tt.rate), fxCur(t, tt.to))
			if err != nil {
				t.Fatal(err)
			}
			if want := decimal.RequireFromString(tt.want); !got.Equal(want) {
				t.Fatalf("got %s, want %s", got, want)
			}
		})
	}
	for _, bad := range []string{"0", "-1"} {
		if _, err := Convert(decimal.NewFromInt(1), decimal.RequireFromString(bad), fxCur(t, "USD")); err == nil {
			t.Fatalf("rate %s: expected an error, never a silent conversion", bad)
		}
	}
}

func TestInverseAndCrossRates(t *testing.T) {
	tests := []struct {
		name string
		fn   func() (decimal.Decimal, error)
		want string
	}{
		{"inverse of 4", func() (decimal.Decimal, error) { return InverseRate(decimal.NewFromInt(4)) }, "0.25"},
		{"inverse of 278.5 keeps 12 places", func() (decimal.Decimal, error) { return InverseRate(decimal.RequireFromString("278.5")) }, "0.003590664273"},
		{"inverse of 3 rounds at 12 places", func() (decimal.Decimal, error) { return InverseRate(decimal.NewFromInt(3)) }, "0.333333333333"},
		{"cross EUR→PKR through USD", func() (decimal.Decimal, error) {
			return CrossRate(decimal.RequireFromString("0.92"), decimal.RequireFromString("278.5"))
		}, "302.717391304348"},
		{"cross JPY→KWD", func() (decimal.Decimal, error) {
			return CrossRate(decimal.RequireFromString("155"), decimal.RequireFromString("0.307"))
		}, "0.001980645161"},
		{"implied rate", func() (decimal.Decimal, error) {
			return ImpliedRate(decimal.RequireFromString("400.00"), decimal.RequireFromString("111400.00"))
		}, "278.5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.fn()
			if err != nil {
				t.Fatal(err)
			}
			if want := decimal.RequireFromString(tt.want); !got.Equal(want) {
				t.Fatalf("got %s, want %s", got, want)
			}
		})
	}
	if _, err := InverseRate(decimal.Zero); err == nil {
		t.Fatal("inverse of 0 must fail")
	}
	if _, err := CrossRate(decimal.Zero, decimal.NewFromInt(1)); err == nil {
		t.Fatal("cross with a zero leg must fail")
	}
	if _, err := ImpliedRate(decimal.NewFromInt(1), decimal.Zero); err == nil {
		t.Fatal("implied rate with nothing received must fail")
	}
}

func TestSettle(t *testing.T) {
	tests := []struct {
		name                         string
		paid, credited, fee, market  string
		to                           string
		gross, actual, expected, gap string
	}{
		{
			name: "USD payment lands in EUR with a fee, small gain",
			paid: "1000.00", credited: "915.00", fee: "10.00", market: "0.92", to: "EUR",
			gross: "925.00", actual: "0.925", expected: "920.00", gap: "5.00",
		},
		{
			name: "loss",
			paid: "1000.00", credited: "270000.00", fee: "500.00", market: "278.5", to: "PKR",
			gross: "270500.00", actual: "270.5", expected: "278500.00", gap: "-8000.00",
		},
		{
			name: "no difference",
			paid: "500.00", credited: "460.00", fee: "0", market: "0.92", to: "EUR",
			gross: "460.00", actual: "0.92", expected: "460.00", gap: "0.00",
		},
		{
			name: "to JPY rounds the expected amount to whole yen",
			paid: "99.99", credited: "15500", fee: "0", market: "155.123", to: "JPY",
			gross: "15500", actual: "155.015501550155", expected: "15511", gap: "-11",
		},
		{
			name: "to KWD keeps three decimals",
			paid: "1000.00", credited: "306.500", fee: "0.250", market: "0.30712", to: "KWD",
			gross: "306.750", actual: "0.30675", expected: "307.120", gap: "-0.370",
		},
		{
			name: "same currency: rate 1, fee explains the gap",
			paid: "1000.00", credited: "995.00", fee: "5.00", market: "1", to: "USD",
			gross: "1000.00", actual: "1", expected: "1000.00", gap: "0.00",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := decimal.RequireFromString
			got, err := Settle(d(tt.paid), d(tt.credited), d(tt.fee), d(tt.market), fxCur(t, tt.to))
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range []struct {
				field     string
				got, want decimal.Decimal
			}{
				{"gross", got.Gross, d(tt.gross)}, {"actual", got.ActualRate, d(tt.actual)},
				{"expected", got.Expected, d(tt.expected)}, {"difference", got.Difference, d(tt.gap)},
			} {
				if !c.got.Equal(c.want) {
					t.Errorf("%s: got %s, want %s", c.field, c.got, c.want)
				}
			}
		})
	}
	if _, err := Settle(decimal.NewFromInt(1), decimal.NewFromInt(1), decimal.Zero, decimal.Zero, fxCur(t, "EUR")); err == nil {
		t.Fatal("a zero market rate must fail, never be treated as 1")
	}
}

func TestBalance(t *testing.T) {
	d := decimal.RequireFromString
	tests := []struct {
		name, code, opening string
		amounts             []string
		want                string
	}{
		{"no transactions", "USD", "100.00", nil, "100.00"},
		{"in and out", "USD", "0", []string{"950.00", "-25.50", "-0.50"}, "924.00"},
		{"negative card balance", "EUR", "0", []string{"-120.00"}, "-120.00"},
		{"JPY", "JPY", "1000", []string{"-1", "15500"}, "16499"},
		{"KWD", "KWD", "0.125", []string{"1.001", "-0.002"}, "1.124"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var amounts []decimal.Decimal
			for _, a := range tt.amounts {
				amounts = append(amounts, d(a))
			}
			if got := Balance(fxCur(t, tt.code), d(tt.opening), amounts...); !got.Equal(d(tt.want)) {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}
