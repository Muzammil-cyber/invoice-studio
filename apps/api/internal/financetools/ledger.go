package financetools

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/db/dbq"
)

// Ledger tools: accounts and balances, account transactions, transfers and
// conversions, FX gains and losses, fees, expenses, projects and time logged.
// Like the invoice tools they are read-only, total per currency (never across
// currencies) and return amounts as strings rounded to the currency's minor
// units. Free text that may contain a client's name (descriptions,
// counterparties, vendors, project names) goes through Session.Redact, so a
// client is never named to the model unless the owner allows it.

// RegisterLedgerTools adds the accounts, money-movement, expense, project and
// time tools to reg.
func RegisterLedgerTools(reg *ai.Registry) error {
	return reg.Register(
		ai.NewTool("list_accounts", "The owner's bank, wallet, cash and card accounts with each balance in the account's own currency as of a date, plus balance totals per currency.", listAccounts),
		ai.NewTool("account_transactions", "Money in and out of accounts over a date range: totals per currency and kind, and the newest individual transactions. Filter by account and kind.", accountTransactions),
		ai.NewTool("transfers_and_conversions", "Transfers between the owner's own accounts and currency conversions in a date range, with amounts, fees and the rate actually used.", transfersAndConversions),
		ai.NewTool("fx_gains_losses", "Realised FX gains and losses on client payments in a date range, per settlement currency, optionally with each entry's actual and market rate.", fxGainsLosses),
		ai.NewTool("fees", "Fees charged on accounts in a date range, per currency and by what they were charged on (payment, transfer, conversion, other).", fees),
		ai.NewTool("expense_totals", "Expense totals in a date range per currency, grouped by category, project, client, month or vendor, with billable and billed parts.", expenseTotals),
		ai.NewTool("find_expenses", "Look up individual expenses by date range, category, project, client, currency, or only uncategorized ones. Newest first.", findExpenses),
		ai.NewTool("projects_summary", "Projects with their client, status, currency, hourly rate, payment terms and dates, and the time, billed and unbilled work and expenses logged on each in a date range.", projectsSummary),
		ai.NewTool("time_logged", "Time and other work logged in a date range per project, unit and currency: quantity, billable quantity, billed and unbilled amounts.", timeLogged),
	)
}

// ── session additions ───────────────────────────────────────────────────────

type ledgerIndex struct {
	once      sync.Once
	err       error
	accounts  map[string]uuid.UUID // lower(name) → id
	projects  map[string]uuid.UUID // lower(label) → id
	projLabel map[uuid.UUID]string
	redactRe  *regexp.Regexp
	byName    map[string]uuid.UUID // lower(client name) → id
}

func (s *Session) loadLedger(ctx context.Context) error {
	if err := s.load(ctx); err != nil {
		return err
	}
	s.ledger.once.Do(func() {
		li := &s.ledger
		li.accounts, li.projects, li.projLabel, li.byName = map[string]uuid.UUID{}, map[string]uuid.UUID{}, map[uuid.UUID]string{}, map[string]uuid.UUID{}
		// Client names longest first, so "Sample Corp Europe" wins over "Sample Corp".
		names := make([]string, 0, len(s.names))
		for id, n := range s.names {
			n = strings.TrimSpace(n)
			if len([]rune(n)) >= 3 {
				names = append(names, regexp.QuoteMeta(n))
				li.byName[strings.ToLower(n)] = id
			}
		}
		sort.Slice(names, func(i, j int) bool {
			if len(names[i]) != len(names[j]) {
				return len(names[i]) > len(names[j])
			}
			return names[i] < names[j]
		})
		if len(names) > 0 {
			li.redactRe = regexp.MustCompile(`(?i)` + strings.Join(names, "|"))
		}
		accts, err := s.Q.AIToolAccounts(ctx, dbq.AIToolAccountsParams{AsOf: s.Today, IncludeArchived: true})
		if err != nil {
			li.err = err
			return
		}
		for _, a := range accts {
			li.accounts[strings.ToLower(a.Name)] = a.ID
		}
		projs, err := s.Q.AIToolProjects(ctx, dbq.AIToolProjectsParams{IncludeArchived: true})
		if err != nil {
			li.err = err
			return
		}
		for _, p := range projs {
			label := s.redact(p.Name)
			if _, dup := li.projects[strings.ToLower(label)]; dup {
				label = fmt.Sprintf("%s (%s)", label, p.ID.String()[:8])
			}
			li.projects[strings.ToLower(label)] = p.ID
			li.projLabel[p.ID] = label
		}
	})
	return s.ledger.err
}

