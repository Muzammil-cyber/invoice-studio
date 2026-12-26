package finance

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/fx"
	"invoice-studio/api/internal/money"
)

// Conversion bases for the overview. Totals are per currency unless a basis is chosen.
const (
	BasisNone            = "none"
	BasisLatest          = "latest"
	BasisTransactionDate = "transaction_date"
)

// OverviewFilter selects the overview's period and conversion basis.
type OverviewFilter struct {
	From, To string // YYYY-MM-DD; default the current month
	Basis    string // none (default), latest or transaction_date
	// AsOf is the report date (YYYY-MM-DD) in the owner's time zone; default
	// the earlier of To and today (UTC). It may be at most a day after today
	// (UTC), for time zones ahead of UTC.
	AsOf string
}

// FinanceCurrencyAmount is a total in one currency, optionally converted.
type FinanceCurrencyAmount struct {
	Currency  string `json:"currency" example:"USD"`
	Amount    string `json:"amount" example:"1250.00"`
	Converted string `json:"converted,omitempty" doc:"In the reporting currency, on the chosen basis. Empty when no basis is chosen or a rate is missing."`
	Share     string `json:"share,omitempty" example:"62.5" doc:"Percent of the converted total, when the total is complete"`
}

// FinanceConvertedTotal is a total in the reporting currency.
type FinanceConvertedTotal struct {
	Currency          string   `json:"currency"`
	Amount            string   `json:"amount"`
	Complete          bool     `json:"complete" doc:"false when some currencies had no rate and are left out"`
	MissingCurrencies []string `json:"missingCurrencies"`
}

// FinanceAmounts is a figure per currency, and converted when a basis is chosen.
type FinanceAmounts struct {
	ByCurrency []FinanceCurrencyAmount `json:"byCurrency"`
	Converted  *FinanceConvertedTotal  `json:"converted,omitempty"`
}

// FinanceGroupAmounts is a figure for one group (a client, a month, a fee source).
type FinanceGroupAmounts struct {
	Key     string         `json:"key"`
	Label   string         `json:"label"`
	Count   int            `json:"count"`
	Amounts FinanceAmounts `json:"amounts"`
}

// FinanceOverviewAccount is an account's balance on the overview.
type FinanceOverviewAccount struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Currency  string    `json:"currency"`
	Balance   string    `json:"balance"`
	Converted string    `json:"converted,omitempty" doc:"In the reporting currency at the rate on asOf, when a basis is chosen"`
}

// FinanceOverview holds the dashboard figures. Figures are per currency; the
// converted fields are filled only when a conversion basis is chosen.
type FinanceOverview struct {
	ReportingCurrency string                   `json:"reportingCurrency"`
	Basis             string                   `json:"basis" enum:"none,latest,transaction_date"`
	From              string                   `json:"from" format:"date"`
	To                string                   `json:"to" format:"date"`
	AsOf              string                   `json:"asOf" format:"date" doc:"Balances, and the latest basis, use rates on this date"`
	Accounts          []FinanceOverviewAccount `json:"accounts"`
	Balances          FinanceAmounts           `json:"balances" doc:"Money held in accounts that are not archived, per currency (currency distribution)"`
	Invoiced          FinanceAmounts           `json:"invoiced" doc:"Invoices issued in the period"`
	InvoicedCount     int                      `json:"invoicedCount"`
	Collected         FinanceAmounts           `json:"collected" doc:"Payments received in the period, by received date: every payment not voided, including any part left as client credit (shown as \"Payments received\"). The invoice summary's collectedThisMonth (\"Applied to invoices\") is only the part applied to invoices."`
	Outstanding       FinanceAmounts           `json:"outstanding" doc:"Unpaid balances of issued invoices, now"`
	OutstandingCount  int                      `json:"outstandingCount"`
	Overdue           FinanceAmounts           `json:"overdue"`
	OverdueCount      int                      `json:"overdueCount"`
	MoneyIn           FinanceAmounts           `json:"moneyIn" doc:"Into accounts in the period, without transfers and conversions between them"`
	MoneyOut          FinanceAmounts           `json:"moneyOut" doc:"Out of accounts in the period (positive amounts), fees included"`
	Fees              FinanceAmounts           `json:"fees" doc:"Fees in the period (positive amounts)"`
	FeesBySource      []FinanceGroupAmounts    `json:"feesBySource" doc:"Keys: settlement, transfer, conversion, other"`
	FxGainLoss        FinanceAmounts           `json:"fxGainLoss" doc:"Realised FX differences in the period: positive gain, negative loss"`
	RevenueByClient   []FinanceGroupAmounts    `json:"revenueByClient" doc:"Invoiced in the period, per client (up to 20)"`
	MonthlyIncome     []FinanceGroupAmounts    `json:"monthlyIncome" doc:"Payments received per month, the 12 months up to the period's end"`
	Expenses          FinanceAmounts           `json:"expenses" doc:"Expenses in the period, by expense date"`
	ExpenseCount      int                      `json:"expenseCount"`
	OperatingSurplus  FinanceAmounts           `json:"operatingSurplus" doc:"Payments received − expenses in the period. Fees and FX differences are shown on their own and not included."`
	RevenueByProject  []FinanceGroupAmounts    `json:"revenueByProject" doc:"Invoiced in the period, per project (up to 20). Key \"none\": invoices with no project; \"several\": invoices billing more than one project, never split"`
	RatesUsed         []fx.FxRateUsed          `json:"ratesUsed" doc:"Every rate used for converted figures"`
}

