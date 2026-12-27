package recurring

import (
	"fmt"
	"strings"
	"time"

	"invoice-studio/api/internal/locale"
)

// Frequencies a schedule can run at.
const (
	Daily     = "daily"
	Weekly    = "weekly"
	Monthly   = "monthly"
	Quarterly = "quarterly"
	Yearly    = "yearly"
)

// Rule says when a schedule runs. Dates are calendar dates at UTC midnight.
//
//   - Daily runs every Interval days and weekly every Interval weeks, counting
//     from the start date (so weekly keeps its weekday).
//   - Monthly runs every Interval months, quarterly every 3 months and yearly
//     every Interval years, counting from the start date's month, on DayOfMonth (clamped to
//     the month's length, so 31 means the 30th in April) or on the last day
//     when LastDay is set. Without either it uses the start date's day.
type Rule struct {
	Frequency  string
	Interval   int // every N days, weeks, months or years; 0 means 1. Quarterly ignores it
	DayOfMonth int // 1–31; 0 means the start date's day
	LastDay    bool
	Start      time.Time
}

func (r Rule) every() int { return max(r.Interval, 1) }

// stepDays is the length of a day or week based step, or 0 for month based rules.
func (r Rule) stepDays() int {
	switch r.Frequency {
	case Daily:
		return r.every()
	case Weekly:
		return 7 * r.every()
	}
	return 0
}

func (r Rule) months() int {
	switch r.Frequency {
	case Quarterly:
		return 3
	case Yearly:
		return 12 * r.every()
	default:
		return r.every()
	}
}

func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// inMonth is the run date in the month that is k steps from the start month.
func (r Rule) inMonth(k int) time.Time {
	first := time.Date(r.Start.Year(), r.Start.Month()+time.Month(k*r.months()), 1, 0, 0, 0, 0, time.UTC)
	n := daysIn(first.Year(), first.Month())
	day := r.DayOfMonth
	if day == 0 {
		day = r.Start.Day()
	}
	if r.LastDay || day > n {
		day = n
	}
	return first.AddDate(0, 0, day-1)
}

// FirstOnOrAfter is the first run date that is not before d (and not before
// the start date).
func (r Rule) FirstOnOrAfter(d time.Time) time.Time {
	d = dateOnly(d)
	if d.Before(r.Start) {
		d = r.Start
	}
	if step := r.stepDays(); step > 0 {
		days := int(d.Sub(r.Start).Hours() / 24)
		return r.Start.AddDate(0, 0, (days+step-1)/step*step)
	}
	// Months between the start month and d's month, in steps of the frequency.
	diff := (d.Year()-r.Start.Year())*12 + int(d.Month()) - int(r.Start.Month())
	k := diff / r.months()
	if k < 0 {
		k = 0
	}
	for {
		if t := r.inMonth(k); !t.Before(d) {
			return t
		}
		k++
	}
}

// After is the run date that follows run date t.
func (r Rule) After(t time.Time) time.Time { return r.FirstOnOrAfter(dateOnly(t).AddDate(0, 0, 1)) }

// Period is the stretch of time a run on date t invoices: for day and week
// based schedules the days from t up to the next run, otherwise the calendar
// months or years from the one that contains t (the quarter for quarterly).
// Its start is the key that makes each period's draft unique.
func (r Rule) Period(t time.Time) (start, end time.Time) {
	t = dateOnly(t)
	if step := r.stepDays(); step > 0 {
		return t, t.AddDate(0, 0, step-1)
	}
	switch r.Frequency {
	case Quarterly:
		q := (int(t.Month()) - 1) / 3
		start = time.Date(t.Year(), time.Month(q*3+1), 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(0, 3, -1)
	case Yearly:
		start = time.Date(t.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(r.every(), 0, -1)
	default:
		start = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(0, r.every(), -1)
	}
}

// Describe says when the schedule runs, in English, e.g. "Monthly on the last day".
func (r Rule) Describe() string {
	day := func() string {
		if r.LastDay {
			return "on the last day"
		}
		d := r.DayOfMonth
		if d == 0 {
			d = r.Start.Day()
		}
		return "on day " + fmt.Sprint(d)
	}
	switch r.Frequency {
	case Daily:
		return r.Cadence()
	case Weekly:
		return r.Cadence() + " on " + r.Start.Weekday().String()
	case Yearly:
		return r.Cadence() + " on " + r.inMonth(0).Format("January") + " " + strings.TrimPrefix(day(), "on ")
	default:
		return r.Cadence() + " " + day()
	}
}

// Cadence is how often the schedule repeats, e.g. "Monthly" or "Every 4 weeks".
func (r Rule) Cadence() string {
	if r.Frequency == Quarterly {
		return "Every 3 months"
	}
	unit, single := "month", "Monthly"
	switch r.Frequency {
	case Daily:
		unit, single = "day", "Daily"
	case Weekly:
		unit, single = "week", "Weekly"
	case Yearly:
		unit, single = "year", "Yearly"
	}
	if r.every() == 1 {
		return single
	}
	return fmt.Sprintf("Every %d %ss", r.every(), unit)
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Placeholders lists what can be written in line descriptions (and the title,
// reference and notes) to be filled in for each period.
var Placeholders = []string{"{month}", "{year}", "{quarter}", "{period_start}", "{period_end}", "{date}"}

// Render fills in placeholders for one run, in the business profile's locale:
//
//	{month}         the period's month name, e.g. "March" (or "März" in de)
//	{year}          the period's year, e.g. 2027
//	{quarter}       the period's quarter, e.g. Q1
//	{period_start}  the first day of the period, e.g. "1 March 2027"
//	{period_end}    the last day of the period, e.g. "31 March 2027"
//	{date}          the run date (the draft's issue date)
//
// Anything else in braces is left as it is.
func Render(text, loc string, run, periodStart, periodEnd time.Time) string {
	if !strings.Contains(text, "{") {
		return text
	}
	return strings.NewReplacer(
		"{month}", locale.Month(loc, periodStart),
		"{year}", fmt.Sprint(periodStart.Year()),
		"{quarter}", fmt.Sprintf("Q%d", (int(periodStart.Month())-1)/3+1),
		"{period_start}", locale.Date(loc, periodStart),
		"{period_end}", locale.Date(loc, periodEnd),
		"{date}", locale.Date(loc, run),
	).Replace(text)
}
