package finance

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/fx"
)

// Reports use the dashboard's rules (docs/financial-rules.md, "Reports"): figures
// are per currency, and converted to the reporting currency only on an explicitly
// chosen basis, listing every rate used.
//
//   - Income is payments received (cash basis), by received date.
//   - Expenses are expense records, by expense date.
//   - Operating surplus is income − expenses. Fees and FX differences are their
//     own sections and are not part of it.
//   - An invoice belongs to a project when the work, expenses or estimate billed
//     on it belong to that project. Invoices with no project, or billing several,
//     are grouped as such and never split. Income by project follows how payments
//     were applied to invoices; the part of a payment not applied to any invoice
//     (client credit) is its own group.

// Group keys that are not a client or project.
const (
	groupNone      = "none"
	groupSeveral   = "several"
	groupUnapplied = "unapplied"
)

// ReportRow is income, expenses and operating surplus for one group (a month, client or project).
type ReportRow struct {
	Key          string         `json:"key"`
	Label        string         `json:"label"`
	IncomeCount  int            `json:"incomeCount" doc:"Payments counted"`
	ExpenseCount int            `json:"expenseCount"`
	Income       FinanceAmounts `json:"income"`
	Expenses     FinanceAmounts `json:"expenses"`
	Surplus      FinanceAmounts `json:"surplus" doc:"income − expenses"`
}

// ReportAgingBucket is the unpaid balance of invoices by how long they are overdue.
type ReportAgingBucket struct {
	Key     string         `json:"key" enum:"current,1-30,31-60,61-90,90+"`
	Label   string         `json:"label"`
	Count   int            `json:"count"`
	Amounts FinanceAmounts `json:"amounts"`
}

// ReportFxDifference is one realised FX gain or loss.
type ReportFxDifference struct {
	PaymentID        uuid.UUID `json:"paymentId"`
	Date             string    `json:"date" format:"date"`
	ClientName       string    `json:"clientName"`
	AccountName      string    `json:"accountName"`
	PaymentCurrency  string    `json:"paymentCurrency"`
	PaymentAmount    string    `json:"paymentAmount"`
	MarketRate       string    `json:"marketRate"`
	MarketRateDate   string    `json:"marketRateDate" format:"date"`
	MarketRateSource string    `json:"marketRateSource"`
	ActualRate       string    `json:"actualRate"`
	Currency         string    `json:"currency" doc:"The settlement currency"`
	Amount           string    `json:"amount" doc:"Positive gain, negative loss"`
}

// ReportFinance holds every report for a period.
type ReportFinance struct {
	ReportingCurrency string                `json:"reportingCurrency"`
	Basis             string                `json:"basis" enum:"none,latest,transaction_date"`
	From              string                `json:"from" format:"date"`
	To                string                `json:"to" format:"date"`
	AsOf              string                `json:"asOf" format:"date" doc:"Aging and the latest basis use this date"`
	Income            FinanceAmounts        `json:"income" doc:"Payments received in the period"`
	IncomeCount       int                   `json:"incomeCount"`
	Expenses          FinanceAmounts        `json:"expenses"`
	ExpenseCount      int                   `json:"expenseCount"`
	OperatingSurplus  FinanceAmounts        `json:"operatingSurplus" doc:"income − expenses"`
	ByMonth           []ReportRow           `json:"byMonth" doc:"Every month of the period, oldest first"`
	ByClient          []ReportRow           `json:"byClient" doc:"Key \"none\": expenses with no client"`
	ByProject         []ReportRow           `json:"byProject" doc:"Keys \"none\" (no project), \"several\" (invoices billing more than one project) and \"unapplied\" (payments not applied to an invoice)"`
	FxGainLoss        FinanceAmounts        `json:"fxGainLoss" doc:"Realised FX differences: positive gain, negative loss"`
	FxDifferences     []ReportFxDifference  `json:"fxDifferences" doc:"Newest first, at most 200"`
	Fees              FinanceAmounts        `json:"fees" doc:"Fees taken out of accounts (positive amounts)"`
	FeesByType        []FinanceGroupAmounts `json:"feesByType" doc:"Keys: settlement, transfer, conversion, other"`
	Outstanding       FinanceAmounts        `json:"outstanding" doc:"Unpaid balances of invoices issued on or before asOf"`
	Aging             []ReportAgingBucket   `json:"aging" doc:"Outstanding by days past due on asOf; invoices without a due date are current"`
	RatesUsed         []fx.FxRateUsed       `json:"ratesUsed"`
}