type entry struct {
	currency string
	date     time.Time
	amount   decimal.Decimal
}

// converter totals entries per currency and, with a basis, converts them.
type converter struct {
	ctx   context.Context
	fx    *fx.Service
	to    money.Currency
	basis string
	asOf  time.Time
	cache map[string]*fx.Rate
	used  map[string]fx.Rate
}

func (cv *converter) rate(cur string, on time.Time) (*fx.Rate, error) {
	key := cur + "|" + on.Format(time.DateOnly)
	if r, ok := cv.cache[key]; ok {
		return r, nil
	}
	// Many dates (transaction-date basis) use stored rates only, so a report
	// never fans out into hundreds of provider calls.
	resolve := cv.fx.Resolve
	if !on.Equal(cv.asOf) {
		resolve = cv.fx.ResolveStored
	}
	r, err := resolve(cv.ctx, cur, cv.to.Code, on)
	var missing *fx.MissingRateError
	switch {
	case errors.As(err, &missing):
		cv.cache[key] = nil
		return nil, nil
	case err != nil:
		return nil, err
	}
	cv.cache[key] = &r
	if r.Method != "identity" {
		cv.used[r.Base+"|"+r.Quote+"|"+r.Date.Format(time.DateOnly)+"|"+r.Source] = r
	}
	return &r, nil
}

