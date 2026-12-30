package work

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// ProjectInput creates or replaces a project.
type ProjectInput struct {
	ClientID   string  `json:"clientId" format:"uuid"`
	Name       string  `json:"name" maxLength:"200" example:"Website rebuild"`
	Status     string  `json:"status,omitempty" enum:"active,paused,done,archived" doc:"Defaults to active"`
	Currency   string  `json:"currency,omitempty" maxLength:"3" doc:"Defaults to the client's currency, then USD"`
	HourlyRate *string `json:"hourlyRate,omitempty" doc:"Default rate for new work logs, a decimal string in the project currency" example:"60"`
	Budget     *string `json:"budget,omitempty" doc:"Optional budget in the project currency" example:"5000"`
	Notes      string  `json:"notes,omitempty" maxLength:"4000" doc:"Private, never printed"`
	// Terms, usually copied from the contract. All optional.
	PaymentTerms     *int   `json:"paymentTerms,omitempty" minimum:"0" maximum:"365" doc:"Days to pay invoices billed from this project; empty uses the client's terms"`
	BillingFrequency string `json:"billingFrequency,omitempty" enum:"weekly,biweekly,monthly,quarterly,milestone,one_off" doc:"How often the work is invoiced"`
	StartDate        string `json:"startDate,omitempty" format:"date"`
	EndDate          string `json:"endDate,omitempty" format:"date"`
}