// redact replaces client names in free text with their labels when names
// aren't sent. It needs load to have run.
func (s *Session) redact(text string) string {
	if s.RevealNames || s.ledger.redactRe == nil || text == "" {
		return text
	}
	return s.ledger.redactRe.ReplaceAllStringFunc(text, func(m string) string {
		id, ok := s.ledger.byName[strings.ToLower(m)]
		if !ok {
			return "a client"
		}
		s.mu.Lock()
		s.used[id] = true
		s.mu.Unlock()
		return s.labels[id]
	})
}

// Redact replaces any client name in text with how that client is shown to
// the model ("Client 2") unless client names may be sent. Use it on every
// free-text field (descriptions, vendors, counterparties, project names).
func (s *Session) Redact(ctx context.Context, text string) string {
	if err := s.loadLedger(ctx); err != nil {
		if s.RevealNames {
			return text
		}
		return "(hidden)"
	}
	return s.redact(text)
}

// ProjectLabel is how a project is shown to the model: its name, with any
// client name in it replaced by the client's label.
func (s *Session) ProjectLabel(ctx context.Context, id uuid.UUID, name string) string {
	if err := s.loadLedger(ctx); err == nil {
		if l, ok := s.ledger.projLabel[id]; ok {
			return l
		}
	}
	return s.Redact(ctx, name)
}

// ResolveProject finds a project from a label the model passes back.
func (s *Session) ResolveProject(ctx context.Context, ref string) (*uuid.UUID, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}
	if err := s.loadLedger(ctx); err != nil {
		return nil, err
	}
	if id, ok := s.ledger.projects[strings.ToLower(ref)]; ok {
		return &id, nil
	}
	return nil, fmt.Errorf("no project matches %q; call projects_summary and pass a project exactly as listed", ref)
}

// ResolveAccount finds an account by its name.
func (s *Session) ResolveAccount(ctx context.Context, ref string) (*uuid.UUID, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}
	if err := s.loadLedger(ctx); err != nil {
		return nil, err
	}
	if id, ok := s.ledger.accounts[strings.ToLower(ref)]; ok {
		return &id, nil
	}
	return nil, fmt.Errorf("no account matches %q; call list_accounts and pass an account name exactly as listed", ref)
}

// currencyTotals sums amounts per currency (never across currencies).
type currencyTotals struct {
	order []string
	sums  map[string]decimal.Decimal
}

func (c *currencyTotals) add(cur string, d decimal.Decimal) {
	if c.sums == nil {
		c.sums = map[string]decimal.Decimal{}
	}
	if _, ok := c.sums[cur]; !ok {
		c.order = append(c.order, cur)
	}
	c.sums[cur] = c.sums[cur].Add(d)
}

type currencyAmount struct {
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
}

func (c *currencyTotals) list() []currencyAmount {
	sort.Strings(c.order)
	out := []currencyAmount{}
	for _, cur := range c.order {
		out = append(out, currencyAmount{cur, Amount(cur, c.sums[cur])})
	}
	return out
}

const perCurrencyNote = "Amounts in different currencies are never added together; report each currency separately."

// ── accounts ────────────────────────────────────────────────────────────────

type listAccountsInput struct {
	AsOf            string `json:"asOf" doc:"Balance date YYYY-MM-DD (inclusive), or empty for today"`
	IncludeArchived bool   `json:"includeArchived" doc:"Also list archived accounts"`
}

