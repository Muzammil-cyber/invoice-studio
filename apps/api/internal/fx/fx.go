// Package fx stores exchange-rate snapshots, fetches them from a configurable
// provider, and resolves the rate to use for a currency pair on a date (see
// docs/financial-rules.md, "Exchange rates"). A missing rate is an error that
// asks for one to be entered; it is never treated as 1.0.
package fx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// Pivot is the currency cross rates are derived through.
const Pivot = "USD"

// MaxRateAge is how far before the date it is needed a snapshot may be and still be used.
const MaxRateAge = 7 * 24 * time.Hour

// attemptEvery limits lazy refreshes: at most one provider call per date per interval.
const attemptEvery = 15 * time.Minute

const (
	settingReportingCurrency = "reporting_currency"
	settingStatus            = "fx_status"
)

// ErrorKind classifies an Error so the HTTP layer can pick a status code.
type ErrorKind int

const (
	Invalid ErrorKind = iota + 1
	// Unavailable: the rate provider is not configured or did not answer.
	Unavailable
)

// Error is a user-facing problem.
type Error struct {
	Kind    ErrorKind
	Field   string
	Message string
}

func (e *Error) Error() string { return e.Message }

func invalid(field, format string, args ...any) error {
	return &Error{Kind: Invalid, Field: field, Message: fmt.Sprintf(format, args...)}
}

// MissingRateError means no usable rate exists for a pair on a date.
type MissingRateError struct {
	Base, Quote string
	Date        time.Time
}

func (e *MissingRateError) Error() string {
	return fmt.Sprintf("There is no %s→%s exchange rate for %s. Enter one in Settings → Finance, or refresh rates there.",
		e.Base, e.Quote, e.Date.Format("2 Jan 2006"))
}

// Rate is a resolved rate: 1 Base = Rate Quote, as of Date.
type Rate struct {
	Base, Quote string
	Rate        decimal.Decimal
	Date        time.Time
	Source      string
	// Method is how the rate was found: identity, direct, inverse or cross.
	Method string
}

// FxRateUsed is a resolved rate as returned by the API.
type FxRateUsed struct {
	Base   string `json:"base" example:"USD"`
	Quote  string `json:"quote" example:"PKR"`
	Rate   string `json:"rate" example:"278.5" doc:"1 base = rate quote"`
	Date   string `json:"date" format:"date" doc:"Date of the snapshot the rate comes from"`
	Source string `json:"source" example:"currency-api" doc:"manual, the provider's ID, or both for a cross rate"`
	Method string `json:"method" enum:"identity,direct,inverse,cross" doc:"direct: stored for this pair; inverse: 1 ÷ the opposite pair; cross: through USD"`
}

// API returns the rate as sent to clients.
func (r Rate) API() FxRateUsed {
	return FxRateUsed{Base: r.Base, Quote: r.Quote, Rate: RateString(r.Rate), Date: r.Date.Format(time.DateOnly), Source: r.Source, Method: r.Method}
}

// RateString formats a rate without trailing zeros.
func RateString(d decimal.Decimal) string { return d.Round(money.RatePrecision).String() }

// Options configure a Service.
type Options struct {
	// StaleAfter is how old the newest rate may be before the provider is asked
	// again (FX_STALE_AFTER_HOURS). Default 24 hours.
	StaleAfter time.Duration
	Log        *slog.Logger
	// Now is the clock (tests); default time.Now.
	Now func() time.Time
}

// Service resolves, stores and refreshes rates.
type Service struct {
	pool       *pgxpool.Pool
	provider   Provider
	staleAfter time.Duration
	log        *slog.Logger
	now        func() time.Time

	mu       sync.Mutex
	attempts map[string]time.Time
	refresh  sync.Mutex
}

