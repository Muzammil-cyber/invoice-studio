package fx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/database/dbtest"
)

func day(s string) time.Time {
	return time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, mustDays(s))
}

func mustDays(s string) int {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return int(t.Sub(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)).Hours() / 24)
}

func row(base, quote, rate, date, source string) dbq.ExchangeRate {
	return dbq.ExchangeRate{Base: base, Quote: quote, Rate: decimal.RequireFromString(rate), RateDate: day(date), Source: source}
}

func TestPick(t *testing.T) {
	tests := []struct {
		name        string
		base, quote string
		rows        []dbq.ExchangeRate
		want        string // rate, or "" for none
		method      string
		date        string
		source      string
	}{
		{"nothing", "USD", "EUR", nil, "", "", "", ""},
		{"direct", "USD", "EUR", []dbq.ExchangeRate{row("USD", "EUR", "0.92", "2027-01-10", "currency-api")}, "0.92", "direct", "2027-01-10", "currency-api"},
		{"inverse", "EUR", "USD", []dbq.ExchangeRate{row("USD", "EUR", "0.8", "2027-01-10", "currency-api")}, "1.25", "inverse", "2027-01-10", "currency-api"},
		{
			"cross through USD takes the older leg's date", "EUR", "PKR",
			[]dbq.ExchangeRate{row("USD", "PKR", "280", "2027-01-10", "currency-api"), row("USD", "EUR", "0.8", "2027-01-09", "currency-api")},
			"350", "cross", "2027-01-09", "currency-api",
		},
		{
			"cross from mixed sources says so", "EUR", "PKR",
			[]dbq.ExchangeRate{row("USD", "PKR", "280", "2027-01-10", "manual"), row("USD", "EUR", "0.8", "2027-01-10", "currency-api")},
			"350", "cross", "2027-01-10", "currency-api + manual",
		},
		{
			"newer cross beats older direct", "EUR", "PKR",
			[]dbq.ExchangeRate{
				row("USD", "PKR", "280", "2027-01-10", "currency-api"), row("USD", "EUR", "0.8", "2027-01-10", "currency-api"),
				row("EUR", "PKR", "300", "2027-01-05", "manual"),
			},
			"350", "cross", "2027-01-10", "currency-api",
		},
		{
			"same day: direct beats cross", "EUR", "PKR",
			[]dbq.ExchangeRate{
				row("USD", "PKR", "280", "2027-01-10", "currency-api"), row("USD", "EUR", "0.8", "2027-01-10", "currency-api"),
				row("EUR", "PKR", "349", "2027-01-10", "manual"),
			},
			"349", "direct", "2027-01-10", "manual",
		},
		{
			"same day and method: manual beats provider", "USD", "EUR",
			[]dbq.ExchangeRate{row("USD", "EUR", "0.92", "2027-01-10", "currency-api"), row("USD", "EUR", "0.93", "2027-01-10", "manual")},
			"0.93", "direct", "2027-01-10", "manual",
		},
		{
			"same day manual entries: the first row (newest fetched) wins", "USD", "EUR",
			[]dbq.ExchangeRate{row("USD", "EUR", "0.95", "2027-01-10", "manual"), row("USD", "EUR", "0.93", "2027-01-10", "manual")},
			"0.95", "direct", "2027-01-10", "manual",
		},
		{"one leg only: no cross", "EUR", "PKR", []dbq.ExchangeRate{row("USD", "PKR", "280", "2027-01-10", "currency-api")}, "", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Pick(tt.base, tt.quote, tt.rows)
			if tt.want == "" {
				if got != nil {
					t.Fatalf("expected no rate, got %+v", got)
				}
				return
			}
			if got == nil {
				t.Fatal("expected a rate, got none")
			}
			if !got.Rate.Equal(decimal.RequireFromString(tt.want)) || got.Method != tt.method || got.Date.Format(time.DateOnly) != tt.date || got.Source != tt.source {
				t.Fatalf("got %s %s %s %s, want %s %s %s %s", got.Rate, got.Method, got.Date.Format(time.DateOnly), got.Source, tt.want, tt.method, tt.date, tt.source)
			}
		})
	}
}

