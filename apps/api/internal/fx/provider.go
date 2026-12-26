package fx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Provider fetches exchange rates from an outside source. Implementations must
// return rates as exact decimals (never via float64).
type Provider interface {
	// ID is stored as the source of every snapshot, e.g. "currency-api".
	ID() string
	// Name and Homepage are shown in Settings (attribution).
	Name() string
	Homepage() string
	// Historical reports whether Fetch accepts a past date.
	Historical() bool
	// Fetch returns rates for a date, or the latest ones when date is nil.
	Fetch(ctx context.Context, date *time.Time) (Snapshot, error)
}

// Snapshot is a set of rates from one provider: 1 Base = Rates[code] code.
type Snapshot struct {
	Base  string
	Date  time.Time
	Rates map[string]decimal.Decimal
}

// ErrNoHistory is returned by providers that only serve the latest rates.
var ErrNoHistory = errors.New("this provider only has the latest rates")

// Provider IDs accepted by FX_PROVIDER.
const (
	ProviderCurrencyAPI     = "currency-api"
	ProviderExchangeRateAPI = "exchangerate-api"
	ProviderNone            = "none"
	// SourceManual is the source of rates entered by hand.
	SourceManual = "manual"
)

// NewProvider returns the provider with the given ID. baseURL overrides the
// provider's default address (for mirrors and tests); "" keeps the default.
// ProviderNone returns a nil Provider: rates are then entered by hand only.
func NewProvider(id, baseURL string, client *http.Client) (Provider, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", ProviderCurrencyAPI:
		if baseURL == "" {
			baseURL = "https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api"
		}
		return &currencyAPI{base: strings.TrimRight(baseURL, "/"), client: client}, nil
	case ProviderExchangeRateAPI:
		if baseURL == "" {
			baseURL = "https://open.er-api.com/v6"
		}
		return &exchangeRateAPI{base: strings.TrimRight(baseURL, "/"), client: client}, nil
	case ProviderNone:
		return nil, nil
	default:
		return nil, fmt.Errorf("unknown FX_PROVIDER %q (use %s, %s or %s)", id, ProviderCurrencyAPI, ProviderExchangeRateAPI, ProviderNone)
	}
}

// currencyAPI reads the open, keyless currency-api (github.com/fawazahmed0/exchange-api),
// served from the jsDelivr CDN. It covers 150+ currencies including PKR and has
// daily history.
type currencyAPI struct {
	base   string
	client *http.Client
}

func (p *currencyAPI) ID() string       { return ProviderCurrencyAPI }
func (p *currencyAPI) Name() string     { return "Free Currency Exchange Rates API (fawazahmed0)" }
func (p *currencyAPI) Homepage() string { return "https://github.com/fawazahmed0/exchange-api" }
func (p *currencyAPI) Historical() bool { return true }

func (p *currencyAPI) Fetch(ctx context.Context, date *time.Time) (Snapshot, error) {
	version := "latest"
	if date != nil {
		version = date.Format(time.DateOnly)
	}
	var body map[string]json.RawMessage
	if err := getJSON(ctx, p.client, fmt.Sprintf("%s@%s/v1/currencies/usd.json", p.base, version), &body); err != nil {
		return Snapshot{}, err
	}
	var day string
	if err := json.Unmarshal(body["date"], &day); err != nil {
		return Snapshot{}, fmt.Errorf("rate provider sent no date: %w", err)
	}
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return Snapshot{}, fmt.Errorf("rate provider sent a bad date %q", day)
	}
	rates, err := decodeRates(body["usd"])
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Base: "USD", Date: d, Rates: rates}, nil
}

// exchangeRateAPI reads ExchangeRate-API's open access endpoint (no key,
// updated daily, 160+ currencies including PKR; attribution required). It has
// no history.
type exchangeRateAPI struct {
	base   string
	client *http.Client
}

func (p *exchangeRateAPI) ID() string       { return ProviderExchangeRateAPI }
func (p *exchangeRateAPI) Name() string     { return "Rates by Exchange Rate API" }
func (p *exchangeRateAPI) Homepage() string { return "https://www.exchangerate-api.com" }
func (p *exchangeRateAPI) Historical() bool { return false }

func (p *exchangeRateAPI) Fetch(ctx context.Context, date *time.Time) (Snapshot, error) {
	if date != nil {
		return Snapshot{}, ErrNoHistory
	}
	var body struct {
		Result         string          `json:"result"`
		ErrorType      string          `json:"error-type"`
		TimeLastUpdate int64           `json:"time_last_update_unix"`
		BaseCode       string          `json:"base_code"`
		Rates          json.RawMessage `json:"rates"`
	}
	if err := getJSON(ctx, p.client, p.base+"/latest/USD", &body); err != nil {
		return Snapshot{}, err
	}
	if body.Result != "success" {
		return Snapshot{}, fmt.Errorf("rate provider said %q (%s)", body.Result, body.ErrorType)
	}
	rates, err := decodeRates(body.Rates)
	if err != nil {
		return Snapshot{}, err
	}
	d := time.Unix(body.TimeLastUpdate, 0).UTC()
	return Snapshot{Base: strings.ToUpper(body.BaseCode), Date: time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), Rates: rates}, nil
}

func getJSON(ctx context.Context, client *http.Client, url string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "invoice-studio")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("rate provider answered %s", res.Status)
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, 4<<20))
	dec.UseNumber()
	return dec.Decode(dest)
}

// decodeRates reads {"code": number, …} exactly, upper-casing codes.
func decodeRates(raw json.RawMessage) (map[string]decimal.Decimal, error) {
	if len(raw) == 0 {
		return nil, errors.New("rate provider sent no rates")
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("rate provider sent unreadable rates: %w", err)
	}
	out := make(map[string]decimal.Decimal, len(m))
	for k, v := range m {
		n, ok := v.(json.Number)
		if !ok {
			continue
		}
		d, err := decimal.NewFromString(n.String())
		if err != nil || !d.IsPositive() {
			continue
		}
		out[strings.ToUpper(k)] = d
	}
	if len(out) == 0 {
		return nil, errors.New("rate provider sent no usable rates")
	}
	return out, nil
}
