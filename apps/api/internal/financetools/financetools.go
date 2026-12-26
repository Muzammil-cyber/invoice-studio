// Package financetools holds the read-only, typed tools that finance Q&A
// lets the model call (invoices, payments, accounts, transactions, transfers,
// conversions, FX gains and losses, fees, expenses, projects and time). The model never writes SQL: it picks a tool and fills
// in a small, typed input; the tool runs a fixed query and returns amounts as
// decimal strings with their currency, computed in Go and never summed across
// currencies.
//
// Tools read their per-request state (database, today's date, how clients
// are named) from a Session in the context, so features added later
// (accounts, transactions, expenses) can register more tools into the same
// ai.Registry and use the same Session helpers.
package financetools

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

const dateLayout = "2006-01-02"

// Session is the state of one finance question.
type Session struct {
	Q     *dbq.Queries
	Today time.Time
	// RevealNames sends real client names to the model. When false, clients
	// appear as "Client 1", "Client 2"… and the API shows the key to the
	// owner next to the answer.
	RevealNames bool

	once    sync.Once
	loadErr error
	labels  map[uuid.UUID]string
	names   map[uuid.UUID]string
	byLabel map[string]uuid.UUID
	mu      sync.Mutex
	used    map[uuid.UUID]bool

	// Accounts and projects, loaded on first use by the ledger tools.
	ledger ledgerIndex
}

type sessionKey struct{}

// WithSession attaches s to ctx for the tools.
func WithSession(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, sessionKey{}, s)
}

// SessionFrom returns the session in ctx.
func SessionFrom(ctx context.Context) (*Session, error) {
	s, ok := ctx.Value(sessionKey{}).(*Session)
	if !ok || s == nil {
		return nil, errors.New("finance tools need a session")
	}
	return s, nil
}

func (s *Session) load(ctx context.Context) error {
	s.once.Do(func() {
		rows, err := s.Q.FinanceToolListClients(ctx)
		if err != nil {
			s.loadErr = err
			return
		}
		s.labels, s.names, s.byLabel, s.used = map[uuid.UUID]string{}, map[uuid.UUID]string{}, map[string]uuid.UUID{}, map[uuid.UUID]bool{}
		for i, r := range rows {
			label := fmt.Sprintf("Client %d", i+1)
			if s.RevealNames {
				label = r.Name
				if _, dup := s.byLabel[strings.ToLower(label)]; dup {
					label = fmt.Sprintf("%s (%d)", r.Name, i+1)
				}
			}
			s.labels[r.ID], s.names[r.ID] = label, r.Name
			s.byLabel[strings.ToLower(label)] = r.ID
		}
	})
	return s.loadErr
}

// ClientLabel is how a client is shown to the model.
func (s *Session) ClientLabel(ctx context.Context, id uuid.UUID, name string) string {
	if err := s.load(ctx); err == nil {
		if l, ok := s.labels[id]; ok {
			s.mu.Lock()
			s.used[id] = true
			s.mu.Unlock()
			return l
		}
	}
	if s.RevealNames {
		return name
	}
	return "Archived client"
}

// ResolveClient finds a client from a label the model passes back.
func (s *Session) ResolveClient(ctx context.Context, ref string) (*uuid.UUID, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	if id, ok := s.byLabel[strings.ToLower(ref)]; ok {
		return &id, nil
	}
	if s.RevealNames {
		var found []uuid.UUID
		for id, n := range s.names {
			if strings.Contains(strings.ToLower(n), strings.ToLower(ref)) {
				found = append(found, id)
			}
		}
		if len(found) == 1 {
			return &found[0], nil
		}
	}
	return nil, fmt.Errorf("no client matches %q; call list_clients and pass a client exactly as listed", ref)
}

// AIClientRef maps a label used in an answer to the real client.
type AIClientRef struct {
	Label string    `json:"label" doc:"How the client appeared to the AI, e.g. Client 1"`
	ID    uuid.UUID `json:"id" format:"uuid"`
	Name  string    `json:"name" doc:"The client's real name, shown only to you"`
}

