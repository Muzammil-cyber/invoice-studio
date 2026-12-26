package finance

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

func ip(i int) *int { return &i }

func TestParseStatementAmount(t *testing.T) {
	for _, c := range []struct {
		in    string
		comma bool
		want  string
		empty bool
		ok    bool
	}{
		{"1,234.50", false, "1234.5", false, true},
		{"-25.00", false, "-25", false, true},
		{"25.00-", false, "-25", false, true},
		{"(12.34)", false, "-12.34", false, true},
		{"$ 1,000.00", false, "1000", false, true},
		{"USD 99.99", false, "99.99", false, true},
		{"12.50 DR", false, "-12.5", false, true},
		{"12.50 CR", false, "12.5", false, true},
		{"1.234,56", true, "1234.56", false, true},
		{"-1 234,56 €", true, "-1234.56", false, true},
		{"1'234.50", false, "1234.5", false, true},
		{"+5", false, "5", false, true},
		{"", false, "0", true, true},
		{"abc", false, "", false, false},
		{"1.2.3", false, "", false, false},
		{"--5", false, "", false, false},
		{"=1+2", false, "", false, false},
	} {
		got, empty, ok := parseStatementAmount(c.in, c.comma)
		if ok != c.ok || empty != c.empty || (ok && !empty && got.String() != c.want) {
			t.Errorf("parseStatementAmount(%q, %v) = %s, %v, %v; want %s, %v, %v", c.in, c.comma, got, empty, ok, c.want, c.empty, c.ok)
		}
	}
}

func TestParseStatementDate(t *testing.T) {
	for _, c := range []struct{ format, in, want string }{
		{"YYYY-MM-DD", "2027-01-31", "2027-01-31"},
		{"YYYY-MM-DD", "2027-01-31T10:22:00Z", "2027-01-31"},
		{"DD/MM/YYYY", "05/02/2027", "2027-02-05"},
		{"DD/MM/YYYY", "5/2/2027", "2027-02-05"},
		{"MM/DD/YYYY", "02/05/2027", "2027-02-05"},
		{"DD.MM.YYYY", "31.01.2027 14:05", "2027-01-31"},
		{"D MMM YYYY", "3 FEB 2027", "2027-02-03"},
		{"D-MMM-YYYY", "03-Feb-2027", "2027-02-03"},
		{"MMM D YYYY", "Feb 3, 2027", "2027-02-03"},
		{"DD/MM/YYYY", "31/13/2027", ""},
		{"DD/MM/YYYY", "Opening balance", ""},
	} {
		f, _ := findDateFormat(c.format)
		d, ok := parseStatementDate(f, c.in)
		got := ""
		if ok {
			got = d.Format(time.DateOnly)
		}
		if got != c.want {
			t.Errorf("parseStatementDate(%s, %q) = %q, want %q", c.format, c.in, got, c.want)
		}
	}
}

func TestSuggestMappingAndFormats(t *testing.T) {
	m := suggestMapping([]string{"Transaction Date", "Details", "Paid out", "Paid in", "Balance", "Ref"})
	if m.Date == nil || *m.Date != 0 || *m.Description != 1 || *m.Debit != 2 || *m.Credit != 3 || *m.Balance != 4 || *m.Reference != 5 || m.Amount != nil {
		t.Fatalf("mapping %+v", m)
	}
	m = suggestMapping([]string{"Date", "Description", "Amount", "Currency"})
	if *m.Date != 0 || *m.Description != 1 || *m.Amount != 2 || m.Debit != nil || m.Balance != nil {
		t.Fatalf("mapping %+v", m)
	}
	if errs := validateMapping(m, 4); len(errs) != 0 {
		t.Fatalf("valid mapping: %+v", errs)
	}
	errs := validateMapping(BankImportMapping{Date: ip(0), Amount: ip(0), Debit: ip(7)}, 3)
	var got []string
	for _, e := range errs {
		got = append(got, e.Field)
	}
	if fmt.Sprint(got) != "[amount debit description amount]" {
		t.Fatalf("errors %v", got)
	}

	tab := &statementTable{Headers: []string{"Date", "Text", "Amount"}, Rows: [][]string{
		{"31.01.2027", "Rent", "-1.250,00"}, {"01.02.2027", "Client", "3.000,50"},
	}}
	m = resolveFormats(tab, BankImportMapping{Date: ip(0), Description: ip(1), Amount: ip(2)})
	if m.DateFormat != "DD.MM.YYYY" || m.DecimalSeparator != "comma" {
		t.Fatalf("formats %+v", m)
	}
	// 05/02 reads either way; 13/02 settles it.
	tab = &statementTable{Headers: []string{"Date", "Text", "Amount"}, Rows: [][]string{{"05/02/2027", "a", "1.00"}, {"13/02/2027", "b", "2.00"}}}
	if m := resolveFormats(tab, BankImportMapping{Date: ip(0), Description: ip(1), Amount: ip(2)}); m.DateFormat != "DD/MM/YYYY" || m.DecimalSeparator != "dot" {
		t.Fatalf("formats %+v", m)
	}
}

