package recurring

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/finance"
	"invoice-studio/api/internal/fx"
	"invoice-studio/api/internal/money"
)

// ExpectedIncome is what the billing schedules will invoice, worked out from
// the schedules themselves. Nothing is saved.
type ExpectedIncome struct {
	From   string           `json:"from" format:"date"`
	To     string           `json:"to" format:"date"`
	Totals []ExpectedAmount `json:"totals" doc:"One per currency"`
	// Total and RatesUsed are filled by the API when converted figures are asked for.
	Total     *finance.FinanceConvertedTotal `json:"total,omitempty" doc:"All currencies in the reporting currency, at the latest rates"`
	RatesUsed []fx.FxRateUsed                `json:"ratesUsed" doc:"The rates behind total"`
	Items     []ExpectedItem                 `json:"items" doc:"One per schedule that will invoice a fixed amount, or has drafts waiting"`
	Hourly    []string                       `json:"hourly" doc:"Schedules billed from logged time, whose amounts aren't known yet"`
}

// ExpectedAmount is a sum in one currency.
type ExpectedAmount struct {
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
}

// ExpectedItem is one schedule's share.
type ExpectedItem struct {
	ScheduleID string `json:"scheduleId" format:"uuid"`
	Name       string `json:"name"`
	ClientName string `json:"clientName"`
	Currency   string `json:"currency"`
	Amount     string `json:"amount"`
	Invoices   int    `json:"invoices" doc:"Drafts still to be made, plus those made and not issued"`
	FirstDate  string `json:"firstDate" format:"date"`
	LastDate   string `json:"lastDate" format:"date"`
}

// Expected adds up the next 12 months of scheduled invoices, and the drafts
// already made but not issued. Paused and ended schedules, and projects that
// are not active or have ended, add nothing further.
func (s *Service) Expected(ctx context.Context) (ExpectedIncome, error) {
	today := s.today()
	to := today.AddDate(1, 0, -1)
	out := ExpectedIncome{
		From: today.Format(dateLayout), To: to.Format(dateLayout),
		Totals: []ExpectedAmount{}, Items: []ExpectedItem{}, Hourly: []string{},
		RatesUsed: []fx.FxRateUsed{},
	}
	q := dbq.New(s.pool)
	rows, err := q.RecurringList(ctx, nil)
	if err != nil {
		return out, err
	}
	waiting, err := q.RecurringDraftsToReview(ctx)
	if err != nil {
		return out, err
	}
	totals := map[string]decimal.Decimal{}
	for _, row := range rows {
		sched, err := s.Get(ctx, row.ID)
		if err != nil {
			return out, err
		}
		cur, err := money.Lookup(sched.Currency)
		if err != nil {
			return out, err
		}
		item := ExpectedItem{ScheduleID: sched.ID, Name: sched.Name, ClientName: sched.ClientName, Currency: sched.Currency}
		sum := decimal.Zero
		add := func(date time.Time, amount decimal.Decimal) {
			d := date.Format(dateLayout)
			if item.FirstDate == "" || d < item.FirstDate {
				item.FirstDate = d
			}
			item.LastDate = max(item.LastDate, d)
			item.Invoices++
			sum = sum.Add(amount)
		}
		for _, w := range waiting {
			// A draft's currency is its schedule's unless the schedule changed since.
			if w.ScheduleID == row.ID && w.Currency == sched.Currency {
				add(w.RunDate, w.Total)
			}
		}
		billing := row.Status == StatusActive && sched.NextRunDate != nil
		if billing && row.ProjectID != nil {
			p, err := q.ProjectGet(ctx, *row.ProjectID)
			if err != nil {
				return out, err
			}
			billing = p.Status == "active"
		}
		if billing && row.BillTime {
			out.Hourly = append(out.Hourly, sched.Name)
		}
		if billing && !row.BillTime {
			each, err := decimal.NewFromString(sched.Total)
			if err != nil {
				return out, err
			}
			r := ruleOf(dbq.RecurringSchedule{
				Frequency: row.Frequency, RepeatEvery: row.RepeatEvery, DayOfMonth: row.DayOfMonth,
				LastDayOfMonth: row.LastDayOfMonth, StartDate: row.StartDate,
			})
			var projectEnd *time.Time
			if sched.ProjectEndDate != nil {
				end, err := time.Parse(dateLayout, *sched.ProjectEndDate)
				if err != nil {
					return out, err
				}
				projectEnd = &end
			}
			runs := row.RunsCreated
			for d := *row.NextRunDate; !d.After(to); d = r.After(d) {
				if limitsReached(d, row.EndDate, row.MaxRuns, runs) || projectOver(r, false, projectEnd, d) {
					break
				}
				add(d, each)
				runs++
			}
		}
		if item.Invoices == 0 {
			continue
		}
		item.Amount = sum.StringFixed(cur.MinorUnits)
		totals[cur.Code] = totals[cur.Code].Add(sum)
		out.Items = append(out.Items, item)
	}
	for code, sum := range totals {
		cur, err := money.Lookup(code)
		if err != nil {
			return out, err
		}
		out.Totals = append(out.Totals, ExpectedAmount{Currency: code, Amount: sum.StringFixed(cur.MinorUnits)})
	}
	slices.SortFunc(out.Totals, func(a, b ExpectedAmount) int { return cmp.Compare(a.Currency, b.Currency) })
	return out, nil
}