// New returns a Service. provider may be nil (manual rates only).
func New(pool *pgxpool.Pool, provider Provider, o Options) *Service {
	if o.StaleAfter <= 0 {
		o.StaleAfter = 24 * time.Hour
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{pool: pool, provider: provider, staleAfter: o.StaleAfter, log: o.Log, now: o.Now, attempts: map[string]time.Time{}}
}

// Today is the current date (UTC) by the service's clock.
func (s *Service) Today() time.Time { return dateOf(s.now()) }

func dateOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func lookup(field, code string) (money.Currency, error) {
	c, err := money.Lookup(code)
	if err != nil {
		return money.Currency{}, invalid(field, "%q is not a supported currency. Pick one from the currency list.", code)
	}
	return c, nil
}

// Resolve returns the rate to convert base to quote on a date. When the newest
// stored rate is stale it asks the provider first (at most once per date every
// 15 minutes). With no usable rate it returns *MissingRateError.
func (s *Service) Resolve(ctx context.Context, base, quote string, on time.Time) (Rate, error) {
	return s.resolve(ctx, base, quote, on, true)
}

// ResolveStored is Resolve without asking the provider: only stored rates are
// used. For reports that need rates on many dates.
func (s *Service) ResolveStored(ctx context.Context, base, quote string, on time.Time) (Rate, error) {
	return s.resolve(ctx, base, quote, on, false)
}

func (s *Service) resolve(ctx context.Context, base, quote string, on time.Time, allowRefresh bool) (Rate, error) {
	b, err := lookup("base", base)
	if err != nil {
		return Rate{}, err
	}
	q, err := lookup("quote", quote)
	if err != nil {
		return Rate{}, err
	}
	on = dateOf(on)
	if b.Code == q.Code {
		return Rate{Base: b.Code, Quote: q.Code, Rate: decimal.NewFromInt(1), Date: on, Source: "identity", Method: "identity"}, nil
	}
	best, err := s.stored(ctx, b.Code, q.Code, on)
	if err != nil {
		return Rate{}, err
	}
	if allowRefresh && s.needsRefresh(best, on) {
		if fetchDate, ok := s.fetchDateFor(on); ok && s.mayAttempt(fetchDate) {
			if _, err := s.Refresh(ctx, fetchDate); err != nil {
				s.log.Warn("lazy exchange-rate refresh failed", "err", err)
			} else if best, err = s.stored(ctx, b.Code, q.Code, on); err != nil {
				return Rate{}, err
			}
		}
	}
	if best == nil {
		return Rate{}, &MissingRateError{Base: b.Code, Quote: q.Code, Date: on}
	}
	return *best, nil
}

// needsRefresh reports whether the provider should be asked before using best.
func (s *Service) needsRefresh(best *Rate, on time.Time) bool {
	if s.provider == nil {
		return false
	}
	if best == nil {
		return true
	}
	target := on
	if today := s.Today(); target.After(today) {
		target = today
	}
	staleDays := max(int(s.staleAfter/(24*time.Hour)), 1)
	return best.Date.Before(target.AddDate(0, 0, -staleDays))
}

// fetchDateFor returns the date to ask the provider for (nil = latest).
func (s *Service) fetchDateFor(on time.Time) (*time.Time, bool) {
	if !on.Before(s.Today().AddDate(0, 0, -1)) {
		return nil, true
	}
	if s.provider.Historical() {
		return &on, true
	}
	return nil, false
}

func (s *Service) mayAttempt(date *time.Time) bool {
	key := "latest"
	if date != nil {
		key = date.Format(time.DateOnly)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, ok := s.attempts[key]; ok && s.now().Sub(last) < attemptEvery {
		return false
	}
	s.attempts[key] = s.now()
	return true
}

// stored picks the best stored rate for base→quote on a date, or nil.
func (s *Service) stored(ctx context.Context, base, quote string, on time.Time) (*Rate, error) {
	// No clamp to "today": the owner's day may be ahead of UTC, and rates can't
	// be stored more than a day ahead anyway.
	rows, err := dbq.New(s.pool).FxCandidateRates(ctx, dbq.FxCandidateRatesParams{
		OnDate: on, NotBefore: on.Add(-MaxRateAge), Base: base, Quote: quote, Pivot: Pivot,
	})
	if err != nil {
		return nil, err
	}
	return Pick(base, quote, rows), nil
}

// Pick chooses the best rate for base→quote from snapshots (see the rules in
// docs/financial-rules.md): newest date first; then direct, inverse, cross;
// then manual before provider.
func Pick(base, quote string, rows []dbq.ExchangeRate) *Rate {
	type cand struct {
		r      Rate
		rank   int
		manual bool
	}
	var cands []cand
	add := func(r Rate, rank int, manual bool) { cands = append(cands, cand{r, rank, manual}) }

	// legs[c] is the best pivot→c rate (for cross rates).
	legs := map[string]cand{}
	setLeg := func(code string, c cand) {
		cur, ok := legs[code]
		if !ok || better(c.r.Date, c.rank, c.manual, cur.r.Date, cur.rank, cur.manual) {
			legs[code] = c
		}
	}
	for _, row := range rows {
		b, q := strings.TrimSpace(row.Base), strings.TrimSpace(row.Quote)
		manual := row.Source == SourceManual
		switch {
		case b == base && q == quote:
			add(Rate{Base: base, Quote: quote, Rate: row.Rate, Date: row.RateDate, Source: row.Source, Method: "direct"}, 0, manual)
		case b == quote && q == base:
			if inv, err := money.InverseRate(row.Rate); err == nil {
				add(Rate{Base: base, Quote: quote, Rate: inv, Date: row.RateDate, Source: row.Source, Method: "inverse"}, 1, manual)
			}
		}
		switch {
		case b == Pivot && (q == base || q == quote):
			setLeg(q, cand{Rate{Rate: row.Rate, Date: row.RateDate, Source: row.Source}, 0, manual})
		case q == Pivot && (b == base || b == quote):
			if inv, err := money.InverseRate(row.Rate); err == nil {
				setLeg(b, cand{Rate{Rate: inv, Date: row.RateDate, Source: row.Source}, 1, manual})
			}
		}
	}
	if base != Pivot && quote != Pivot {
		lb, okb := legs[base]
		lq, okq := legs[quote]
		if okb && okq {
			if r, err := money.CrossRate(lb.r.Rate, lq.r.Rate); err == nil {
				date := lb.r.Date
				if lq.r.Date.Before(date) {
					date = lq.r.Date
				}
				src := lb.r.Source
				if lq.r.Source != src {
					src = lb.r.Source + " + " + lq.r.Source
				}
				add(Rate{Base: base, Quote: quote, Rate: r, Date: date, Source: src, Method: "cross"}, 2, lb.manual && lq.manual)
			}
		}
	}
	if len(cands) == 0 {
		return nil
	}
	sort.SliceStable(cands, func(i, j int) bool {
		return better(cands[i].r.Date, cands[i].rank, cands[i].manual, cands[j].r.Date, cands[j].rank, cands[j].manual)
	})
	r := cands[0].r
	return &r
}

func better(d1 time.Time, rank1 int, manual1 bool, d2 time.Time, rank2 int, manual2 bool) bool {
	if !d1.Equal(d2) {
		return d1.After(d2)
	}
	if rank1 != rank2 {
		return rank1 < rank2
	}
	return manual1 && !manual2
}

// FxRefreshResult says what a refresh stored.
type FxRefreshResult struct {
	Source string    `json:"source" example:"currency-api"`
	Date   string    `json:"date" format:"date" doc:"The date the provider's rates are for"`
	Stored int       `json:"stored" doc:"How many new snapshots were saved (0 when that day's rates were already stored)"`
	At     time.Time `json:"at"`
}

// Refresh fetches rates from the provider (the latest when date is nil) and
// stores them as snapshots. It is safe to call from a background job.
func (s *Service) Refresh(ctx context.Context, date *time.Time) (FxRefreshResult, error) {
	if s.provider == nil {
		return FxRefreshResult{}, &Error{Kind: Unavailable, Message: "No rate provider is set up (FX_PROVIDER=none), so rates can only be entered by hand."}
	}
	s.refresh.Lock()
	defer s.refresh.Unlock()

	fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	snap, err := s.provider.Fetch(fctx, date)
	if err != nil {
		msg := fmt.Sprintf("Couldn't get rates from %s: %v. Try again later, or enter a rate by hand.", s.provider.Name(), err)
		if errors.Is(err, ErrNoHistory) {
			msg = fmt.Sprintf("%s only has today's rates. Enter older rates by hand.", s.provider.Name())
		}
		s.saveStatus(ctx, func(st *status) { st.LastError = msg; st.LastAttemptAt = ptr(s.now()) })
		return FxRefreshResult{}, &Error{Kind: Unavailable, Message: msg}
	}
	base := strings.ToUpper(snap.Base)
	stored := 0
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return FxRefreshResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := dbq.New(tx)
	for _, c := range money.All() {
		r, ok := snap.Rates[c.Code]
		if !ok || c.Code == base {
			continue
		}
		n, err := q.FxInsertProviderRate(ctx, dbq.FxInsertProviderRateParams{Base: base, Quote: c.Code, Rate: r.Round(money.RatePrecision), RateDate: dateOf(snap.Date), Source: s.provider.ID()})
		if err != nil {
			return FxRefreshResult{}, err
		}
		stored += int(n)
	}
	if err := tx.Commit(ctx); err != nil {
		return FxRefreshResult{}, err
	}
	now := s.now()
	res := FxRefreshResult{Source: s.provider.ID(), Date: dateOf(snap.Date).Format(time.DateOnly), Stored: stored, At: now}
	s.saveStatus(ctx, func(st *status) {
		st.LastError = ""
		st.LastAttemptAt = &now
		st.LastRefreshAt = &now
		st.LastRateDate = res.Date
	})
	return res, nil
}

func ptr[T any](v T) *T { return &v }

type status struct {
	LastRefreshAt *time.Time `json:"lastRefreshAt,omitempty"`
	LastAttemptAt *time.Time `json:"lastAttemptAt,omitempty"`
	LastRateDate  string     `json:"lastRateDate,omitempty"`
	LastError     string     `json:"lastError,omitempty"`
}

func (s *Service) loadStatus(ctx context.Context) status {
	var st status
	raw, err := dbq.New(s.pool).FxGetSetting(ctx, settingStatus)
	if err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	return st
}

func (s *Service) saveStatus(ctx context.Context, fn func(*status)) {
	st := s.loadStatus(ctx)
	fn(&st)
	raw, _ := json.Marshal(st)
	if err := dbq.New(s.pool).FxPutSetting(ctx, dbq.FxPutSettingParams{Key: settingStatus, Value: raw}); err != nil {
		s.log.Warn("save exchange-rate status", "err", err)
	}
}

// FxProviderStatus describes the configured rate provider.
type FxProviderStatus struct {
	Configured      bool       `json:"configured" doc:"false when FX_PROVIDER=none: rates are entered by hand only"`
	ID              string     `json:"id" example:"currency-api"`
	Name            string     `json:"name"`
	Homepage        string     `json:"homepage"`
	Historical      bool       `json:"historical" doc:"The provider can fetch rates for past dates"`
	StaleAfterHours int        `json:"staleAfterHours" doc:"Rates older than this are refreshed when needed"`
	LastRefreshAt   *time.Time `json:"lastRefreshAt,omitempty"`
	LastRateDate    string     `json:"lastRateDate,omitempty" doc:"Date of the newest rates fetched"`
	LastError       string     `json:"lastError,omitempty" doc:"Why the last refresh failed, if it did"`
}

// Status returns the provider's status.
func (s *Service) Status(ctx context.Context) FxProviderStatus {
	out := FxProviderStatus{ID: ProviderNone, StaleAfterHours: int(s.staleAfter / time.Hour)}
	if s.provider != nil {
		out.Configured = true
		out.ID, out.Name, out.Homepage, out.Historical = s.provider.ID(), s.provider.Name(), s.provider.Homepage(), s.provider.Historical()
	}
	st := s.loadStatus(ctx)
	out.LastRefreshAt, out.LastRateDate, out.LastError = st.LastRefreshAt, st.LastRateDate, st.LastError
	return out
}

// FxRateSnapshot is a stored rate.
type FxRateSnapshot struct {
	ID        uuid.UUID `json:"id"`
	Base      string    `json:"base" example:"USD"`
	Quote     string    `json:"quote" example:"PKR"`
	Rate      string    `json:"rate" example:"278.5"`
	Date      string    `json:"date" format:"date"`
	Source    string    `json:"source" example:"manual"`
	FetchedAt time.Time `json:"fetchedAt"`
}

func toSnapshot(r dbq.ExchangeRate) FxRateSnapshot {
	return FxRateSnapshot{ID: r.ID, Base: strings.TrimSpace(r.Base), Quote: strings.TrimSpace(r.Quote), Rate: RateString(r.Rate), Date: r.RateDate.Format(time.DateOnly), Source: r.Source, FetchedAt: r.FetchedAt}
}

// FxManualRateInput is a rate entered by hand.
type FxManualRateInput struct {
	Base  string `json:"base" example:"USD"`
	Quote string `json:"quote" example:"PKR"`
	Rate  string `json:"rate" example:"278.50" doc:"How many units of quote one unit of base buys"`
	Date  string `json:"date" format:"date" example:"2027-01-15"`
}

// ParseRate parses a positive rate with at most 12 decimal places.
func ParseRate(field, s string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil {
		return decimal.Zero, invalid(field, "Enter the rate as a number, for example 278.50.")
	}
	if !d.IsPositive() {
		return decimal.Zero, invalid(field, "The rate must be more than zero.")
	}
	if !d.Round(money.RatePrecision).Equal(d) {
		return decimal.Zero, invalid(field, "Use at most %d decimal places for the rate.", money.RatePrecision)
	}
	if d.GreaterThanOrEqual(decimal.New(1, 15)) {
		return decimal.Zero, invalid(field, "The rate is too large. Check that base and quote are the right way round.")
	}
	return d, nil
}

// AddManualRate stores a rate entered by hand as a new snapshot. Earlier
// entries are kept; for the same pair and date the newest one is used.
func (s *Service) AddManualRate(ctx context.Context, in FxManualRateInput) (FxRateSnapshot, error) {
	return s.addManualRate(ctx, dbq.New(s.pool), in, "body.")
}

// AddManualRateTx is AddManualRate inside a caller's transaction. prefix is put
// before field names in errors (e.g. "body.").
func (s *Service) AddManualRateTx(ctx context.Context, q *dbq.Queries, in FxManualRateInput, prefix string) (FxRateSnapshot, error) {
	return s.addManualRate(ctx, q, in, prefix)
}

func (s *Service) addManualRate(ctx context.Context, q *dbq.Queries, in FxManualRateInput, prefix string) (FxRateSnapshot, error) {
	b, err := lookup(prefix+"base", in.Base)
	if err != nil {
		return FxRateSnapshot{}, err
	}
	qc, err := lookup(prefix+"quote", in.Quote)
	if err != nil {
		return FxRateSnapshot{}, err
	}
	if b.Code == qc.Code {
		return FxRateSnapshot{}, invalid(prefix+"quote", "Pick two different currencies.")
	}
	rate, err := ParseRate(prefix+"rate", in.Rate)
	if err != nil {
		return FxRateSnapshot{}, err
	}
	d, err := time.Parse(time.DateOnly, strings.TrimSpace(in.Date))
	if err != nil {
		return FxRateSnapshot{}, invalid(prefix+"date", "Enter the date as YYYY-MM-DD.")
	}
	if d.After(s.Today().AddDate(0, 0, 1)) {
		return FxRateSnapshot{}, invalid(prefix+"date", "Rates can't be dated in the future. Use today's date or earlier.")
	}
	row, err := q.FxInsertManualRate(ctx, dbq.FxInsertManualRateParams{Base: b.Code, Quote: qc.Code, Rate: rate, RateDate: d})
	if err != nil {
		return FxRateSnapshot{}, err
	}
	raw, _ := json.Marshal(map[string]any{"base": b.Code, "quote": qc.Code, "rate": rate.String(), "date": in.Date})
	if err := q.FxAddAudit(ctx, dbq.FxAddAuditParams{Action: "fx.rate_entered", EntityType: "exchange_rate", EntityID: &row.ID, Data: raw}); err != nil {
		return FxRateSnapshot{}, err
	}
	return toSnapshot(row), nil
}

// RateFilter selects stored rates. Empty fields don't filter.
type RateFilter struct {
	Currency string // either side of the pair
	Quote    string
	Source   string
	Cursor   string
	Limit    int
}

// FxRatePage is one page of stored rates, newest first.
type FxRatePage struct {
	Items      []FxRateSnapshot `json:"items"`
	NextCursor string           `json:"nextCursor" doc:"Pass as cursor to get the next page; empty on the last page"`
}

// ListRates returns stored snapshots, newest first.
func (s *Service) ListRates(ctx context.Context, f RateFilter) (FxRatePage, error) {
	p := dbq.FxListRatesParams{}
	if f.Currency != "" {
		c, err := lookup("query.currency", f.Currency)
		if err != nil {
			return FxRatePage{}, err
		}
		p.Base = &c.Code
	}
	if f.Quote != "" {
		c, err := lookup("query.quote", f.Quote)
		if err != nil {
			return FxRatePage{}, err
		}
		p.Quote = &c.Code
	}
	if f.Source != "" {
		p.Source = &f.Source
	}
	if f.Cursor != "" {
		on, at, id, err := DecodeCursor(f.Cursor)
		if err != nil {
			return FxRatePage{}, invalid("query.cursor", "This page link has expired. Start again from the first page.")
		}
		p.CursorDate, p.CursorAt, p.CursorID = &on, &at, &id
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	p.RowLimit = int32(limit + 1) //nolint:gosec // at most 201
	rows, err := dbq.New(s.pool).FxListRates(ctx, p)
	if err != nil {
		return FxRatePage{}, err
	}
	out := FxRatePage{Items: make([]FxRateSnapshot, 0, len(rows))}
	for i, r := range rows {
		if i == limit {
			last := rows[limit-1]
			out.NextCursor = EncodeCursor(last.RateDate, last.FetchedAt, last.ID)
			break
		}
		out.Items = append(out.Items, toSnapshot(r))
	}
	return out, nil
}

// ReportingCurrency returns the reporting currency and whether it is the
// default (the default business profile's currency, or USD).
func (s *Service) ReportingCurrency(ctx context.Context) (string, bool, error) {
	q := dbq.New(s.pool)
	raw, err := q.FxGetSetting(ctx, settingReportingCurrency)
	if err == nil {
		var v struct {
			Currency string `json:"currency"`
		}
		if json.Unmarshal(raw, &v) == nil {
			if c, err := money.Lookup(v.Currency); err == nil {
				return c.Code, false, nil
			}
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	code, err := q.FxDefaultProfileCurrency(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return Pivot, true, nil
	}
	if err != nil {
		return "", false, err
	}
	if c, err := money.Lookup(code); err == nil {
		return c.Code, true, nil
	}
	return Pivot, true, nil
}

// Default conversion bases for screens that show money in the reporting currency.
const (
	BasisNone            = "none"
	BasisLatest          = "latest"
	BasisTransactionDate = "transaction_date"
)

// DefaultBasis is the conversion basis the owner chose for the dashboard and
// accounts: none (per currency), latest or transaction_date. Before one is
// chosen it is none; a reporting currency chosen before this setting existed
// counts as a choice to convert at the latest rates.
func (s *Service) DefaultBasis(ctx context.Context) (string, error) {
	raw, err := dbq.New(s.pool).FxGetSetting(ctx, settingReportingCurrency)
	if errors.Is(err, pgx.ErrNoRows) {
		return BasisNone, nil
	}
	if err != nil {
		return "", err
	}
	var v struct {
		Currency string  `json:"currency"`
		Basis    *string `json:"basis"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return BasisNone, nil
	}
	if v.Basis == nil {
		return BasisLatest, nil
	}
	switch *v.Basis {
	case BasisLatest, BasisTransactionDate:
		return *v.Basis, nil
	}
	return BasisNone, nil
}

// SetReportingCurrency changes the reporting currency, keeping the default basis.
func (s *Service) SetReportingCurrency(ctx context.Context, code string) error {
	basis, err := s.DefaultBasis(ctx)
	if err != nil {
		return err
	}
	return s.SetReportingSettings(ctx, code, basis)
}

// SetReportingSettings changes the reporting currency and the default conversion basis.
func (s *Service) SetReportingSettings(ctx context.Context, code, basis string) error {
	c, err := lookup("body.reportingCurrency", code)
	if err != nil {
		return err
	}
	switch basis {
	case BasisNone, BasisLatest, BasisTransactionDate:
	default:
		return invalid("body.defaultBasis", "Choose none, latest or transaction_date.")
	}
	raw, _ := json.Marshal(map[string]string{"currency": c.Code, "basis": basis})
	q := dbq.New(s.pool)
	if err := q.FxPutSetting(ctx, dbq.FxPutSettingParams{Key: settingReportingCurrency, Value: raw}); err != nil {
		return err
	}
	return q.FxAddAudit(ctx, dbq.FxAddAuditParams{Action: "finance.reporting_currency_changed", EntityType: "app_settings", Data: raw})
}