func listAccounts(ctx context.Context, in listAccountsInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	asOf := s.Today
	if d, err := Date("asOf", in.AsOf); err != nil {
		return nil, err
	} else if d != nil {
		asOf = *d
	}
	rows, err := s.Q.AIToolAccounts(ctx, dbq.AIToolAccountsParams{AsOf: asOf, IncludeArchived: in.IncludeArchived})
	if err != nil {
		return nil, err
	}
	type line struct {
		Account          string `json:"account"`
		Kind             string `json:"kind"`
		Institution      string `json:"institution"`
		Currency         string `json:"currency"`
		Balance          string `json:"balance"`
		OpeningBalance   string `json:"openingBalance"`
		OpeningDate      string `json:"openingDate"`
		TransactionCount int64  `json:"transactionCount"`
		Archived         bool   `json:"archived"`
	}
	out := []line{}
	var totals currencyTotals
	for _, r := range rows {
		out = append(out, line{
			Account: r.Name, Kind: r.Kind, Institution: r.Institution, Currency: r.Currency,
			Balance: Amount(r.Currency, r.Balance), OpeningBalance: Amount(r.Currency, r.OpeningBalance),
			OpeningDate: r.OpeningDate.Format(dateLayout), TransactionCount: r.TransactionCount, Archived: r.Archived,
		})
		totals.add(r.Currency, r.Balance)
	}
	return map[string]any{
		"asOf":                  asOf.Format(dateLayout),
		"basis":                 "Balance = opening balance + every transaction on or before asOf that isn't voided, in the account's own currency. " + perCurrencyNote,
		"accounts":              out,
		"balanceTotalsCurrency": totals.list(),
	}, nil
}

var transactionKinds = map[string]bool{"deposit": true, "withdrawal": true, "fee": true, "adjustment": true, "transfer": true, "conversion": true}

type accountTransactionsInput struct {
	Account string `json:"account" doc:"An account name exactly as list_accounts shows it, or empty for every account"`
	From    string `json:"from" doc:"Start date YYYY-MM-DD (inclusive), or empty for 1 January this year"`
	To      string `json:"to" doc:"End date YYYY-MM-DD (inclusive), or empty for today"`
	Kind    string `json:"kind" enum:",deposit,withdrawal,fee,adjustment,transfer,conversion" doc:"Only this kind, or empty for every kind"`
	Limit   int    `json:"limit" doc:"How many individual transactions, 0 to 50 (0 means 20)"`
}

func accountTransactions(ctx context.Context, in accountTransactionsInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := s.Range(in.From, in.To)
	if err != nil {
		return nil, err
	}
	acct, err := s.ResolveAccount(ctx, in.Account)
	if err != nil {
		return nil, err
	}
	var kind *string
	if k := strings.ToLower(strings.TrimSpace(in.Kind)); k != "" {
		if !transactionKinds[k] {
			return nil, errors.New("kind must be deposit, withdrawal, fee, adjustment, transfer, conversion or empty")
		}
		kind = &k
	}
	totals, err := s.Q.AIToolTransactionTotals(ctx, dbq.AIToolTransactionTotalsParams{AccountID: acct, Kind: kind, FromDate: from, ToDate: to})
	if err != nil {
		return nil, err
	}
	n := limit(in.Limit, 20, 50)
	rows, err := s.Q.AIToolTransactions(ctx, dbq.AIToolTransactionsParams{AccountID: acct, Kind: kind, FromDate: from, ToDate: to, RowLimit: n})
	if err != nil {
		return nil, err
	}
	type total struct {
		Currency string `json:"currency"`
		Kind     string `json:"kind"`
		Count    int64  `json:"count"`
		MoneyIn  string `json:"moneyIn"`
		MoneyOut string `json:"moneyOut"`
	}
	type line struct {
		Date         string `json:"date"`
		Account      string `json:"account"`
		Kind         string `json:"kind"`
		Currency     string `json:"currency"`
		Amount       string `json:"amount"`
		Description  string `json:"description"`
		Counterparty string `json:"counterparty"`
		Category     string `json:"category"`
	}
	outT := []total{}
	for _, r := range totals {
		outT = append(outT, total{r.Currency, r.Kind, r.TransactionCount, Amount(r.Currency, r.MoneyIn), Amount(r.Currency, r.MoneyOut.Neg())})
	}
	outL := []line{}
	for _, r := range rows {
		outL = append(outL, line{
			Date: r.OccurredOn.Format(dateLayout), Account: r.AccountName, Kind: r.Kind, Currency: r.Currency,
			Amount: Amount(r.Currency, r.Amount), Description: s.Redact(ctx, r.Description),
			Counterparty: s.Redact(ctx, r.Counterparty), Category: r.Category,
		})
	}
	return map[string]any{
		"dateRange":    DateRange{from.Format(dateLayout), to.Format(dateLayout)},
		"basis":        "Transactions that aren't voided, by date, in each account's currency. moneyIn and moneyOut are positive amounts; transfer and conversion rows move money between the owner's own accounts. " + perCurrencyNote,
		"totals":       outT,
		"transactions": outL,
		"truncated":    len(outL) == int(n),
	}, nil
}