// UsedClients lists the clients the model has seen, for the answer's key.
func (s *Session) UsedClients() []AIClientRef {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AIClientRef, 0, len(s.used))
	for id := range s.used {
		out = append(out, AIClientRef{Label: s.labels[id], ID: id, Name: s.names[id]})
	}
	// Stable order: by label number/name.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && labelLess(out[j].Label, out[j-1].Label); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func labelLess(a, b string) bool {
	na, ea := strconv.Atoi(strings.TrimPrefix(a, "Client "))
	nb, eb := strconv.Atoi(strings.TrimPrefix(b, "Client "))
	if ea == nil && eb == nil {
		return na < nb
	}
	return a < b
}

// Amount formats d in currency code with its minor units.
func Amount(code string, d decimal.Decimal) string {
	c, err := money.Lookup(code)
	if err != nil {
		return d.StringFixed(2)
	}
	return c.Round(d).StringFixed(c.MinorUnits)
}

// Currency checks an optional ISO currency code from the model.
func Currency(field, code string) (*string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return nil, nil
	}
	if _, err := money.Lookup(code); err != nil {
		return nil, fmt.Errorf("%s: %q is not a currency code; use an ISO code such as USD or EUR, or leave it empty", field, code)
	}
	return &code, nil
}

// Date checks an optional YYYY-MM-DD date from the model.
func Date(field, s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return nil, fmt.Errorf("%s must be a date like 2027-01-31 or empty", field)
	}
	return &t, nil
}

// Range resolves from/to dates. Empty from means the start of this year;
// empty to means today.
func (s *Session) Range(from, to string) (time.Time, time.Time, error) {
	f, err := Date("from", from)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	t, err := Date("to", to)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	start := time.Date(s.Today.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	end := s.Today
	if f != nil {
		start = *f
	}
	if t != nil {
		end = *t
	}
	if end.Before(start) {
		return start, end, errors.New("'to' is before 'from'; swap them")
	}
	return start, end, nil
}

func limit(n, def, maxN int) int32 {
	if n <= 0 {
		return int32(def)
	}
	if n > maxN {
		return int32(maxN)
	}
	return int32(n)
}

func dateStr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(dateLayout)
}

// DateRange is echoed in every result so answers can state it.
type DateRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Register adds every finance tool to reg: invoices and payments, plus
// accounts, money movement, expenses, projects and time (ledger.go).
func Register(reg *ai.Registry) error {
	if err := RegisterInvoiceTools(reg); err != nil {
		return err
	}
	return RegisterLedgerTools(reg)
}

// RegisterInvoiceTools adds the invoice and payment tools to reg.
func RegisterInvoiceTools(reg *ai.Registry) error {
	return reg.Register(
		ai.NewTool("list_clients", "List all active clients as they should be referred to in other tools and in the answer.", listClients),
		ai.NewTool("outstanding_balances", "Unpaid balances of issued invoices per currency as of today, with how much of it is overdue.", outstanding),
		ai.NewTool("payments_received", "Payments received in a date range per currency (voided payments excluded), and how much of them was applied to invoices.", paymentsReceived),
		ai.NewTool("invoiced_totals", "Totals of invoices issued in a date range per currency (drafts and void invoices excluded), with how much of them is paid.", invoicedTotals),
		ai.NewTool("top_clients", "Clients ranked by amount invoiced or paid in one currency over a date range.", topClients),
		ai.NewTool("find_invoices", "Look up individual invoices by status, client, number, currency or issue date range. Newest first.", findInvoices),
		ai.NewTool("find_payments", "Look up individual payments by client, currency or date received. Newest first.", findPayments),
	)
}

type noInput struct{}