// amounts totals entries. position says the figure is a position (balances),
// which is always converted at asOf.
func (cv *converter) amounts(entries []entry, position bool) (FinanceAmounts, error) {
	sums := map[string]decimal.Decimal{}
	conv := map[string]decimal.Decimal{}
	missing := map[string]bool{}
	for _, e := range entries {
		c := currencyOf(e.currency)
		sums[c.Code] = sums[c.Code].Add(e.amount)
		if cv.basis == BasisNone || missing[c.Code] {
			continue
		}
		on := cv.asOf
		if cv.basis == BasisTransactionDate && !position {
			on = e.date
		}
		r, err := cv.rate(c.Code, on)
		if err != nil {
			return FinanceAmounts{}, err
		}
		if r == nil {
			missing[c.Code] = true
			continue
		}
		v, err := money.Convert(e.amount, r.Rate, cv.to)
		if err != nil {
			return FinanceAmounts{}, err
		}
		conv[c.Code] = conv[c.Code].Add(v)
	}
	codes := make([]string, 0, len(sums))
	for code := range sums {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	out := FinanceAmounts{ByCurrency: make([]FinanceCurrencyAmount, 0, len(codes))}
	total := decimal.Zero
	for _, code := range codes {
		c := currencyOf(code)
		a := FinanceCurrencyAmount{Currency: code, Amount: amountString(c, sums[code])}
		if cv.basis != BasisNone && !missing[code] {
			a.Converted = amountString(cv.to, conv[code])
			total = total.Add(conv[code])
		}
		out.ByCurrency = append(out.ByCurrency, a)
	}
	if cv.basis == BasisNone {
		return out, nil
	}
	miss := make([]string, 0, len(missing))
	for code := range missing {
		miss = append(miss, code)
	}
	sort.Strings(miss)
	out.Converted = &FinanceConvertedTotal{Currency: cv.to.Code, Amount: amountString(cv.to, total), Complete: len(miss) == 0, MissingCurrencies: miss}
	if len(miss) == 0 && total.IsPositive() {
		for i, code := range codes {
			if c, ok := conv[code]; ok && !c.IsNegative() {
				out.ByCurrency[i].Share = c.Mul(decimal.NewFromInt(100)).DivRound(total, 3).Round(1).StringFixed(1)
			}
		}
	}
	return out, nil
}

func (cv *converter) grouped(keys []string, labels map[string]string, counts map[string]int, groups map[string][]entry) ([]FinanceGroupAmounts, error) {
	out := make([]FinanceGroupAmounts, 0, len(keys))
	for _, k := range keys {
		a, err := cv.amounts(groups[k], false)
		if err != nil {
			return nil, err
		}
		out = append(out, FinanceGroupAmounts{Key: k, Label: labels[k], Count: counts[k], Amounts: a})
	}
	return out, nil
}

func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// period is a validated report period with its converter.
type period struct {
	from, to, asOf, today time.Time
	basis, reporting      string
	cv                    *converter
}

// period validates a report's dates and basis (see OverviewFilter) and builds its converter.
func (s *Service) period(ctx context.Context, f OverviewFilter) (period, error) {
	today := s.fx.Today()
	p := period{today: today, from: monthStart(today), to: monthStart(today).AddDate(0, 1, -1)}
	var err error
	if f.From != "" {
		if p.from, err = parseDate("query.from", f.From); err != nil {
			return p, err
		}
	}
	if f.To != "" {
		if p.to, err = parseDate("query.to", f.To); err != nil {
			return p, err
		}
	}
	if p.to.Before(p.from) {
		return p, invalid("query.to", "The end date is before the start date. Pick an end date on or after %s.", formatDate(p.from))
	}
	if p.to.Sub(p.from) > 20*366*24*time.Hour {
		return p, invalid("query.from", "Pick a period of at most 20 years.")
	}
	p.basis = strings.TrimSpace(f.Basis)
	if p.basis == "" {
		p.basis = BasisNone
	}
	if p.basis != BasisNone && p.basis != BasisLatest && p.basis != BasisTransactionDate {
		return p, invalid("query.basis", "Pick a conversion basis: none, latest or transaction_date.")
	}
	p.asOf = p.to
	if p.asOf.After(today) {
		p.asOf = today
	}
	if f.AsOf != "" {
		if p.asOf, err = parseDate("query.asOf", f.AsOf); err != nil {
			return p, err
		}
		if p.asOf.After(today.AddDate(0, 0, 1)) {
			return p, invalid("query.asOf", "The report date can't be in the future. Use today or earlier.")
		}
	}
	if p.reporting, _, err = s.fx.ReportingCurrency(ctx); err != nil {
		return p, err
	}
	p.cv = &converter{ctx: ctx, fx: s.fx, to: currencyOf(p.reporting), basis: p.basis, asOf: p.asOf, cache: map[string]*fx.Rate{}, used: map[string]fx.Rate{}}
	return p, nil
}

// ratesUsed lists every rate the converter used, by base currency then newest first.
func (cv *converter) ratesUsed() []fx.FxRateUsed {
	out := make([]fx.FxRateUsed, 0, len(cv.used))
	for _, r := range cv.used {
		out = append(out, r.API())
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Base != b.Base {
			return a.Base < b.Base
		}
		if a.Date != b.Date {
			return a.Date > b.Date
		}
		return a.Source < b.Source
	})
	return out
}