type rangeLimitInput struct {
	From  string `json:"from" doc:"Start date YYYY-MM-DD (inclusive), or empty for 1 January this year"`
	To    string `json:"to" doc:"End date YYYY-MM-DD (inclusive), or empty for today"`
	Limit int    `json:"limit" doc:"How many rows of each kind, 0 to 50 (0 means 20)"`
}

func transfersAndConversions(ctx context.Context, in rangeLimitInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := s.Range(in.From, in.To)
	if err != nil {
		return nil, err
	}
	n := limit(in.Limit, 20, 50)
	trs, err := s.Q.AIToolTransfers(ctx, dbq.AIToolTransfersParams{FromDate: from, ToDate: to, RowLimit: n})
	if err != nil {
		return nil, err
	}
	cvs, err := s.Q.AIToolConversions(ctx, dbq.AIToolConversionsParams{FromDate: from, ToDate: to, RowLimit: n})
	if err != nil {
		return nil, err
	}
	type transfer struct {
		Date         string `json:"date"`
		FromAccount  string `json:"fromAccount"`
		ToAccount    string `json:"toAccount"`
		AmountOut    string `json:"amountOut"`
		FromCurrency string `json:"fromCurrency"`
		AmountIn     string `json:"amountIn"`
		ToCurrency   string `json:"toCurrency"`
		Fee          string `json:"fee" doc:"In fromCurrency"`
		Description  string `json:"description"`
	}
	type conversion struct {
		Date                string `json:"date"`
		FromAccount         string `json:"fromAccount"`
		ToAccount           string `json:"toAccount"`
		SourceAmount        string `json:"sourceAmount"`
		SourceCurrency      string `json:"sourceCurrency"`
		DestinationAmount   string `json:"destinationAmount"`
		DestinationCurrency string `json:"destinationCurrency"`
		Rate                string `json:"rate" doc:"Destination units per source unit, as recorded"`
		Fee                 string `json:"fee" doc:"In sourceCurrency"`
		Description         string `json:"description"`
	}
	outT, outC := []transfer{}, []conversion{}
	var fees currencyTotals
	for _, r := range trs {
		outT = append(outT, transfer{
			r.OccurredOn.Format(dateLayout), r.FromAccount, r.ToAccount, Amount(r.FromCurrency, r.AmountOut), r.FromCurrency,
			Amount(r.ToCurrency, r.AmountIn), r.ToCurrency, Amount(r.FromCurrency, r.Fee), s.Redact(ctx, r.Description),
		})
		fees.add(r.FromCurrency, r.Fee)
	}
	for _, r := range cvs {
		outC = append(outC, conversion{
			r.OccurredOn.Format(dateLayout), r.FromAccount, r.ToAccount, Amount(r.SourceCurrency, r.SourceAmount), r.SourceCurrency,
			Amount(r.DestinationCurrency, r.DestinationAmount), r.DestinationCurrency, r.Rate.String(),
			Amount(r.SourceCurrency, r.Fee), s.Redact(ctx, r.Description),
		})
		fees.add(r.SourceCurrency, r.Fee)
	}
	return map[string]any{
		"dateRange":   DateRange{from.Format(dateLayout), to.Format(dateLayout)},
		"basis":       "Transfers and conversions that aren't voided, newest first. They move the owner's own money and are not income or spending. feeTotals sums only the listed rows. " + perCurrencyNote,
		"transfers":   outT,
		"conversions": outC,
		"feeTotals":   fees.list(),
		"truncated":   len(outT) == int(n) || len(outC) == int(n),
	}, nil
}

type fxInput struct {
	From    string `json:"from" doc:"Start date YYYY-MM-DD (inclusive), or empty for 1 January this year"`
	To      string `json:"to" doc:"End date YYYY-MM-DD (inclusive), or empty for today"`
	Entries bool   `json:"entries" doc:"Also list individual gains and losses (up to 50)"`
}