func listClients(ctx context.Context, _ noInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	rows, err := s.Q.FinanceToolListClients(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.ClientLabel(ctx, r.ID, r.Name))
	}
	return map[string]any{"clients": out}, nil
}

type currencyInput struct {
	Currency string `json:"currency" doc:"ISO currency code such as USD, or empty for every currency"`
}

func outstanding(ctx context.Context, in currencyInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	cur, err := Currency("currency", in.Currency)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.FinanceToolOutstanding(ctx, dbq.FinanceToolOutstandingParams{AsOf: s.Today, Currency: cur})
	if err != nil {
		return nil, err
	}
	type line struct {
		Currency     string `json:"currency"`
		Outstanding  string `json:"outstanding"`
		InvoiceCount int64  `json:"invoiceCount"`
		Overdue      string `json:"overdue"`
		OverdueCount int64  `json:"overdueCount"`
	}
	out := []line{}
	for _, r := range rows {
		out = append(out, line{r.Currency, Amount(r.Currency, r.Outstanding), r.InvoiceCount, Amount(r.Currency, r.Overdue), r.OverdueCount})
	}
	return map[string]any{
		"asOf":       s.Today.Format(dateLayout),
		"basis":      "Issued invoices with a balance left (total minus payments applied). Overdue means past the due date. Drafts and void invoices are excluded.",
		"currencies": out,
	}, nil
}

type rangeInput struct {
	From     string `json:"from" doc:"Start date YYYY-MM-DD (inclusive), or empty for 1 January this year"`
	To       string `json:"to" doc:"End date YYYY-MM-DD (inclusive), or empty for today"`
	Currency string `json:"currency" doc:"ISO currency code such as USD, or empty for every currency"`
}

func paymentsReceived(ctx context.Context, in rangeInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := s.Range(in.From, in.To)
	if err != nil {
		return nil, err
	}
	cur, err := Currency("currency", in.Currency)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.FinanceToolPaymentsReceived(ctx, dbq.FinanceToolPaymentsReceivedParams{FromDate: from, ToDate: to, Currency: cur})
	if err != nil {
		return nil, err
	}
	type line struct {
		Currency     string `json:"currency"`
		Received     string `json:"received"`
		PaymentCount int64  `json:"paymentCount"`
		Applied      string `json:"appliedToInvoices"`
		Unapplied    string `json:"clientCredit"`
	}
	out := []line{}
	for _, r := range rows {
		out = append(out, line{r.Currency, Amount(r.Currency, r.Received), r.PaymentCount, Amount(r.Currency, r.Applied), Amount(r.Currency, r.Received.Sub(r.Applied))})
	}
	return map[string]any{
		"dateRange":  DateRange{from.Format(dateLayout), to.Format(dateLayout)},
		"basis":      "Payments by the date they were received, in the currency they were received in. Voided payments are excluded. clientCredit is the part not yet applied to an invoice.",
		"currencies": out,
	}, nil
}

func invoicedTotals(ctx context.Context, in rangeInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := s.Range(in.From, in.To)
	if err != nil {
		return nil, err
	}
	cur, err := Currency("currency", in.Currency)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.FinanceToolInvoiced(ctx, dbq.FinanceToolInvoicedParams{FromDate: from, ToDate: to, Currency: cur})
	if err != nil {
		return nil, err
	}
	type line struct {
		Currency     string `json:"currency"`
		Invoiced     string `json:"invoiced"`
		InvoiceCount int64  `json:"invoiceCount"`
		Paid         string `json:"paid"`
		Balance      string `json:"balance"`
	}
	out := []line{}
	for _, r := range rows {
		out = append(out, line{r.Currency, Amount(r.Currency, r.Invoiced), r.InvoiceCount, Amount(r.Currency, r.Paid), Amount(r.Currency, r.Invoiced.Sub(r.Paid))})
	}
	return map[string]any{
		"dateRange":  DateRange{from.Format(dateLayout), to.Format(dateLayout)},
		"basis":      "Issued invoices by issue date, including taxes and charges. Drafts and void invoices are excluded. paid is what has been applied to these invoices so far, whenever it was received.",
		"currencies": out,
	}, nil
}

