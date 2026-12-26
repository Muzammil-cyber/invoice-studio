package payments

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"invoice-studio/api/internal/money"
)

func TestParseAmount(t *testing.T) {
	usd, _ := money.Lookup("USD")
	jpy, _ := money.Lookup("JPY")
	kwd, _ := money.Lookup("KWD")
	cases := []struct {
		c    money.Currency
		in   string
		want string // "" means rejected
	}{
		{usd, "950", "950"},
		{usd, " 950.50 ", "950.5"},
		{usd, "0.01", "0.01"},
		{usd, "10.005", ""},
		{usd, "0", ""},
		{usd, "-5", ""},
		{usd, "1e3", "1000"},
		{usd, "abc", ""},
		{usd, "1000000000000000", ""},
		{jpy, "1500", "1500"},
		{jpy, "1500.5", ""},
		{kwd, "1.125", "1.125"},
		{kwd, "1.1255", ""},
	}
	for _, tc := range cases {
		got, err := parseAmount(tc.c, "body.amount", tc.in)
		if tc.want == "" {
			if err == nil {
				t.Errorf("%s %q: expected an error, got %s", tc.c.Code, tc.in, got)
			}
			continue
		}
		if err != nil || got.String() != tc.want {
			t.Errorf("%s %q: got %s, %v; want %s", tc.c.Code, tc.in, got, err, tc.want)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	on := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	at := time.Date(2027, 1, 15, 10, 30, 0, 123456000, time.UTC)
	id := uuid.New()
	gotOn, gotAt, gotID, err := decodeCursor(encodeCursor(on, at, id))
	if err != nil || !gotOn.Equal(on) || !gotAt.Equal(at) || gotID != id {
		t.Fatalf("round trip: %v %v %v %v", gotOn, gotAt, gotID, err)
	}
	if _, _, _, err := decodeCursor("bm9wZQ"); err == nil {
		t.Fatal("expected a bad cursor to fail")
	}
}