func fxGainsLosses(ctx context.Context, in fxInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := s.Range(in.From, in.To)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.AIToolFxTotals(ctx, dbq.AIToolFxTotalsParams{FromDate: from, ToDate: to})
	if err != nil {
		return nil, err
	}
	type total struct {
		Currency string `json:"currency"`
		Count    int64  `json:"count"`
		Gains    string `json:"gains"`
		Losses   string `json:"losses" doc:"Negative"`
		Net      string `json:"net"`
	}
	outT := []total{}
	for _, r := range rows {
		outT = append(outT, total{r.Currency, r.EntryCount, Amount(r.Currency, r.Gains), Amount(r.Currency, r.Losses), Amount(r.Currency, r.Net)})
	}
	res := map[string]any{
		"dateRange": DateRange{from.Format(dateLayout), to.Format(dateLayout)},
		"basis":     "Realised FX differences on client payments: what landed in the account minus what the market rate on the payment date would have given, in the settlement currency. Positive is a gain. " + perCurrencyNote,
		"totals":    outT,
	}
	if in.Entries {
		ents, err := s.Q.AIToolFxEntries(ctx, dbq.AIToolFxEntriesParams{FromDate: from, ToDate: to, RowLimit: 50})
		if err != nil {
			return nil, err
		}
		type entry struct {
			Date             string `json:"date"`
			Client           string `json:"client"`
			Account          string `json:"account"`
			Currency         string `json:"currency"`
			Amount           string `json:"amount"`
			PaymentAmount    string `json:"paymentAmount"`
			PaymentCurrency  string `json:"paymentCurrency"`
			ActualRate       string `json:"actualRate"`
			MarketRate       string `json:"marketRate"`
			MarketRateDate   string `json:"marketRateDate"`
			MarketRateSource string `json:"marketRateSource"`
		}
		outE := []entry{}
		for _, r := range ents {
			outE = append(outE, entry{
				r.OccurredOn.Format(dateLayout), s.ClientLabel(ctx, r.ClientID, r.ClientName), r.AccountName, r.Currency,
				Amount(r.Currency, r.Amount), Amount(r.PaymentCurrency, r.PaymentAmount), r.PaymentCurrency,
				r.ActualRate.String(), r.MarketRate.String(), r.MarketRateDate.Format(dateLayout), r.MarketRateSource,
			})
		}
		res["entries"] = outE
		res["truncated"] = len(outE) == 50
	}
	return res, nil
}

type rangeOnlyInput struct {
	From string `json:"from" doc:"Start date YYYY-MM-DD (inclusive), or empty for 1 January this year"`
	To   string `json:"to" doc:"End date YYYY-MM-DD (inclusive), or empty for today"`
}

func fees(ctx context.Context, in rangeOnlyInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := s.Range(in.From, in.To)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.AIToolFees(ctx, dbq.AIToolFeesParams{FromDate: from, ToDate: to})
	if err != nil {
		return nil, err
	}
	type line struct {
		Currency  string `json:"currency"`
		ChargedOn string `json:"chargedOn" enum:"payment,transfer,conversion,other"`
		Count     int64  `json:"count"`
		Total     string `json:"total"`
	}
	out := []line{}
	var totals currencyTotals
	for _, r := range rows {
		out = append(out, line{r.Currency, r.ChargedOn, r.FeeCount, Amount(r.Currency, r.Total)})
		totals.add(r.Currency, r.Total)
	}
	return map[string]any{
		"dateRange":         DateRange{from.Format(dateLayout), to.Format(dateLayout)},
		"basis":             "Fee transactions that aren't voided, as positive amounts in each account's currency. payment = charged when a client payment landed. " + perCurrencyNote,
		"fees":              out,
		"totalsPerCurrency": totals.list(),
	}, nil
}

// ── expenses ────────────────────────────────────────────────────────────────

type expenseFilter struct {
	From, To, Currency, Category, Project, Client string
}

type expenseTotalsInput struct {
	From     string `json:"from" doc:"Start date YYYY-MM-DD (inclusive), or empty for 1 January this year"`
	To       string `json:"to" doc:"End date YYYY-MM-DD (inclusive), or empty for today"`
	Currency string `json:"currency" doc:"ISO currency code, or empty for every currency"`
	Category string `json:"category" doc:"A category name, or empty"`
	Project  string `json:"project" doc:"A project exactly as projects_summary shows it, or empty"`
	Client   string `json:"client" doc:"A client exactly as list_clients shows it, or empty"`
	GroupBy  string `json:"groupBy" enum:"category,project,client,month,vendor" doc:"How to group the totals"`
}