// Project is a piece of work for one client.
type Project struct {
	ID         string  `json:"id" format:"uuid"`
	ClientID   string  `json:"clientId" format:"uuid"`
	ClientName string  `json:"clientName"`
	Name       string  `json:"name"`
	Status     string  `json:"status" enum:"active,paused,done,archived"`
	Currency   string  `json:"currency" example:"USD"`
	HourlyRate *string `json:"hourlyRate" nullable:"true" example:"60.00"`
	Budget     *string `json:"budget" nullable:"true" example:"5000.00"`
	Notes      string  `json:"notes"`
	// PaymentTerms is in days; null uses the client's terms.
	PaymentTerms     *int      `json:"paymentTerms" nullable:"true"`
	BillingFrequency string    `json:"billingFrequency" doc:"weekly, biweekly, monthly, quarterly, milestone, one_off, or empty"`
	StartDate        *string   `json:"startDate" nullable:"true" format:"date"`
	EndDate          *string   `json:"endDate" nullable:"true" format:"date"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// ProjectListFilter narrows the project list.
type ProjectListFilter struct {
	ClientID string `query:"client" format:"uuid"`
	Status   string `query:"status" enum:"active,paused,done,archived,all" doc:"Leave out to list every project except archived ones"`
	Search   string `query:"q" maxLength:"100" doc:"Matches the project or client name"`
	Cursor   string `query:"cursor" doc:"nextCursor from the previous page"`
	Limit    int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

// ProjectListResult is a page of projects, by name.
type ProjectListResult struct {
	Items      []Project `json:"items"`
	NextCursor *string   `json:"nextCursor" nullable:"true"`
}

var projectStatuses = map[string]bool{"active": true, "paused": true, "done": true, "archived": true}

type projectFields struct {
	clientID           uuid.UUID
	name, status, cur  string
	notes              string
	hourlyRate, budget *decimal.Decimal
	terms              termFields
}

func checkProject(ctx context.Context, q *dbq.Queries, in ProjectInput) (projectFields, error) {
	var fe fieldErrors
	var f projectFields
	c, ok, err := activeClient(ctx, q, &fe, "body.clientId", in.ClientID)
	if err != nil {
		return f, err
	}
	if ok {
		f.clientID = c.ID
	}
	f.name = strings.TrimSpace(in.Name)
	if f.name == "" {
		fe.add("body.name", "give the project a name")
	}
	f.status = in.Status
	if f.status == "" {
		f.status = "active"
	}
	if !projectStatuses[f.status] {
		fe.add("body.status", "must be active, paused, done or archived")
	}
	f.cur = strings.ToUpper(strings.TrimSpace(in.Currency))
	if f.cur == "" && c.DefaultCurrency != nil {
		f.cur = *c.DefaultCurrency
	}
	if f.cur == "" {
		f.cur = "USD"
	}
	cur, curErr := money.Lookup(f.cur)
	if curErr != nil {
		fe.add("body.currency", "%s is not a supported currency", f.cur)
	}
	if in.HourlyRate != nil && strings.TrimSpace(*in.HourlyRate) != "" {
		if v, ok := parseDecimal(&fe, "body.hourlyRate", *in.HourlyRate, 4); ok {
			f.hourlyRate = &v
		}
	}
	if in.Budget != nil && strings.TrimSpace(*in.Budget) != "" {
		if v, ok := parseDecimal(&fe, "body.budget", *in.Budget, 4); ok {
			switch {
			case !v.IsPositive():
				fe.add("body.budget", "a budget must be more than 0; leave it empty for no budget")
			case curErr == nil && !v.Equal(cur.Round(v)):
				fe.add("body.budget", "%s amounts have at most %d decimal places", cur.Code, cur.MinorUnits)
			default:
				f.budget = &v
			}
		}
	}
	f.notes = strings.TrimSpace(in.Notes)
	f.terms = checkTerms(&fe, in.PaymentTerms, in.BillingFrequency, in.StartDate, in.EndDate)
	return f, fe.err("the project has problems")
}

// CreateProject saves a new project.
func (s *Service) CreateProject(ctx context.Context, in ProjectInput) (Project, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		f, err := checkProject(ctx, q, in)
		if err != nil {
			return err
		}
		p, err := q.ProjectCreate(ctx, dbq.ProjectCreateParams{
			ClientID: f.clientID, Name: f.name, Status: f.status, Currency: f.cur,
			HourlyRate: f.hourlyRate, Budget: f.budget, Notes: f.notes,
			PaymentTerms: f.terms.paymentTerms, BillingFrequency: f.terms.frequency, StartDate: f.terms.start, EndDate: f.terms.end,
		})
		if err != nil {
			return err
		}
		id = p.ID
		return audit(ctx, q, "project.created", "project", p.ID, map[string]any{"name": f.name})
	})
	if err != nil {
		return Project{}, err
	}
	return s.GetProject(ctx, id)
}

// UpdateProject replaces a project's details. Logged work keeps the rate and
// currency it was logged with.
func (s *Service) UpdateProject(ctx context.Context, id uuid.UUID, in ProjectInput) (Project, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		cur, err := q.ProjectGetForUpdate(ctx, id)
		if err != nil {
			return notFound("project", err)
		}
		f, err := checkProject(ctx, q, in)
		if err != nil {
			return err
		}
		if _, err := q.ProjectUpdate(ctx, dbq.ProjectUpdateParams{
			ID: id, ClientID: f.clientID, Name: f.name, Status: f.status, Currency: f.cur,
			HourlyRate: f.hourlyRate, Budget: f.budget, Notes: f.notes,
			PaymentTerms: f.terms.paymentTerms, BillingFrequency: f.terms.frequency, StartDate: f.terms.start, EndDate: f.terms.end,
		}); err != nil {
			return err
		}
		data := map[string]any{"name": f.name}
		if cur.Status != f.status {
			data["status"] = f.status
		}
		return audit(ctx, q, "project.updated", "project", id, data)
	})
	if err != nil {
		return Project{}, err
	}
	return s.GetProject(ctx, id)
}

// DeleteProject removes a project that has no work, expenses, estimates or
// invoices. Its billing schedule goes with it; its contracts stay with the client.
func (s *Service) DeleteProject(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		p, err := q.ProjectGetForUpdate(ctx, id)
		if err != nil {
			return notFound("project", err)
		}
		has, err := q.ProjectHasRecords(ctx, id)
		if err != nil {
			return err
		}
		if has != nil && *has {
			return &ConflictError{Message: "This project has logged time, expenses, estimates or invoices, so it can't be deleted. Set its status to archived to hide it."}
		}
		for _, step := range []func(context.Context, uuid.UUID) error{q.ProjectDeleteRuns, q.ProjectDeleteSchedules} {
			if err := step(ctx, id); err != nil {
				return err
			}
		}
		if err := q.ProjectUnlinkContracts(ctx, id); err != nil {
			return err
		}
		if err := q.ProjectDelete(ctx, id); err != nil {
			return err
		}
		return audit(ctx, q, "project.deleted", "project", id, map[string]any{"name": p.Name})
	})
}

// GetProject returns one project.
func (s *Service) GetProject(ctx context.Context, id uuid.UUID) (Project, error) {
	p, err := dbq.New(s.pool).ProjectGet(ctx, id)
	if err != nil {
		return Project{}, notFound("project", err)
	}
	return projectToAPI(dbq.Project{
		ID: p.ID, ClientID: p.ClientID, Name: p.Name, Status: p.Status, Currency: p.Currency,
		HourlyRate: p.HourlyRate, Budget: p.Budget, Notes: p.Notes, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		PaymentTerms: p.PaymentTerms, BillingFrequency: p.BillingFrequency, StartDate: p.StartDate, EndDate: p.EndDate,
	}, p.ClientName), nil
}

func projectToAPI(p dbq.Project, clientName string) Project {
	minor := int32(2)
	if c, err := money.Lookup(p.Currency); err == nil {
		minor = c.MinorUnits
	}
	out := Project{
		ID: p.ID.String(), ClientID: p.ClientID.String(), ClientName: clientName, Name: p.Name, Status: p.Status,
		Currency: p.Currency, Notes: p.Notes, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		BillingFrequency: p.BillingFrequency, StartDate: dateString(p.StartDate), EndDate: dateString(p.EndDate),
	}
	if p.PaymentTerms != nil {
		n := int(*p.PaymentTerms)
		out.PaymentTerms = &n
	}
	if p.HourlyRate != nil {
		v := rateString(*p.HourlyRate, minor)
		out.HourlyRate = &v
	}
	if p.Budget != nil {
		v := p.Budget.StringFixed(minor)
		out.Budget = &v
	}
	return out
}

// rateString shows a rate with at least the currency's minor units.
func rateString(d decimal.Decimal, minor int32) string {
	if d.Equal(d.Round(minor)) {
		return d.StringFixed(minor)
	}
	return d.String()
}

// ListProjects returns a page of projects ordered by name.
func (s *Service) ListProjects(ctx context.Context, f ProjectListFilter) (ProjectListResult, error) {
	var fe fieldErrors
	p := dbq.ProjectListParams{Status: f.Status, Q: likePattern(f.Search)}
	p.ClientID = parseOptionalID(&fe, "query.client", f.ClientID)
	if f.Status != "" && f.Status != "all" && !projectStatuses[f.Status] {
		fe.add("query.status", "must be active, paused, done, archived or all")
	}
	if f.Cursor != "" {
		parts, ok := decodeCursor(f.Cursor, 2)
		id, err := uuid.Parse(lastOr(parts, ""))
		if !ok || err != nil {
			fe.add("query.cursor", badCursor)
		} else {
			p.HasCursor, p.AfterName, p.AfterID = true, parts[0], id
		}
	}
	if err := fe.err("the filter has problems"); err != nil {
		return ProjectListResult{}, err
	}
	limit := pageLimit(f.Limit)
	p.Lim = int32(limit + 1)
	rows, err := dbq.New(s.pool).ProjectList(ctx, p)
	if err != nil {
		return ProjectListResult{}, err
	}
	out := ProjectListResult{Items: []Project{}}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		c := encodeCursor(last.SortName, last.ID.String())
		out.NextCursor = &c
	}
	for _, r := range rows {
		out.Items = append(out.Items, projectToAPI(dbq.Project{
			ID: r.ID, ClientID: r.ClientID, Name: r.Name, Status: r.Status, Currency: r.Currency,
			HourlyRate: r.HourlyRate, Budget: r.Budget, Notes: r.Notes, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			PaymentTerms: r.PaymentTerms, BillingFrequency: r.BillingFrequency, StartDate: r.StartDate, EndDate: r.EndDate,
		}, r.ClientName))
	}
	return out, nil
}

func lastOr(parts []string, def string) string {
	if len(parts) == 0 {
		return def
	}
	return parts[len(parts)-1]
}

// ── summary ─────────────────────────────────────────────────────────────────

// ProjectWorkTotal sums a project's logged work in one unit and currency.
type ProjectWorkTotal struct {
	Unit                string `json:"unit" example:"hrs"`
	Currency            string `json:"currency"`
	Entries             int64  `json:"entries"`
	Quantity            string `json:"quantity" doc:"All logged quantity, billable or not" example:"42.5"`
	BillableQuantity    string `json:"billableQuantity"`
	NonBillableQuantity string `json:"nonBillableQuantity"`
	BilledAmount        string `json:"billedAmount" doc:"Billable work already on an invoice"`
	UnbilledAmount      string `json:"unbilledAmount" doc:"Billable work not invoiced yet"`
}

// ProjectExpenseTotal sums a project's expenses in one currency.
type ProjectExpenseTotal struct {
	Currency       string `json:"currency"`
	Entries        int64  `json:"entries"`
	Total          string `json:"total"`
	BilledAmount   string `json:"billedAmount"`
	UnbilledAmount string `json:"unbilledAmount" doc:"Billable expenses not invoiced yet"`
}

// ProjectBudget compares billable work with the project's budget.
type ProjectBudget struct {
	Amount      string `json:"amount"`
	Used        string `json:"used" doc:"Billable work logged in the project currency, billed or not"`
	Remaining   string `json:"remaining" doc:"Negative when over budget"`
	PercentUsed string `json:"percentUsed" example:"42.5"`
}

// ProjectInvoice is an invoice that work, expenses or an estimate of the project went onto.
type ProjectInvoice struct {
	ID        string  `json:"id" format:"uuid"`
	Number    *string `json:"number" nullable:"true"`
	Status    string  `json:"status" enum:"draft,issued,void"`
	Currency  string  `json:"currency"`
	Total     string  `json:"total"`
	Balance   string  `json:"balance"`
	IssueDate *string `json:"issueDate" nullable:"true" format:"date"`
}

// ProjectSummary is everything the project page shows besides the project itself.
type ProjectSummary struct {
	Work      []ProjectWorkTotal    `json:"work"`
	Budget    *ProjectBudget        `json:"budget,omitempty"`
	Expenses  []ProjectExpenseTotal `json:"expenses"`
	Estimates []EstimateListItem    `json:"estimates"`
	Invoices  []ProjectInvoice      `json:"invoices"`
}

// ProjectSummary totals a project's work, expenses, estimates and invoices.
func (s *Service) ProjectSummary(ctx context.Context, id uuid.UUID) (ProjectSummary, error) {
	q := dbq.New(s.pool)
	p, err := q.ProjectGet(ctx, id)
	if err != nil {
		return ProjectSummary{}, notFound("project", err)
	}
	out := ProjectSummary{Work: []ProjectWorkTotal{}, Expenses: []ProjectExpenseTotal{}, Estimates: []EstimateListItem{}, Invoices: []ProjectInvoice{}}

	work, err := q.ProjectWorkTotals(ctx, id)
	if err != nil {
		return out, err
	}
	type wkey struct{ unit, cur string }
	type wacc struct {
		entries               int64
		qty, billQty, nonBill decimal.Decimal
		billed, unbilled      decimal.Decimal
	}
	acc := map[wkey]*wacc{}
	var order []wkey
	for _, r := range work {
		k := wkey{r.Unit, r.Currency}
		a := acc[k]
		if a == nil {
			a = &wacc{}
			acc[k] = a
			order = append(order, k)
		}
		a.entries += r.Entries
		a.qty = a.qty.Add(r.Quantity)
		switch {
		case !r.Billable:
			a.nonBill = a.nonBill.Add(r.Quantity)
		case r.Billed:
			a.billQty = a.billQty.Add(r.Quantity)
			a.billed = a.billed.Add(r.Amount)
		default:
			a.billQty = a.billQty.Add(r.Quantity)
			a.unbilled = a.unbilled.Add(r.Amount)
		}
	}
	used := decimal.Zero
	for _, k := range order {
		a := acc[k]
		cur := mustCurrency(k.cur)
		out.Work = append(out.Work, ProjectWorkTotal{
			Unit: k.unit, Currency: k.cur, Entries: a.entries, Quantity: a.qty.String(),
			BillableQuantity: a.billQty.String(), NonBillableQuantity: a.nonBill.String(),
			BilledAmount: a.billed.StringFixed(cur.MinorUnits), UnbilledAmount: a.unbilled.StringFixed(cur.MinorUnits),
		})
		if k.cur == p.Currency {
			used = used.Add(a.billed).Add(a.unbilled)
		}
	}
	if p.Budget != nil && p.Budget.IsPositive() {
		cur := mustCurrency(p.Currency)
		pct := used.Mul(decimal.NewFromInt(100)).Div(*p.Budget).Round(1)
		out.Budget = &ProjectBudget{
			Amount: p.Budget.StringFixed(cur.MinorUnits), Used: used.StringFixed(cur.MinorUnits),
			Remaining: p.Budget.Sub(used).StringFixed(cur.MinorUnits), PercentUsed: pct.StringFixed(1),
		}
	}

	exp, err := q.ProjectExpenseTotals(ctx, &id)
	if err != nil {
		return out, err
	}
	expAcc := map[string]*ProjectExpenseTotal{}
	type eacc struct{ total, billed, unbilled decimal.Decimal }
	sums := map[string]*eacc{}
	var curs []string
	for _, r := range exp {
		if expAcc[r.Currency] == nil {
			expAcc[r.Currency] = &ProjectExpenseTotal{Currency: r.Currency}
			sums[r.Currency] = &eacc{}
			curs = append(curs, r.Currency)
		}
		t, sm := expAcc[r.Currency], sums[r.Currency]
		t.Entries += r.Entries
		sm.total = sm.total.Add(r.Amount)
		switch {
		case r.Billed:
			sm.billed = sm.billed.Add(r.Amount)
		case r.Billable:
			sm.unbilled = sm.unbilled.Add(r.Amount)
		}
	}
	for _, c := range curs {
		cur := mustCurrency(c)
		t, sm := expAcc[c], sums[c]
		t.Total, t.BilledAmount, t.UnbilledAmount = sm.total.StringFixed(cur.MinorUnits), sm.billed.StringFixed(cur.MinorUnits), sm.unbilled.StringFixed(cur.MinorUnits)
		out.Expenses = append(out.Expenses, *t)
	}

	est, err := s.ListEstimates(ctx, EstimateListFilter{ProjectID: id.String(), Limit: 50})
	if err != nil {
		return out, err
	}
	out.Estimates = est.Items

	invs, err := q.ProjectInvoices(ctx, id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	for _, i := range invs {
		cur := mustCurrency(i.Currency)
		out.Invoices = append(out.Invoices, ProjectInvoice{
			ID: i.ID.String(), Number: i.Number, Status: i.Status, Currency: i.Currency,
			Total: i.Total.StringFixed(cur.MinorUnits), Balance: i.Total.Sub(i.AmountPaid).StringFixed(cur.MinorUnits),
			IssueDate: dateString(i.IssueDate),
		})
	}
	return out, nil
}

// mustCurrency looks up a currency stored by this app; unknown codes (which
// validation never lets in) fall back to two minor units.
func mustCurrency(code string) money.Currency {
	c, err := money.Lookup(code)
	if err != nil {
		return money.Currency{Code: code, MinorUnits: 2}
	}
	return c
}