// Overview returns the dashboard figures for a period.
func (s *Service) Overview(ctx context.Context, f OverviewFilter) (FinanceOverview, error) {
	p, err := s.period(ctx, f)
	if err != nil {
		return FinanceOverview{}, err
	}
	from, to, asOf, today, basis, code, cv := p.from, p.to, p.asOf, p.today, p.basis, p.reporting, p.cv
	q := dbq.New(s.pool)
	out := FinanceOverview{ReportingCurrency: code, Basis: basis, From: dateString(from), To: dateString(to), AsOf: dateString(asOf)}

	// Accounts and balances.
	accts, err := q.FinanceListAccounts(ctx, dbq.FinanceListAccountsParams{RowLimit: 1000})
	if err != nil {
		return out, err
	}
	var balances []entry
	out.Accounts = make([]FinanceOverviewAccount, 0, len(accts))
	for _, a := range accts {
		c := currencyOf(a.Currency)
		bal := money.Balance(c, a.OpeningBalance, a.TransactionsTotal)
		oa := FinanceOverviewAccount{ID: a.ID, Name: a.Name, Kind: a.Kind, Currency: c.Code, Balance: amountString(c, bal)}
		if basis != BasisNone {
			r, err := cv.rate(c.Code, asOf)
			if err != nil {
				return out, err
			}
			if r != nil {
				v, _ := money.Convert(bal, r.Rate, cv.to)
				oa.Converted = amountString(cv.to, v)
			}
		}
		out.Accounts = append(out.Accounts, oa)
		balances = append(balances, entry{c.Code, asOf, bal})
	}
	if out.Balances, err = cv.amounts(balances, true); err != nil {
		return out, err
	}

	// Invoicing.
	inv, err := q.FinanceInvoicedEntries(ctx, dbq.FinanceInvoicedEntriesParams{FromDate: from, ToDate: to})
	if err != nil {
		return out, err
	}
	var invoiced []entry
	byClient := map[string][]entry{}
	clientNames := map[string]string{}
	clientCounts := map[string]int{}
	for _, r := range inv {
		e := entry{r.Currency, r.OnDate, r.Amount}
		invoiced = append(invoiced, e)
		k := r.ClientID.String()
		byClient[k] = append(byClient[k], e)
		clientNames[k] = r.ClientName
		clientCounts[k]++
	}
	out.InvoicedCount = len(inv)
	if out.Invoiced, err = cv.amounts(invoiced, false); err != nil {
		return out, err
	}
	clientKeys := make([]string, 0, len(byClient))
	for k := range byClient {
		clientKeys = append(clientKeys, k)
	}
	sort.Slice(clientKeys, func(i, j int) bool {
		return strings.ToLower(clientNames[clientKeys[i]]) < strings.ToLower(clientNames[clientKeys[j]])
	})
	if out.RevenueByClient, err = cv.grouped(clientKeys, clientNames, clientCounts, byClient); err != nil {
		return out, err
	}
	if basis != BasisNone {
		conv := func(g FinanceGroupAmounts) decimal.Decimal {
			if g.Amounts.Converted == nil {
				return decimal.Zero
			}
			d, _ := decimal.NewFromString(g.Amounts.Converted.Amount)
			return d
		}
		sort.SliceStable(out.RevenueByClient, func(i, j int) bool { return conv(out.RevenueByClient[i]).GreaterThan(conv(out.RevenueByClient[j])) })
	} else {
		sort.SliceStable(out.RevenueByClient, func(i, j int) bool { return out.RevenueByClient[i].Count > out.RevenueByClient[j].Count })
	}
	if len(out.RevenueByClient) > 20 {
		out.RevenueByClient = out.RevenueByClient[:20]
	}

	open, err := q.FinanceOpenInvoiceEntries(ctx, today)
	if err != nil {
		return out, err
	}
	var outstanding, overdue []entry
	for _, r := range open {
		e := entry{r.Currency, r.OnDate, r.Amount}
		outstanding = append(outstanding, e)
		if r.Overdue {
			overdue = append(overdue, e)
		}
	}
	out.OutstandingCount, out.OverdueCount = len(outstanding), len(overdue)
	if out.Outstanding, err = cv.amounts(outstanding, false); err != nil {
		return out, err
	}
	if out.Overdue, err = cv.amounts(overdue, false); err != nil {
		return out, err
	}

	// Payments received: the period, and 12 months for monthly income.
	firstMonth := monthStart(to).AddDate(0, -11, 0)
	collectFrom := from
	if firstMonth.Before(collectFrom) {
		collectFrom = firstMonth
	}
	col, err := q.FinanceCollectedEntries(ctx, dbq.FinanceCollectedEntriesParams{FromDate: collectFrom, ToDate: to})
	if err != nil {
		return out, err
	}
	var collected []entry
	months := map[string][]entry{}
	monthCounts := map[string]int{}
	for _, r := range col {
		e := entry{r.Currency, r.OnDate, r.Amount}
		if !r.OnDate.Before(from) {
			collected = append(collected, e)
		}
		if !r.OnDate.Before(firstMonth) {
			k := r.OnDate.Format("2006-01")
			months[k] = append(months[k], e)
			monthCounts[k]++
		}
	}
	if out.Collected, err = cv.amounts(collected, false); err != nil {
		return out, err
	}
	monthKeys := make([]string, 0, 12)
	monthLabels := map[string]string{}
	for m := firstMonth; !m.After(to); m = m.AddDate(0, 1, 0) {
		k := m.Format("2006-01")
		monthKeys = append(monthKeys, k)
		monthLabels[k] = m.Format("Jan 2006")
	}
	if out.MonthlyIncome, err = cv.grouped(monthKeys, monthLabels, monthCounts, months); err != nil {
		return out, err
	}

	// Account flows and fees.
	flows, err := q.FinanceFlowEntries(ctx, dbq.FinanceFlowEntriesParams{FromDate: from, ToDate: to})
	if err != nil {
		return out, err
	}
	var in, outFlow, fees []entry
	feeGroups := map[string][]entry{}
	feeCounts := map[string]int{}
	for _, r := range flows {
		if r.MoneyIn.IsPositive() {
			in = append(in, entry{r.Currency, r.OnDate, r.MoneyIn})
		}
		if r.MoneyOut.IsNegative() {
			outFlow = append(outFlow, entry{r.Currency, r.OnDate, r.MoneyOut.Neg()})
			if r.Kind == "fee" {
				e := entry{r.Currency, r.OnDate, r.MoneyOut.Neg()}
				fees = append(fees, e)
				feeGroups[r.FeeSource] = append(feeGroups[r.FeeSource], e)
				feeCounts[r.FeeSource]++
			}
		}
	}
	if out.MoneyIn, err = cv.amounts(in, false); err != nil {
		return out, err
	}
	if out.MoneyOut, err = cv.amounts(outFlow, false); err != nil {
		return out, err
	}
	if out.Fees, err = cv.amounts(fees, false); err != nil {
		return out, err
	}
	var feeKeys []string
	for _, k := range []string{"settlement", "transfer", "conversion", "other"} {
		if len(feeGroups[k]) > 0 {
			feeKeys = append(feeKeys, k)
		}
	}
	if out.FeesBySource, err = cv.grouped(feeKeys, feeLabels, feeCounts, feeGroups); err != nil {
		return out, err
	}

	// FX differences.
	fxd, err := q.FinanceFxDifferenceEntries(ctx, dbq.FinanceFxDifferenceEntriesParams{FromDate: from, ToDate: to})
	if err != nil {
		return out, err
	}
	var diffs []entry
	for _, r := range fxd {
		diffs = append(diffs, entry{r.Currency, r.OnDate, r.Amount})
	}
	if out.FxGainLoss, err = cv.amounts(diffs, false); err != nil {
		return out, err
	}

	if err := s.overviewWork(ctx, q, cv, from, to, collected, &out); err != nil {
		return out, err
	}
	out.RatesUsed = cv.ratesUsed()
	return out, nil
}