func (s *Session) expenseParams(ctx context.Context, f expenseFilter) (dbq.AIToolExpensesParams, error) {
	var p dbq.AIToolExpensesParams
	from, to, err := s.Range(f.From, f.To)
	if err != nil {
		return p, err
	}
	p.FromDate, p.ToDate = from, to
	if p.Currency, err = Currency("currency", f.Currency); err != nil {
		return p, err
	}
	if c := strings.TrimSpace(f.Category); c != "" {
		p.Category = &c
	}
	if p.ProjectID, err = s.ResolveProject(ctx, f.Project); err != nil {
		return p, err
	}
	if p.ClientID, err = s.ResolveClient(ctx, f.Client); err != nil {
		return p, err
	}
	return p, nil
}

func expenseTotals(ctx context.Context, in expenseTotalsInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.expenseParams(ctx, expenseFilter{in.From, in.To, in.Currency, in.Category, in.Project, in.Client})
	if err != nil {
		return nil, err
	}
	group := strings.ToLower(strings.TrimSpace(in.GroupBy))
	switch group {
	case "":
		group = "category"
	case "category", "project", "client", "month", "vendor":
	default:
		return nil, errors.New("groupBy must be category, project, client, month or vendor")
	}
	rows, err := s.Q.AIToolExpenseTotals(ctx, dbq.AIToolExpenseTotalsParams{
		GroupBy: group, FromDate: p.FromDate, ToDate: p.ToDate, Currency: p.Currency, Category: p.Category, ProjectID: p.ProjectID, ClientID: p.ClientID,
	})
	if err != nil {
		return nil, err
	}
	type line struct {
		Currency string `json:"currency"`
		Group    string `json:"group"`
		Count    int64  `json:"count"`
		Total    string `json:"total"`
		Billable string `json:"billable"`
		Billed   string `json:"billed" doc:"Passed on to a client on an invoice"`
	}
	out := []line{}
	var totals currencyTotals
	for _, r := range rows {
		label := r.GroupKey
		switch group {
		case "project":
			if id, err := uuid.Parse(r.GroupKey); err == nil {
				label = s.ProjectLabel(ctx, id, r.GroupName)
			} else {
				label = "(no project)"
			}
		case "client":
			if id, err := uuid.Parse(r.GroupKey); err == nil {
				label = s.ClientLabel(ctx, id, r.GroupName)
			} else {
				label = "(no client)"
			}
		case "vendor":
			label = s.Redact(ctx, r.GroupKey)
			if label == "" {
				label = "(no vendor)"
			}
		case "category":
			if label == "" {
				label = "(uncategorized)"
			}
		}
		out = append(out, line{r.Currency, label, r.ExpenseCount, Amount(r.Currency, r.Total), Amount(r.Currency, r.Billable), Amount(r.Currency, r.Billed)})
		totals.add(r.Currency, r.Total)
	}
	return map[string]any{
		"dateRange":         DateRange{p.FromDate.Format(dateLayout), p.ToDate.Format(dateLayout)},
		"groupBy":           group,
		"basis":             "Expenses by expense date that aren't archived, in the currency they were paid in. A project's client counts as the expense's client. " + perCurrencyNote,
		"groups":            out,
		"totalsPerCurrency": totals.list(),
	}, nil
}

type findExpensesInput struct {
	From          string `json:"from" doc:"Start date YYYY-MM-DD (inclusive), or empty for 1 January this year"`
	To            string `json:"to" doc:"End date YYYY-MM-DD (inclusive), or empty for today"`
	Currency      string `json:"currency" doc:"ISO currency code, or empty for every currency"`
	Category      string `json:"category" doc:"A category name, or empty"`
	Project       string `json:"project" doc:"A project exactly as projects_summary shows it, or empty"`
	Client        string `json:"client" doc:"A client exactly as list_clients shows it, or empty"`
	Uncategorized bool   `json:"uncategorized" doc:"Only expenses without a category"`
	Limit         int    `json:"limit" doc:"How many expenses, 0 to 50 (0 means 20)"`
}