func groupLabel(key, name, none string) string {
	switch key {
	case groupNone:
		return none
	case groupSeveral:
		return "Several projects"
	case groupUnapplied:
		return "Not applied to an invoice"
	}
	return name
}

func projectKey(count int32, id string) string {
	switch {
	case count > 1:
		return groupSeveral
	case count == 0 || id == "":
		return groupNone
	}
	return id
}

// sortGroupKeys sorts by label, with the special groups last.
func sortGroupKeys(keys []string, labels map[string]string) {
	special := func(k string) int {
		switch k {
		case groupNone:
			return 1
		case groupSeveral:
			return 2
		case groupUnapplied:
			return 3
		}
		return 0
	}
	sort.SliceStable(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if special(a) != special(b) {
			return special(a) < special(b)
		}
		return strings.ToLower(labels[a]) < strings.ToLower(labels[b])
	})
}

func negate(es []entry) []entry {
	out := make([]entry, len(es))
	for i, e := range es {
		out[i] = entry{e.currency, e.date, e.amount.Neg()}
	}
	return out
}

// rowsFor builds report rows for the given keys.
func (cv *converter) rowsFor(keys []string, labels map[string]string, income, expenses map[string][]entry, incomeCount, expenseCount map[string]int) ([]ReportRow, error) {
	out := make([]ReportRow, 0, len(keys))
	for _, k := range keys {
		r := ReportRow{Key: k, Label: labels[k], IncomeCount: incomeCount[k], ExpenseCount: expenseCount[k]}
		var err error
		if r.Income, err = cv.amounts(income[k], false); err != nil {
			return nil, err
		}
		if r.Expenses, err = cv.amounts(expenses[k], false); err != nil {
			return nil, err
		}
		if r.Surplus, err = cv.amounts(append(append([]entry{}, income[k]...), negate(expenses[k])...), false); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func unionKeys(ms ...map[string][]entry) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range ms {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// overviewWork adds expenses, operating surplus and revenue by project to the dashboard.
func (s *Service) overviewWork(ctx context.Context, q *dbq.Queries, cv *converter, from, to time.Time, collected []entry, out *FinanceOverview) error {
	exp, err := q.ReportExpenseEntries(ctx, dbq.ReportExpenseEntriesParams{FromDate: from, ToDate: to})
	if err != nil {
		return err
	}
	var expenses []entry
	for _, e := range exp {
		expenses = append(expenses, entry{e.Currency, e.OnDate, e.Amount})
	}
	out.ExpenseCount = len(expenses)
	if out.Expenses, err = cv.amounts(expenses, false); err != nil {
		return err
	}
	if out.OperatingSurplus, err = cv.amounts(append(append([]entry{}, collected...), negate(expenses)...), false); err != nil {
		return err
	}
	inv, err := q.ReportInvoicedByProject(ctx, dbq.ReportInvoicedByProjectParams{FromDate: from, ToDate: to})
	if err != nil {
		return err
	}
	groups := map[string][]entry{}
	labels := map[string]string{}
	counts := map[string]int{}
	for _, r := range inv {
		k := projectKey(r.ProjectCount, r.ProjectID)
		groups[k] = append(groups[k], entry{r.Currency, r.OnDate, r.Amount})
		labels[k] = groupLabel(k, r.ProjectName, "No project")
		counts[k]++
	}
	keys := unionKeys(groups)
	sortGroupKeys(keys, labels)
	if out.RevenueByProject, err = cv.grouped(keys, labels, counts, groups); err != nil {
		return err
	}
	sortByRevenue(out.RevenueByProject, cv.basis)
	if len(out.RevenueByProject) > 20 {
		out.RevenueByProject = out.RevenueByProject[:20]
	}
	return nil
}

// sortByRevenue orders groups by converted amount when a basis is chosen, otherwise by count.
func sortByRevenue(gs []FinanceGroupAmounts, basis string) {
	conv := func(g FinanceGroupAmounts) decimal.Decimal {
		if g.Amounts.Converted == nil {
			return decimal.Zero
		}
		d, _ := decimal.NewFromString(g.Amounts.Converted.Amount)
		return d
	}
	if basis != BasisNone {
		sort.SliceStable(gs, func(i, j int) bool { return conv(gs[i]).GreaterThan(conv(gs[j])) })
		return
	}
	sort.SliceStable(gs, func(i, j int) bool { return gs[i].Count > gs[j].Count })
}

// Report returns every report for a period.
func (s *Service) Report(ctx context.Context, f OverviewFilter) (ReportFinance, error) {
	p, err := s.period(ctx, f)
	if err != nil {
		return ReportFinance{}, err
	}
	cv, q := p.cv, dbq.New(s.pool)
	out := ReportFinance{ReportingCurrency: p.reporting, Basis: p.basis, From: dateString(p.from), To: dateString(p.to), AsOf: dateString(p.asOf)}
	window := dbq.ReportIncomeEntriesParams{FromDate: p.from, ToDate: p.to}

	// Income, by month, client and project.
	pays, err := q.ReportIncomeEntries(ctx, window)
	if err != nil {
		return out, err
	}
	allocs, err := q.ReportIncomeAllocations(ctx, dbq.ReportIncomeAllocationsParams(window))
	if err != nil {
		return out, err
	}
	applied := map[uuid.UUID][]dbq.ReportIncomeAllocationsRow{}
	for _, a := range allocs {
		applied[a.PaymentID] = append(applied[a.PaymentID], a)
	}
	var income []entry
	incMonth, incClient, incProject := map[string][]entry{}, map[string][]entry{}, map[string][]entry{}
	cntMonth, cntClient, cntProject := map[string]int{}, map[string]int{}, map[string]int{}
	clientLabels, projectLabels := map[string]string{}, map[string]string{}
	for _, r := range pays {
		e := entry{r.Currency, r.OnDate, r.Amount}
		income = append(income, e)
		m := r.OnDate.Format("2006-01")
		incMonth[m] = append(incMonth[m], e)
		cntMonth[m]++
		ck := r.ClientID.String()
		incClient[ck] = append(incClient[ck], e)
		cntClient[ck]++
		clientLabels[ck] = r.ClientName
		rest := r.Amount
		for _, a := range applied[r.ID] {
			k := projectKey(a.ProjectCount, a.ProjectID)
			incProject[k] = append(incProject[k], entry{r.Currency, r.OnDate, a.Amount})
			cntProject[k]++
			projectLabels[k] = groupLabel(k, a.ProjectName, "No project")
			rest = rest.Sub(a.Amount)
		}
		if rest.IsPositive() {
			incProject[groupUnapplied] = append(incProject[groupUnapplied], entry{r.Currency, r.OnDate, rest})
			cntProject[groupUnapplied]++
			projectLabels[groupUnapplied] = groupLabel(groupUnapplied, "", "")
		}
	}
	out.IncomeCount = len(income)
	if out.Income, err = cv.amounts(income, false); err != nil {
		return out, err
	}

	// Expenses.
	exp, err := q.ReportExpenseEntries(ctx, dbq.ReportExpenseEntriesParams(window))
	if err != nil {
		return out, err
	}
	var expenses []entry
	expMonth, expClient, expProject := map[string][]entry{}, map[string][]entry{}, map[string][]entry{}
	ecMonth, ecClient, ecProject := map[string]int{}, map[string]int{}, map[string]int{}
	for _, r := range exp {
		e := entry{r.Currency, r.OnDate, r.Amount}
		expenses = append(expenses, e)
		m := r.OnDate.Format("2006-01")
		expMonth[m] = append(expMonth[m], e)
		ecMonth[m]++
		ck := r.ClientID
		if ck == "" {
			ck = groupNone
		}
		expClient[ck] = append(expClient[ck], e)
		ecClient[ck]++
		clientLabels[ck] = groupLabel(ck, r.ClientName, "No client")
		pk := r.ProjectID
		if pk == "" {
			pk = groupNone
		}
		expProject[pk] = append(expProject[pk], e)
		ecProject[pk]++
		projectLabels[pk] = groupLabel(pk, r.ProjectName, "No project")
	}
	out.ExpenseCount = len(expenses)
	if out.Expenses, err = cv.amounts(expenses, false); err != nil {
		return out, err
	}
	if out.OperatingSurplus, err = cv.amounts(append(append([]entry{}, income...), negate(expenses)...), false); err != nil {
		return out, err
	}

	monthKeys := []string{}
	monthLabels := map[string]string{}
	for m := monthStart(p.from); !m.After(p.to); m = m.AddDate(0, 1, 0) {
		k := m.Format("2006-01")
		monthKeys = append(monthKeys, k)
		monthLabels[k] = m.Format("Jan 2006")
	}
	if out.ByMonth, err = cv.rowsFor(monthKeys, monthLabels, incMonth, expMonth, cntMonth, ecMonth); err != nil {
		return out, err
	}
	clientKeys := unionKeys(incClient, expClient)
	sortGroupKeys(clientKeys, clientLabels)
	if out.ByClient, err = cv.rowsFor(clientKeys, clientLabels, incClient, expClient, cntClient, ecClient); err != nil {
		return out, err
	}
	projectKeys := unionKeys(incProject, expProject)
	sortGroupKeys(projectKeys, projectLabels)
	if out.ByProject, err = cv.rowsFor(projectKeys, projectLabels, incProject, expProject, cntProject, ecProject); err != nil {
		return out, err
	}

	// FX gains and losses.
	fxd, err := q.FinanceFxDifferenceEntries(ctx, dbq.FinanceFxDifferenceEntriesParams(window))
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
	list, err := q.FinanceListFxDifferences(ctx, dbq.FinanceListFxDifferencesParams(window))
	if err != nil {
		return out, err
	}
	out.FxDifferences = make([]ReportFxDifference, 0, len(list))
	for _, r := range list {
		c, pc := currencyOf(r.Currency), currencyOf(r.PaymentCurrency)
		out.FxDifferences = append(out.FxDifferences, ReportFxDifference{
			PaymentID: r.PaymentID, Date: dateString(r.OccurredOn), ClientName: r.ClientName, AccountName: r.AccountName,
			PaymentCurrency: pc.Code, PaymentAmount: amountString(pc, r.PaymentAmount), MarketRate: fx.RateString(r.MarketRate),
			MarketRateDate: dateString(r.MarketRateDate), MarketRateSource: r.MarketRateSource, ActualRate: fx.RateString(r.ActualRate),
			Currency: c.Code, Amount: amountString(c, r.Amount),
		})
	}

	// Fees by what they were charged on.
	flows, err := q.FinanceFlowEntries(ctx, dbq.FinanceFlowEntriesParams(window))
	if err != nil {
		return out, err
	}
	var fees []entry
	feeGroups, feeCounts := map[string][]entry{}, map[string]int{}
	for _, r := range flows {
		if r.Kind != "fee" || !r.MoneyOut.IsNegative() {
			continue
		}
		e := entry{r.Currency, r.OnDate, r.MoneyOut.Neg()}
		fees = append(fees, e)
		feeGroups[r.FeeSource] = append(feeGroups[r.FeeSource], e)
		feeCounts[r.FeeSource]++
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
	if out.FeesByType, err = cv.grouped(feeKeys, feeLabels, feeCounts, feeGroups); err != nil {
		return out, err
	}

	// Aging on asOf.
	aging, err := q.ReportAgingEntries(ctx, p.asOf)
	if err != nil {
		return out, err
	}
	var outstanding []entry
	buckets := map[string][]entry{}
	for _, r := range aging {
		e := entry{r.Currency, r.IssueDate, r.Amount}
		outstanding = append(outstanding, e)
		k := agingBucket(p.asOf, r.DueDate)
		buckets[k] = append(buckets[k], e)
	}
	// Unpaid balances are positions on asOf, converted at asOf on either basis.
	if out.Outstanding, err = cv.amounts(outstanding, true); err != nil {
		return out, err
	}
	out.Aging = make([]ReportAgingBucket, 0, len(agingBuckets))
	for _, b := range agingBuckets {
		a, err := cv.amounts(buckets[b.key], true)
		if err != nil {
			return out, err
		}
		out.Aging = append(out.Aging, ReportAgingBucket{Key: b.key, Label: b.label, Count: len(buckets[b.key]), Amounts: a})
	}
	out.RatesUsed = cv.ratesUsed()
	return out, nil
}

var feeLabels = map[string]string{"settlement": "On client payments", "transfer": "On transfers", "conversion": "On conversions", "other": "Other fees"}

var agingBuckets = []struct{ key, label string }{
	{"current", "Not due yet"},
	{"1-30", "1–30 days overdue"},
	{"31-60", "31–60 days overdue"},
	{"61-90", "61–90 days overdue"},
	{"90+", "More than 90 days overdue"},
}

// agingBucket places an invoice by how many days past its due date asOf is.
func agingBucket(asOf time.Time, due *time.Time) string {
	if due == nil {
		return "current"
	}
	days := int(asOf.Sub(*due).Hours() / 24)
	switch {
	case days <= 0:
		return "current"
	case days <= 30:
		return "1-30"
	case days <= 60:
		return "31-60"
	case days <= 90:
		return "61-90"
	}
	return "90+"
}

// Report CSV names.
var reportCSVs = map[string]string{
	"months": "Income and expenses by month", "clients": "Income and expenses by client", "projects": "Income and expenses by project",
	"fx": "FX gains and losses", "fees": "Fees by type", "aging": "Outstanding invoices by age",
}

// ReportCSV returns one report as CSV: amounts per currency, plus converted
// totals and every rate used when a basis is chosen.
func (s *Service) ReportCSV(ctx context.Context, f OverviewFilter, name string) (string, []byte, error) {
	if _, ok := reportCSVs[name]; !ok {
		return "", nil, invalid("query.report", "Pick a report: months, clients, projects, fx, fees or aging.")
	}
	r, err := s.Report(ctx, f)
	if err != nil {
		return "", nil, err
	}
	w := newCSV()
	conv := r.Basis != BasisNone
	totalLabel := "Total in " + r.ReportingCurrency
	switch r.Basis {
	case BasisLatest:
		totalLabel += " (rates on " + r.AsOf + ")"
	case BasisTransactionDate:
		totalLabel += " (rate on each date)"
	}
	note := func(a FinanceAmounts) string {
		if a.Converted == nil || a.Converted.Complete {
			return ""
		}
		return "Leaves out " + strings.Join(a.Converted.MissingCurrencies, ", ") + ": no rate"
	}
	convAmount := func(a FinanceAmounts) string {
		if a.Converted == nil {
			return ""
		}
		return a.Converted.Amount
	}
	// amountRows writes one row per currency across several figures, then a converted total row.
	amountRows := func(lead []string, figs ...FinanceAmounts) {
		codes := currenciesIn(figs...)
		for _, code := range codes {
			row := append(append([]string{}, lead...), code)
			for _, fg := range figs {
				row = append(row, amountIn(fg, code))
			}
			w.row(append(row, "")...)
		}
		if conv && len(codes) > 0 {
			row := append(append([]string{}, lead...), totalLabel)
			notes := []string{}
			for _, fg := range figs {
				row = append(row, convAmount(fg))
				if n := note(fg); n != "" && !contains(notes, n) {
					notes = append(notes, n)
				}
			}
			w.row(append(row, strings.Join(notes, "; "))...)
		}
	}
	switch name {
	case "months", "clients", "projects":
		rows, head := r.ByMonth, "Month"
		switch name {
		case "clients":
			rows, head = r.ByClient, "Client"
		case "projects":
			rows, head = r.ByProject, "Project"
		}
		w.row(head, "Currency", "Income", "Expenses", "Operating surplus", "Note")
		for _, row := range rows {
			amountRows([]string{row.Label}, row.Income, row.Expenses, row.Surplus)
		}
		amountRows([]string{"Total"}, r.Income, r.Expenses, r.OperatingSurplus)
	case "fees":
		w.row("Fees", "Currency", "Amount", "Note")
		for _, g := range r.FeesByType {
			amountRows([]string{g.Label}, g.Amounts)
		}
		amountRows([]string{"Total"}, r.Fees)
	case "aging":
		w.row("Age", "Currency", "Unpaid", "Note")
		for _, b := range r.Aging {
			amountRows([]string{b.Label}, b.Amounts)
		}
		amountRows([]string{"Total"}, r.Outstanding)
	case "fx":
		w.row("Date", "Client", "Account", "Payment", "Payment currency", "Market rate", "Market rate date", "Market rate source", "Actual rate", "Currency", "FX gain or loss")
		for _, d := range r.FxDifferences {
			w.row(d.Date, d.ClientName, d.AccountName, d.PaymentAmount, d.PaymentCurrency, d.MarketRate, d.MarketRateDate, d.MarketRateSource, d.ActualRate, d.Currency, d.Amount)
		}
		w.row()
		w.row("Total", "Currency", "FX gain or loss", "Note")
		amountRows([]string{"Total"}, r.FxGainLoss)
	}
	if conv && len(r.RatesUsed) > 0 {
		w.row()
		w.row("Rates used", "Base", "Quote", "Rate", "Date", "Source", "Method")
		for _, x := range r.RatesUsed {
			w.row("", x.Base, x.Quote, x.Rate, x.Date, x.Source, x.Method)
		}
	}
	data, err := w.bytes()
	return fmt.Sprintf("report-%s-%s-to-%s.csv", name, r.From, r.To), data, err
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func currenciesIn(figs ...FinanceAmounts) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range figs {
		for _, c := range f.ByCurrency {
			if !seen[c.Currency] {
				seen[c.Currency] = true
				out = append(out, c.Currency)
			}
		}
	}
	sort.Strings(out)
	return out
}

func amountIn(f FinanceAmounts, code string) string {
	for _, c := range f.ByCurrency {
		if c.Currency == code {
			return c.Amount
		}
	}
	return amountString(currencyOf(code), decimal.Zero)
}