type topClientsInput struct {
	From     string `json:"from" doc:"Start date YYYY-MM-DD (inclusive), or empty for 1 January this year"`
	To       string `json:"to" doc:"End date YYYY-MM-DD (inclusive), or empty for today"`
	Currency string `json:"currency" doc:"ISO currency code such as USD (required: amounts in different currencies are never added together)"`
	Measure  string `json:"measure" enum:"invoiced,paid" doc:"invoiced = issued invoice totals by issue date; paid = payments received by date received"`
	Limit    int    `json:"limit" doc:"How many clients, 1 to 20 (0 means 5)"`
}

func topClients(ctx context.Context, in topClientsInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := s.Range(in.From, in.To)
	if err != nil {
		return nil, err
	}
	cur, err := Currency("currency", in.Currency)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, errors.New("currency is required: amounts in different currencies are never added together; call once per currency")
	}
	type line struct {
		Client string `json:"client"`
		Amount string `json:"amount"`
		Count  int64  `json:"count"`
	}
	out := []line{}
	n := limit(in.Limit, 5, 20)
	switch strings.ToLower(in.Measure) {
	case "paid":
		rows, err := s.Q.FinanceToolTopClientsPaid(ctx, dbq.FinanceToolTopClientsPaidParams{Currency: *cur, FromDate: from, ToDate: to, RowLimit: n})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out = append(out, line{s.ClientLabel(ctx, r.ClientID, r.ClientName), Amount(*cur, r.Amount), r.ItemCount})
		}
	case "invoiced", "":
		rows, err := s.Q.FinanceToolTopClientsInvoiced(ctx, dbq.FinanceToolTopClientsInvoicedParams{Currency: *cur, FromDate: from, ToDate: to, RowLimit: n})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out = append(out, line{s.ClientLabel(ctx, r.ClientID, r.ClientName), Amount(*cur, r.Amount), r.ItemCount})
		}
	default:
		return nil, errors.New("measure must be invoiced or paid")
	}
	return map[string]any{
		"dateRange": DateRange{from.Format(dateLayout), to.Format(dateLayout)},
		"currency":  *cur,
		"measure":   strings.ToLower(in.Measure),
		"clients":   out,
	}, nil
}

type findInvoicesInput struct {
	Status   string `json:"status" enum:",draft,issued,void,unpaid,overdue,paid" doc:"Filter by status; empty for any. unpaid and overdue mean issued with a balance left (overdue: past due)."`
	Client   string `json:"client" doc:"A client exactly as list_clients shows it, or empty"`
	Number   string `json:"number" doc:"An invoice number such as INV-2027-004, or empty"`
	Currency string `json:"currency" doc:"ISO currency code, or empty"`
	From     string `json:"from" doc:"Issued on or after YYYY-MM-DD, or empty"`
	To       string `json:"to" doc:"Issued on or before YYYY-MM-DD, or empty"`
	Limit    int    `json:"limit" doc:"How many invoices, 1 to 50 (0 means 20)"`
}