func findExpenses(ctx context.Context, in findExpensesInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.expenseParams(ctx, expenseFilter{in.From, in.To, in.Currency, in.Category, in.Project, in.Client})
	if err != nil {
		return nil, err
	}
	p.Uncategorized = in.Uncategorized
	p.RowLimit = limit(in.Limit, 20, 50)
	rows, err := s.Q.AIToolExpenses(ctx, p)
	if err != nil {
		return nil, err
	}
	type line struct {
		Date        string `json:"date"`
		Vendor      string `json:"vendor"`
		Description string `json:"description"`
		Category    string `json:"category"`
		Currency    string `json:"currency"`
		Amount      string `json:"amount"`
		Project     string `json:"project"`
		Client      string `json:"client"`
		Billable    bool   `json:"billable"`
		Billed      bool   `json:"billed"`
	}
	out := []line{}
	for _, r := range rows {
		l := line{
			Date: r.ExpenseDate.Format(dateLayout), Vendor: s.Redact(ctx, r.Vendor), Description: s.Redact(ctx, r.Description),
			Category: r.Category, Currency: r.Currency, Amount: Amount(r.Currency, r.Amount), Billable: r.Billable, Billed: r.Billed,
		}
		if r.ProjectID != nil && r.ProjectName != nil {
			l.Project = s.ProjectLabel(ctx, *r.ProjectID, *r.ProjectName)
		}
		if r.ClientID != nil && r.ClientName != nil {
			l.Client = s.ClientLabel(ctx, *r.ClientID, *r.ClientName)
		}
		out = append(out, l)
	}
	return map[string]any{
		"dateRange": DateRange{p.FromDate.Format(dateLayout), p.ToDate.Format(dateLayout)},
		"expenses":  out,
		"truncated": len(out) == int(p.RowLimit),
	}, nil
}

// ── projects and time ───────────────────────────────────────────────────────

type projectsInput struct {
	Client          string `json:"client" doc:"A client exactly as list_clients shows it, or empty"`
	From            string `json:"from" doc:"Start of the period for time and expenses, YYYY-MM-DD, or empty for 1 January this year"`
	To              string `json:"to" doc:"End of the period, YYYY-MM-DD, or empty for today"`
	IncludeArchived bool   `json:"includeArchived" doc:"Also list archived projects"`
}

type workLine struct {
	Unit             string `json:"unit"`
	Currency         string `json:"currency"`
	Entries          int64  `json:"entries"`
	Quantity         string `json:"quantity"`
	BillableQuantity string `json:"billableQuantity"`
	BilledAmount     string `json:"billedAmount"`
	UnbilledAmount   string `json:"unbilledAmount"`
}

func toWorkLine(r dbq.AIToolWorkTotalsRow) workLine {
	return workLine{
		Unit: r.Unit, Currency: r.Currency, Entries: r.EntryCount, Quantity: r.Quantity.String(), BillableQuantity: r.BillableQuantity.String(),
		BilledAmount: Amount(r.Currency, r.BilledAmount), UnbilledAmount: Amount(r.Currency, r.UnbilledAmount),
	}
}