func TestCurrencyAPIProvider(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"date":"2027-01-15","usd":{"pkr":278.512345678901,"eur":0.92,"jpy":155,"btc":0.00001,"bad":"x"}}`))
	}))
	defer srv.Close()
	p, err := NewProvider(ProviderCurrencyAPI, srv.URL+"/npm/currency-api", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	d := day("2027-01-15")
	snap, err := p.Fetch(context.Background(), &d)
	if err != nil {
		t.Fatal(err)
	}
	if path != "/npm/currency-api@2027-01-15/v1/currencies/usd.json" {
		t.Fatalf("path %s", path)
	}
	if snap.Base != "USD" || !snap.Date.Equal(d) || snap.Rates["PKR"].String() != "278.512345678901" || snap.Rates["JPY"].String() != "155" {
		t.Fatalf("snapshot %+v", snap)
	}
	if _, ok := snap.Rates["BAD"]; ok {
		t.Fatal("non-numeric rates are skipped")
	}
	if _, err := p.Fetch(context.Background(), nil); err != nil || path != "/npm/currency-api@latest/v1/currencies/usd.json" {
		t.Fatalf("latest: %v %s", err, path)
	}
}

func TestExchangeRateAPIProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v6/latest/USD" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"result":"success","time_last_update_unix":1799971200,"base_code":"USD","rates":{"USD":1,"PKR":278.4,"EUR":0.92}}`))
	}))
	defer srv.Close()
	p, _ := NewProvider(ProviderExchangeRateAPI, srv.URL+"/v6", srv.Client())
	snap, err := p.Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Rates["PKR"].String() != "278.4" || snap.Date.Format(time.DateOnly) != "2027-01-15" {
		t.Fatalf("snapshot %+v", snap)
	}
	d := day("2027-01-01")
	if _, err := p.Fetch(context.Background(), &d); !errors.Is(err, ErrNoHistory) {
		t.Fatalf("history: %v", err)
	}
	if p, err := NewProvider(ProviderNone, "", nil); p != nil || err != nil {
		t.Fatal("none is a nil provider")
	}
	if _, err := NewProvider("nope", "", nil); err == nil {
		t.Fatal("unknown provider")
	}
}

// fakeProvider serves fixed USD rates and counts calls.
type fakeProvider struct {
	calls atomic.Int32
	date  time.Time
	fail  bool
}

func (p *fakeProvider) ID() string       { return "fake" }
func (p *fakeProvider) Name() string     { return "Fake rates" }
func (p *fakeProvider) Homepage() string { return "https://example.com" }
func (p *fakeProvider) Historical() bool { return true }
func (p *fakeProvider) Fetch(_ context.Context, date *time.Time) (Snapshot, error) {
	p.calls.Add(1)
	if p.fail {
		return Snapshot{}, errors.New("offline")
	}
	d := p.date
	if date != nil {
		d = *date
	}
	return Snapshot{Base: "USD", Date: d, Rates: map[string]decimal.Decimal{
		"EUR": decimal.RequireFromString("0.8"), "PKR": decimal.RequireFromString("280"), "JPY": decimal.RequireFromString("150"),
	}}, nil
}