func TestParseStatementCSV(t *testing.T) {
	tab, err := parseStatementCSV([]byte("\ufeffDate;Description;Amount\n2027-01-02;\"Coffee; large\";-3,50\n\n2027-01-03;Client;100\n"))
	if err != nil || tab.Delimiter != ';' || len(tab.Rows) != 2 || tab.Rows[0][1] != "Coffee; large" {
		t.Fatalf("parse: %+v %v", tab, err)
	}
	for _, c := range []struct{ data, msg string }{
		{"", "empty"},
		{"Date,Amount\n", "no transactions"},
		{"just one column\nx\n", "only one column"},
		{"Date,Amount\n\xff\xfe,1\n", "UTF-8"},
		{strings.Repeat("x", MaxStatementBytes+1), "larger than 5 MB"},
		{"Date,Amount\n" + strings.Repeat("2027-01-01,1\n", MaxStatementRows+1), "more than 20000 rows"},
	} {
		if _, err := parseStatementCSV([]byte(c.data)); err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("want %q, got %v", c.msg, err)
		}
	}
}

func TestMapRowsAndDuplicates(t *testing.T) {
	usd, _ := money.Lookup("USD")
	tab := &statementTable{Headers: []string{"Date", "Description", "Out", "In", "Balance"}, Rows: [][]string{
		{"2027-01-05", "Coffee", "3.50", "", "96.50"},
		{"2027-01-05", "Coffee", "3.50", "", "93.00"},
		{"2027-01-06", "Client  payment!", "", "1,000.00", "1093.00"},
		{"2026-12-01", "Too early", "1.00", "", ""},
		{"not a date", "x", "1", "", ""},
		{"2027-01-07", "Nothing", "", "", ""},
		{"2027-01-07", "Zero", "0.00", "", ""},
		{"2027-01-07", "Cents", "1.005", "", ""},
	}}
	m := BankImportMapping{Date: ip(0), Description: ip(1), Debit: ip(2), Credit: ip(3), Balance: ip(4), DateFormat: "YYYY-MM-DD", DecimalSeparator: "dot"}
	rows := mapRows(tab, m, usd, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	var got []string
	for _, r := range rows {
		got = append(got, r.Status+":"+r.Amount)
	}
	if fmt.Sprint(got) != "[ok:-3.50 ok:-3.50 ok:1000.00 invalid:-1.00 invalid:-1.00 invalid: invalid: invalid:]" {
		t.Fatalf("rows %v", got)
	}
	if rows[0].Balance != "96.50" || rows[0].Kind != "withdrawal" || rows[2].Kind != "deposit" {
		t.Fatalf("row 0 %+v", rows[0])
	}
	if !strings.Contains(strings.Join(rows[3].Problems, " "), "before the account opens") {
		t.Fatalf("problems %v", rows[3].Problems)
	}

	// One coffee is already on the account: only one of the two rows is a duplicate.
	// The client payment matches by description, ignoring case and punctuation.
	tx := func(on, amount, desc string) dbq.BankImportExistingRow {
		d, _ := time.Parse(time.DateOnly, on)
		return dbq.BankImportExistingRow{ID: uuid.New(), OccurredOn: d, Amount: decimal.RequireFromString(amount), Description: desc}
	}
	markDuplicates(rows, []dbq.BankImportExistingRow{tx("2027-01-05", "-3.50", "COFFEE"), tx("2027-01-06", "1000", "client payment")}, usd)
	got = got[:0]
	for _, r := range rows[:3] {
		got = append(got, r.Status)
	}
	if fmt.Sprint(got) != "[duplicate ok duplicate]" {
		t.Fatalf("duplicates %v", got)
	}
}

func TestSafeCSVCell(t *testing.T) {
	for in, want := range map[string]string{
		"=HYPERLINK(\"x\")": "'=HYPERLINK(\"x\")",
		"+1+2":              "'+1+2",
		"-2+3":              "'-2+3",
		"@SUM(A1)":          "'@SUM(A1)",
		"\tcmd":             "'\tcmd",
		"-25.00":            "-25.00",
		"1250.5":            "1250.5",
		"Coffee":            "Coffee",
		"":                  "",
	} {
		if got := SafeCSVCell(in); got != want {
			t.Errorf("SafeCSVCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAgingBucket(t *testing.T) {
	asOf := time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC)
	d := func(days int) *time.Time { t := asOf.AddDate(0, 0, -days); return &t }
	var got []string
	for _, due := range []*time.Time{nil, d(-3), d(0), d(1), d(30), d(31), d(60), d(61), d(90), d(91)} {
		got = append(got, agingBucket(asOf, due))
	}
	if fmt.Sprint(got) != "[current current current 1-30 1-30 31-60 31-60 61-90 61-90 90+]" {
		t.Fatalf("buckets %v", got)
	}
}