func findInvoices(ctx context.Context, in findInvoicesInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	p := dbq.FinanceToolFindInvoicesParams{Today: s.Today, RowLimit: limit(in.Limit, 20, 50)}
	if st := strings.ToLower(strings.TrimSpace(in.Status)); st != "" {
		p.Status = &st
	}
	if p.ClientID, err = s.ResolveClient(ctx, in.Client); err != nil {
		return nil, err
	}
	if n := strings.TrimSpace(in.Number); n != "" {
		p.Number = &n
	}
	if p.Currency, err = Currency("currency", in.Currency); err != nil {
		return nil, err
	}
	if p.FromDate, err = Date("from", in.From); err != nil {
		return nil, err
	}
	if p.ToDate, err = Date("to", in.To); err != nil {
		return nil, err
	}
	rows, err := s.Q.FinanceToolFindInvoices(ctx, p)
	if err != nil {
		return nil, err
	}
	type line struct {
		Number      string `json:"number"`
		Status      string `json:"status"`
		Client      string `json:"client"`
		Currency    string `json:"currency"`
		IssueDate   string `json:"issueDate"`
		DueDate     string `json:"dueDate"`
		Total       string `json:"total"`
		Paid        string `json:"paid"`
		Balance     string `json:"balance"`
		DaysOverdue int    `json:"daysOverdue"`
	}
	out := []line{}
	for _, r := range rows {
		number := "(draft, no number yet)"
		if r.Number != nil {
			number = *r.Number
		}
		status := r.Status
		overdue := 0
		if r.Status == "issued" {
			switch {
			case r.AmountPaid.GreaterThanOrEqual(r.Total):
				status = "paid"
			case r.DueDate != nil && r.DueDate.Before(s.Today):
				status = "overdue"
				overdue = int(s.Today.Sub(*r.DueDate).Hours() / 24)
			case r.AmountPaid.IsPositive():
				status = "partly paid"
			default:
				status = "unpaid"
			}
		}
		balance := r.Total.Sub(r.AmountPaid)
		if r.Status != "issued" {
			balance = decimal.Zero
		}
		out = append(out, line{
			Number: number, Status: status, Client: s.ClientLabel(ctx, r.ClientID, r.ClientName), Currency: r.Currency,
			IssueDate: dateStr(r.IssueDate), DueDate: dateStr(r.DueDate),
			Total: Amount(r.Currency, r.Total), Paid: Amount(r.Currency, r.AmountPaid), Balance: Amount(r.Currency, balance),
			DaysOverdue: overdue,
		})
	}
	return map[string]any{"today": s.Today.Format(dateLayout), "invoices": out, "truncated": len(out) == int(p.RowLimit)}, nil
}

type findPaymentsInput struct {
	Client   string `json:"client" doc:"A client exactly as list_clients shows it, or empty"`
	Currency string `json:"currency" doc:"ISO currency code, or empty"`
	From     string `json:"from" doc:"Received on or after YYYY-MM-DD, or empty"`
	To       string `json:"to" doc:"Received on or before YYYY-MM-DD, or empty"`
	Limit    int    `json:"limit" doc:"How many payments, 1 to 50 (0 means 20)"`
}

func findPayments(ctx context.Context, in findPaymentsInput) (any, error) {
	s, err := SessionFrom(ctx)
	if err != nil {
		return nil, err
	}
	p := dbq.FinanceToolFindPaymentsParams{RowLimit: limit(in.Limit, 20, 50)}
	if p.ClientID, err = s.ResolveClient(ctx, in.Client); err != nil {
		return nil, err
	}
	if p.Currency, err = Currency("currency", in.Currency); err != nil {
		return nil, err
	}
	if p.FromDate, err = Date("from", in.From); err != nil {
		return nil, err
	}
	if p.ToDate, err = Date("to", in.To); err != nil {
		return nil, err
	}
	rows, err := s.Q.FinanceToolFindPayments(ctx, p)
	if err != nil {
		return nil, err
	}
	type line struct {
		Client     string `json:"client"`
		Currency   string `json:"currency"`
		Amount     string `json:"amount"`
		ReceivedOn string `json:"receivedOn"`
		Method     string `json:"method"`
		Applied    string `json:"appliedToInvoices"`
	}
	out := []line{}
	for _, r := range rows {
		out = append(out, line{s.ClientLabel(ctx, r.ClientID, r.ClientName), r.Currency, Amount(r.Currency, r.Amount), r.ReceivedOn.Format(dateLayout), r.Method, Amount(r.Currency, r.Applied)})
	}
	return map[string]any{"payments": out, "truncated": len(out) == int(p.RowLimit)}, nil
}
