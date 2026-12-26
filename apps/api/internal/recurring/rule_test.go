package recurring

import (
	"strings"
	"testing"
	"time"
)

func d(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func runs(r Rule, from string, n int) string {
	out := []string{}
	t := r.FirstOnOrAfter(d(from))
	for range n {
		out = append(out, t.Format("2006-01-02"))
		t = r.After(t)
	}
	return strings.Join(out, " ")
}

func TestRuleOccurrences(t *testing.T) {
	cases := []struct {
		name string
		rule Rule
		from string
		want string
	}{
		{"monthly day 31 clamps", Rule{Frequency: Monthly, DayOfMonth: 31, Start: d("2027-01-15")}, "2027-01-15",
			"2027-01-31 2027-02-28 2027-03-31 2027-04-30"},
		{"monthly last day, leap year", Rule{Frequency: Monthly, LastDay: true, Start: d("2028-01-01")}, "2028-01-01",
			"2028-01-31 2028-02-29 2028-03-31"},
		{"monthly day 1 starts next month when past", Rule{Frequency: Monthly, DayOfMonth: 1, Start: d("2027-01-02")}, "2027-01-02",
			"2027-02-01 2027-03-01 2027-04-01"},
		{"monthly default day is the start's", Rule{Frequency: Monthly, Start: d("2027-01-15")}, "2027-01-15",
			"2027-01-15 2027-02-15 2027-03-15"},
		{"weekly on the start's weekday", Rule{Frequency: Weekly, Start: d("2027-01-04")}, "2027-01-06",
			"2027-01-11 2027-01-18 2027-01-25"},
		{"quarterly counts from the start month", Rule{Frequency: Quarterly, DayOfMonth: 10, Start: d("2027-02-01")}, "2027-02-01",
			"2027-02-10 2027-05-10 2027-08-10 2027-11-10 2028-02-10"},
		{"quarterly from later date", Rule{Frequency: Quarterly, DayOfMonth: 10, Start: d("2027-02-01")}, "2027-06-01",
			"2027-08-10 2027-11-10"},
		{"yearly", Rule{Frequency: Yearly, LastDay: true, Start: d("2027-02-01")}, "2027-03-01",
			"2028-02-29 2029-02-28"},
		{"from before start", Rule{Frequency: Monthly, DayOfMonth: 5, Start: d("2027-06-01")}, "2020-01-01",
			"2027-06-05 2027-07-05"},
	}
	for _, c := range cases {
		if got := runs(c.rule, c.from, len(strings.Fields(c.want))); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestRulePeriod(t *testing.T) {
	cases := []struct {
		rule       Rule
		run        string
		start, end string
	}{
		{Rule{Frequency: Monthly}, "2027-02-28", "2027-02-01", "2027-02-28"},
		{Rule{Frequency: Weekly}, "2027-12-29", "2027-12-29", "2028-01-04"},
		{Rule{Frequency: Quarterly}, "2027-05-10", "2027-04-01", "2027-06-30"},
		{Rule{Frequency: Yearly}, "2027-07-01", "2027-01-01", "2027-12-31"},
	}
	for _, c := range cases {
		s, e := c.rule.Period(d(c.run))
		if s.Format("2006-01-02") != c.start || e.Format("2006-01-02") != c.end {
			t.Errorf("%s %s: got %s–%s", c.rule.Frequency, c.run, s.Format("2006-01-02"), e.Format("2006-01-02"))
		}
	}
}

func TestRenderPlaceholders(t *testing.T) {
	run, s, e := d("2027-03-01"), d("2027-03-01"), d("2027-03-31")
	got := Render("Retainer {month} {year} ({quarter}), {period_start}–{period_end}, dated {date} {unknown}", "en", run, s, e)
	want := "Retainer March 2027 (Q1), 1 March 2027–31 March 2027, dated 1 March 2027 {unknown}"
	if got != want {
		t.Fatalf("en: %q", got)
	}
	if got := Render("{month} {period_end}", "de", run, s, e); got != "März 31. März 2027" {
		t.Fatalf("de: %q", got)
	}
	if got := Render("{period_start}", "en-US", run, s, e); got != "March 1, 2027" {
		t.Fatalf("en-US: %q", got)
	}
	if got := Render("{month}", "xx", run, s, e); got != "March" {
		t.Fatalf("unknown locale falls back to English: %q", got)
	}
	if got := Render("No placeholders", "fr", run, s, e); got != "No placeholders" {
		t.Fatalf("plain: %q", got)
	}
}

func TestDescribe(t *testing.T) {
	if got := (Rule{Frequency: Monthly, LastDay: true}).Describe(); got != "Monthly on the last day" {
		t.Fatal(got)
	}
	if got := (Rule{Frequency: Weekly, Start: d("2027-01-04")}).Describe(); got != "Weekly on Monday" {
		t.Fatal(got)
	}
}