func TestResolveAndRefresh(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	now := day("2027-01-15").Add(10 * time.Hour)
	clock := func() time.Time { return now }

	t.Run("no provider and no rate: missing, never 1.0", func(t *testing.T) {
		s := New(pool, nil, Options{Now: clock})
		_, err := s.Resolve(ctx, "USD", "EUR", now)
		var missing *MissingRateError
		if !errors.As(err, &missing) || missing.Base != "USD" || missing.Quote != "EUR" {
			t.Fatalf("got %v", err)
		}
		if _, err := s.Refresh(ctx, nil); err == nil {
			t.Fatal("refresh without a provider must explain itself")
		}
		r, err := s.Resolve(ctx, "EUR", "EUR", now)
		if err != nil || r.Method != "identity" || !r.Rate.Equal(decimal.NewFromInt(1)) {
			t.Fatalf("identity: %+v %v", r, err)
		}
	})

	t.Run("lazy refresh once, then from storage", func(t *testing.T) {
		p := &fakeProvider{date: day("2027-01-15")}
		s := New(pool, p, Options{Now: clock})
		r, err := s.Resolve(ctx, "EUR", "PKR", now)
		if err != nil {
			t.Fatal(err)
		}
		if r.Rate.String() != "350" || r.Method != "cross" || r.Source != "fake" {
			t.Fatalf("rate %+v", r)
		}
		if _, err := s.Resolve(ctx, "PKR", "EUR", now); err != nil {
			t.Fatal(err)
		}
		if n := p.calls.Load(); n != 1 {
			t.Fatalf("provider called %d times, want 1", n)
		}
		st := s.Status(ctx)
		if !st.Configured || st.LastRateDate != "2027-01-15" || st.LastError != "" {
			t.Fatalf("status %+v", st)
		}
	})

	t.Run("manual rate beats the provider on the same day; old manual entries are kept", func(t *testing.T) {
		s := New(pool, nil, Options{Now: clock})
		if _, err := s.AddManualRate(ctx, FxManualRateInput{Base: "USD", Quote: "EUR", Rate: "0.81", Date: "2027-01-15"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddManualRate(ctx, FxManualRateInput{Base: "USD", Quote: "EUR", Rate: "0.82", Date: "2027-01-15"}); err != nil {
			t.Fatal(err)
		}
		r, err := s.Resolve(ctx, "USD", "EUR", now)
		if err != nil || r.Rate.String() != "0.82" || r.Source != SourceManual {
			t.Fatalf("got %+v %v", r, err)
		}
		page, err := s.ListRates(ctx, RateFilter{Source: SourceManual})
		if err != nil || len(page.Items) != 2 {
			t.Fatalf("manual snapshots kept: %+v %v", page, err)
		}
	})

	t.Run("provider refetch keeps the first snapshot of a day", func(t *testing.T) {
		p := &fakeProvider{date: day("2027-01-15")}
		s := New(pool, p, Options{Now: clock})
		res, err := s.Refresh(ctx, nil)
		if err != nil || res.Stored != 0 {
			t.Fatalf("second fetch of a stored day: %+v %v", res, err)
		}
	})

	t.Run("stale rates are refreshed; offline provider falls back to stored", func(t *testing.T) {
		later := day("2027-01-19").Add(time.Hour)
		p := &fakeProvider{fail: true}
		s := New(pool, p, Options{Now: func() time.Time { return later }})
		r, err := s.Resolve(ctx, "USD", "JPY", later)
		if err != nil || r.Date.Format(time.DateOnly) != "2027-01-15" {
			t.Fatalf("fallback: %+v %v", r, err)
		}
		if p.calls.Load() != 1 {
			t.Fatal("a stale rate triggers one refresh attempt")
		}
		// Throttled: a second resolve within 15 minutes doesn't call again.
		if _, err := s.Resolve(ctx, "USD", "JPY", later); err != nil || p.calls.Load() != 1 {
			t.Fatalf("throttle: calls %d %v", p.calls.Load(), err)
		}
		if st := s.Status(ctx); st.LastError == "" {
			t.Fatal("the failure is shown in Settings")
		}
	})

	t.Run("rates older than 7 days are not used", func(t *testing.T) {
		far := day("2027-02-10")
		s := New(pool, nil, Options{Now: func() time.Time { return far }})
		var missing *MissingRateError
		if _, err := s.Resolve(ctx, "USD", "JPY", far); !errors.As(err, &missing) {
			t.Fatalf("got %v", err)
		}
		if _, err := s.ResolveStored(ctx, "USD", "JPY", day("2027-01-20")); err != nil {
			t.Fatalf("within 7 days: %v", err)
		}
	})

	t.Run("past dates fetch history", func(t *testing.T) {
		p := &fakeProvider{}
		s := New(pool, p, Options{Now: clock})
		r, err := s.Resolve(ctx, "USD", "PKR", day("2026-11-03"))
		if err != nil || r.Date.Format(time.DateOnly) != "2026-11-03" || p.calls.Load() != 1 {
			t.Fatalf("history: %+v %v calls %d", r, err, p.calls.Load())
		}
	})

	t.Run("manual input validation", func(t *testing.T) {
		s := New(pool, nil, Options{Now: clock})
		for _, in := range []FxManualRateInput{
			{Base: "USD", Quote: "USD", Rate: "1", Date: "2027-01-15"},
			{Base: "USD", Quote: "EUR", Rate: "0", Date: "2027-01-15"},
			{Base: "USD", Quote: "EUR", Rate: "abc", Date: "2027-01-15"},
			{Base: "USD", Quote: "EUR", Rate: "0.9", Date: "2027-03-01"},
			{Base: "XXX", Quote: "EUR", Rate: "0.9", Date: "2027-01-15"},
			{Base: "USD", Quote: "EUR", Rate: "0.1234567890123", Date: "2027-01-15"},
		} {
			var fe *Error
			if _, err := s.AddManualRate(ctx, in); !errors.As(err, &fe) || fe.Kind != Invalid {
				t.Errorf("%+v: got %v", in, err)
			}
		}
	})

	t.Run("reporting currency defaults to the default profile's currency", func(t *testing.T) {
		s := New(pool, nil, Options{Now: clock})
		if code, def, err := s.ReportingCurrency(ctx); err != nil || code != "USD" || !def {
			t.Fatalf("no profile: %s %v %v", code, def, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO business_profiles (name, is_default, default_currency) VALUES ('Studio', true, 'EUR')`); err != nil {
			t.Fatal(err)
		}
		if code, def, _ := s.ReportingCurrency(ctx); code != "EUR" || !def {
			t.Fatalf("profile default: %s %v", code, def)
		}
		if err := s.SetReportingCurrency(ctx, "JPY"); err != nil {
			t.Fatal(err)
		}
		if code, def, _ := s.ReportingCurrency(ctx); code != "JPY" || def {
			t.Fatalf("chosen: %s %v", code, def)
		}
		if err := s.SetReportingCurrency(ctx, "nope"); err == nil {
			t.Fatal("unknown currency")
		}
	})

	t.Run("default conversion basis", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `DELETE FROM app_settings WHERE key = 'reporting_currency'`); err != nil {
			t.Fatal(err)
		}
		s := New(pool, nil, Options{Now: clock})
		if b, err := s.DefaultBasis(ctx); err != nil || b != BasisNone {
			t.Fatalf("nothing chosen: %q %v", b, err)
		}
		// A reporting currency saved before the basis setting existed means "convert".
		if _, err := pool.Exec(ctx, `INSERT INTO app_settings (key, value) VALUES ('reporting_currency', '{"currency": "PKR"}')`); err != nil {
			t.Fatal(err)
		}
		if b, _ := s.DefaultBasis(ctx); b != BasisLatest {
			t.Fatalf("legacy setting: %q", b)
		}
		if err := s.SetReportingSettings(ctx, "PKR", BasisTransactionDate); err != nil {
			t.Fatal(err)
		}
		if b, _ := s.DefaultBasis(ctx); b != BasisTransactionDate {
			t.Fatalf("chosen: %q", b)
		}
		// Changing only the currency keeps the basis.
		if err := s.SetReportingCurrency(ctx, "EUR"); err != nil {
			t.Fatal(err)
		}
		if b, _ := s.DefaultBasis(ctx); b != BasisTransactionDate {
			t.Fatalf("kept: %q", b)
		}
		if err := s.SetReportingSettings(ctx, "EUR", "sometimes"); err == nil {
			t.Fatal("unknown basis")
		}
	})
}