func projectsSummary(ctx context.Context, in projectsInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := s.Range(in.From, in.To)
	if err != nil {
		return nil, err
	}
	client, err := s.ResolveClient(ctx, in.Client)
	if err != nil {
		return nil, err
	}
	projs, err := s.Q.AIToolProjects(ctx, dbq.AIToolProjectsParams{IncludeArchived: in.IncludeArchived, ClientID: client})
	if err != nil {
		return nil, err
	}
	work, err := s.Q.AIToolWorkTotals(ctx, dbq.AIToolWorkTotalsParams{FromDate: from, ToDate: to, ClientID: client})
	if err != nil {
		return nil, err
	}
	exps, err := s.Q.AIToolProjectExpenseTotals(ctx, dbq.AIToolProjectExpenseTotalsParams{FromDate: from, ToDate: to})
	if err != nil {
		return nil, err
	}
	workBy := map[uuid.UUID][]workLine{}
	for _, w := range work {
		workBy[w.ProjectID] = append(workBy[w.ProjectID], toWorkLine(w))
	}
	expBy := map[uuid.UUID][]currencyAmount{}
	for _, e := range exps {
		if e.ProjectID != nil {
			expBy[*e.ProjectID] = append(expBy[*e.ProjectID], currencyAmount{e.Currency, Amount(e.Currency, e.Total)})
		}
	}
	type line struct {
		Project          string           `json:"project"`
		Client           string           `json:"client"`
		Status           string           `json:"status"`
		Currency         string           `json:"currency"`
		HourlyRate       string           `json:"hourlyRate"`
		Budget           string           `json:"budget"`
		PaymentTermsDays *int32           `json:"paymentTermsDays"`
		BillingFrequency string           `json:"billingFrequency"`
		StartDate        string           `json:"startDate"`
		EndDate          string           `json:"endDate"`
		Work             []workLine       `json:"work"`
		Expenses         []currencyAmount `json:"expenses"`
	}
	out := []line{}
	for _, p := range projs {
		l := line{
			Project: s.ProjectLabel(ctx, p.ID, p.Name), Client: s.ClientLabel(ctx, p.ClientID, p.ClientName), Status: p.Status,
			Currency: p.Currency, PaymentTermsDays: p.PaymentTerms, BillingFrequency: p.BillingFrequency,
			StartDate: dateStr(p.StartDate), EndDate: dateStr(p.EndDate), Work: workBy[p.ID], Expenses: expBy[p.ID],
		}
		if p.HourlyRate != nil {
			l.HourlyRate = p.HourlyRate.String()
		}
		if p.Budget != nil {
			l.Budget = Amount(p.Currency, *p.Budget)
		}
		if l.Work == nil {
			l.Work = []workLine{}
		}
		if l.Expenses == nil {
			l.Expenses = []currencyAmount{}
		}
		out = append(out, l)
	}
	return map[string]any{
		"dateRange": DateRange{from.Format(dateLayout), to.Format(dateLayout)},
		"basis":     "Projects (archived ones only when asked). work and expenses cover the date range; work is per unit and currency, billed = already on an invoice. Rates and budgets are in the project currency. " + perCurrencyNote,
		"projects":  out,
	}, nil
}

type timeInput struct {
	From    string `json:"from" doc:"Start date YYYY-MM-DD (inclusive), or empty for 1 January this year"`
	To      string `json:"to" doc:"End date YYYY-MM-DD (inclusive), or empty for today"`
	Project string `json:"project" doc:"A project exactly as projects_summary shows it, or empty"`
	Client  string `json:"client" doc:"A client exactly as list_clients shows it, or empty"`
}

func timeLogged(ctx context.Context, in timeInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := s.Range(in.From, in.To)
	if err != nil {
		return nil, err
	}
	project, err := s.ResolveProject(ctx, in.Project)
	if err != nil {
		return nil, err
	}
	client, err := s.ResolveClient(ctx, in.Client)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.AIToolWorkTotals(ctx, dbq.AIToolWorkTotalsParams{FromDate: from, ToDate: to, ProjectID: project, ClientID: client})
	if err != nil {
		return nil, err
	}
	if err := s.loadLedger(ctx); err != nil {
		return nil, err
	}
	type line struct {
		Project          string `json:"project"`
		Unit             string `json:"unit"`
		Currency         string `json:"currency"`
		Entries          int64  `json:"entries"`
		Quantity         string `json:"quantity"`
		BillableQuantity string `json:"billableQuantity"`
		BilledAmount     string `json:"billedAmount"`
		UnbilledAmount   string `json:"unbilledAmount"`
	}
	out := []line{}
	qty := map[string]decimal.Decimal{}
	var units []string
	for _, r := range rows {
		w := toWorkLine(r)
		out = append(out, line{s.ProjectLabel(ctx, r.ProjectID, ""), w.Unit, w.Currency, w.Entries, w.Quantity, w.BillableQuantity, w.BilledAmount, w.UnbilledAmount})
		if _, ok := qty[r.Unit]; !ok {
			units = append(units, r.Unit)
		}
		qty[r.Unit] = qty[r.Unit].Add(r.Quantity)
	}
	sort.Strings(units)
	type unitTotal struct {
		Unit     string `json:"unit"`
		Quantity string `json:"quantity"`
	}
	ut := []unitTotal{}
	for _, u := range units {
		ut = append(ut, unitTotal{u, qty[u].String()})
	}
	return map[string]any{
		"dateRange":       DateRange{from.Format(dateLayout), to.Format(dateLayout)},
		"basis":           "Work logs that aren't archived, by work date. Quantities are in each entry's unit (hrs, days…); amounts are in the currency the work was logged in. quantityPerUnit adds quantities of the same unit only. " + perCurrencyNote,
		"work":            out,
		"quantityPerUnit": ut,
	}, nil
}
