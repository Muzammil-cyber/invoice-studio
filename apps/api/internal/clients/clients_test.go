package clients

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
)

func ptr[T any](v T) *T { return &v }

func fieldsOf(errs []ClientFieldError) []string {
	out := make([]string, len(errs))
	for i, e := range errs {
		out[i] = e.Field
	}
	return out
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name string
		in   ClientFields
		want []string
	}{
		{"valid minimal", ClientFields{Name: "Acme"}, nil},
		{"valid full", ClientFields{Name: "Acme", Email: "billing@acme.example", Country: "de", DefaultCurrency: "eur", PaymentTerms: ptr(30)}, nil},
		{"name required", ClientFields{Name: "   "}, []string{"name"}},
		{"bad email", ClientFields{Name: "A", Email: "not-an-email"}, []string{"email"}},
		{"email with display name", ClientFields{Name: "A", Email: "Bob <bob@x.com>"}, []string{"email"}},
		{"email without dot", ClientFields{Name: "A", Email: "bob@localhost"}, []string{"email"}},
		{"bad country", ClientFields{Name: "A", Country: "XX"}, []string{"country"}},
		{"bad currency", ClientFields{Name: "A", DefaultCurrency: "ABC"}, []string{"defaultCurrency"}},
		{"terms too high", ClientFields{Name: "A", PaymentTerms: ptr(366)}, []string{"paymentTerms"}},
		{"terms negative", ClientFields{Name: "A", PaymentTerms: ptr(-1)}, []string{"paymentTerms"}},
		{"terms zero ok", ClientFields{Name: "A", PaymentTerms: ptr(0)}, nil},
		{"name too long", ClientFields{Name: strings.Repeat("é", MaxName+1)}, []string{"name"}},
		{"notes too long", ClientFields{Name: "A", Notes: strings.Repeat("x", MaxNotes+1)}, []string{"notes"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := fieldsOf(Validate(c.in.Normalize()))
			if strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestNormalize(t *testing.T) {
	in := ClientFields{Name: "  Acme ", Country: " de", DefaultCurrency: "usd ", Address: "1 Road\r\nBerlin\r\n"}.Normalize()
	if in.Name != "Acme" || in.Country != "DE" || in.DefaultCurrency != "USD" || in.Address != "1 Road\nBerlin" {
		t.Fatalf("normalize: %+v", in)
	}
}

func TestSnapshotLeavesOutNotes(t *testing.T) {
	c := dbq.Client{ID: uuid.New(), Name: "Acme", Country: ptr("DE"), Notes: "secret", TaxIDLabel: "VAT", TaxID: "DE123"}
	s := Snapshot(c)
	if s.ClientID != c.ID || s.Name != "Acme" || s.Country != "DE" || s.TaxID != "DE123" {
		t.Fatalf("snapshot: %+v", s)
	}
	if s.Party().TaxID != "VAT DE123" {
		t.Fatalf("party: %+v", s.Party())
	}
}

func TestNewBalance(t *testing.T) {
	cases := []struct{ cur, in, want string }{
		{"USD", "950.0000", "950.00"},
		{"JPY", "1200.0000", "1200"},
		{"KWD", "1.2345", "1.235"},
		{"usd", "0.005", "0.01"},
	}
	for _, c := range cases {
		got := NewBalance(c.cur, decimal.RequireFromString(c.in))
		if got.Amount != c.want || got.Currency != strings.ToUpper(c.cur) {
			t.Errorf("%s %s: got %+v, want %s", c.cur, c.in, got, c.want)
		}
	}
}

func TestParseCountry(t *testing.T) {
	cases := map[string]string{
		"DE": "DE", "de": "DE", "Germany": "DE", "germany ": "DE", "United States": "US", "USA": "US",
		"United States of America": "US", "UK": "GB", "United Kingdom": "GB", "UAE": "AE", "Turkey": "TR",
		"Türkiye": "TR", "": "",
	}
	for in, want := range cases {
		got, ok := ParseCountry(in)
		if !ok || got != want {
			t.Errorf("%q: got %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"Narnia", "XX", "Georgia Republic"} {
		if _, ok := ParseCountry(bad); ok {
			t.Errorf("%q should not match", bad)
		}
	}
}

func mustParse(t *testing.T, s string) *Table {
	t.Helper()
	tb, err := ParseCSV([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

func TestParseCSV(t *testing.T) {
	t.Run("comma with BOM", func(t *testing.T) {
		tb := mustParse(t, "\ufeffName,Email\nAcme,a@acme.example\n")
		if tb.Delimiter != ',' || tb.Headers[0] != "Name" || len(tb.Rows) != 1 || tb.Rows[0][1] != "a@acme.example" {
			t.Fatalf("%+v", tb)
		}
	})
	t.Run("semicolon", func(t *testing.T) {
		tb := mustParse(t, "Firma;E-Mail;Land\nMüller GmbH;info@mueller.example;Deutschland\nDupont, SA;contact@dupont.example;France\n")
		if tb.Delimiter != ';' || len(tb.Headers) != 3 || tb.Rows[1][0] != "Dupont, SA" {
			t.Fatalf("%+v", tb)
		}
	})
	t.Run("tab", func(t *testing.T) {
		tb := mustParse(t, "Name\tCountry\nAcme\tUS\n")
		if tb.Delimiter != '\t' || tb.Rows[0][1] != "US" {
			t.Fatalf("%+v", tb)
		}
	})
	t.Run("quoted newlines and quotes", func(t *testing.T) {
		tb := mustParse(t, "Name,Address,Notes\r\n\"Acme, Inc.\",\"1 Main St\nSpringfield\",\"Says \"\"hi\"\"\"\r\nBeta,,\r\n")
		if len(tb.Rows) != 2 || tb.Rows[0][0] != "Acme, Inc." || tb.Rows[0][1] != "1 Main St\nSpringfield" || tb.Rows[0][2] != `Says "hi"` {
			t.Fatalf("%q", tb.Rows)
		}
	})
	t.Run("ragged and blank rows", func(t *testing.T) {
		tb := mustParse(t, "Name,Email,\nAcme\n\n,,\nBeta,b@x.example,extra,more\n")
		if len(tb.Rows) != 2 || len(tb.Rows[0]) != 3 || tb.Rows[0][1] != "" || tb.Headers[2] != "Column 3" {
			t.Fatalf("%q %q", tb.Headers, tb.Rows)
		}
	})
	t.Run("formulas stay text", func(t *testing.T) {
		tb := mustParse(t, "Name\n=HYPERLINK(\"http://x\")\n")
		if tb.Rows[0][0] != `=HYPERLINK("http://x")` {
			t.Fatalf("%q", tb.Rows)
		}
	})

	bad := map[string]string{
		"empty":       "",
		"only spaces": "  \n ",
		"header only": "Name,Email\n",
		"not utf8":    "Name\n\xff\xfe bad\n",
		"utf16":       "\xff\xfeN\x00a\x00",
	}
	for name, in := range bad {
		t.Run(name, func(t *testing.T) {
			_, err := ParseCSV([]byte(in))
			var ie *ImportError
			if !errors.As(err, &ie) {
				t.Fatalf("want ImportError, got %v", err)
			}
		})
	}
	t.Run("too many rows", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("Name\n")
		for range MaxImportRows + 1 {
			b.WriteString("x\n")
		}
		if _, err := ParseCSV([]byte(b.String())); err == nil || !strings.Contains(err.Error(), "5000") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("too large", func(t *testing.T) {
		if _, err := ParseCSV(make([]byte, MaxImportBytes+1)); err == nil {
			t.Fatal("want error")
		}
	})
}

func TestSuggestMapping(t *testing.T) {
	m := SuggestMapping([]string{"Company", "Contact", "E-mail", "Country", "VAT", "Phone number", "Currency", "Terms", "Notes", "Street address"})
	want := map[string]*int{
		"name": m.Name, "contactName": m.ContactName, "email": m.Email, "country": m.Country, "taxId": m.TaxID,
		"phone": m.Phone, "defaultCurrency": m.DefaultCurrency, "paymentTerms": m.PaymentTerms, "notes": m.Notes, "address": m.Address,
	}
	order := []string{"name", "contactName", "email", "country", "taxId", "phone", "defaultCurrency", "paymentTerms", "notes", "address"}
	for i, f := range order {
		if want[f] == nil || *want[f] != i {
			t.Errorf("%s: got %v, want %d", f, want[f], i)
		}
	}
	if m.TaxIDLabel != nil {
		t.Errorf("tax label should be unmapped")
	}

	m = SuggestMapping([]string{"Client name", "Client email", "Billing Country Code"})
	if m.Name == nil || *m.Name != 0 || m.Email == nil || *m.Email != 1 || m.Country == nil || *m.Country != 2 {
		t.Fatalf("%+v", m)
	}

	// "Name" alongside "Company": the company is the client, the person is unmapped.
	m = SuggestMapping([]string{"Name", "Company"})
	if m.Name == nil || *m.Name != 1 {
		t.Fatalf("%+v", m)
	}

	if m := SuggestMapping([]string{"foo", "bar"}); m.Name != nil {
		t.Fatalf("unexpected mapping %+v", m)
	}
}

func TestValidateMapping(t *testing.T) {
	if errs := ValidateMapping(ClientImportMapping{}, 2); len(errs) != 1 || errs[0].Field != "name" {
		t.Fatalf("%+v", errs)
	}
	if errs := ValidateMapping(ClientImportMapping{Name: ptr(0), Email: ptr(5)}, 2); len(errs) != 1 || errs[0].Field != "email" {
		t.Fatalf("%+v", errs)
	}
	if errs := ValidateMapping(ClientImportMapping{Name: ptr(1)}, 2); len(errs) != 0 {
		t.Fatalf("%+v", errs)
	}
}

func TestMapRows(t *testing.T) {
	tb := mustParse(t, strings.Join([]string{
		"Company;E-mail;Country;VAT;Terms;Currency",
		"Acme;billing@acme.example;Germany;DE123;Net 30;eur",
		";nobody@x.example;;;;",                      // no name
		"Beta;bad-email;Narnia;;soon;XYZ",            // several problems
		"ACME;Billing@Acme.example;DE;;;",            // duplicate of row 2
		"Existing Co;hello@existing.example;us;;14;", // duplicate of a client in the database
		"Gamma;;United Kingdom;GB1;15 days;GBP",
	}, "\n"))
	m := SuggestMapping(tb.Headers)
	existing := map[string]bool{Key("existing co", "HELLO@existing.example"): true}
	rows := MapRows(tb, m, existing)
	if len(rows) != 6 {
		t.Fatalf("rows: %d", len(rows))
	}
	statuses := make([]string, len(rows))
	for i, r := range rows {
		statuses[i] = r.Status
	}
	if got := strings.Join(statuses, ","); got != "ok,invalid,invalid,duplicate,duplicate,ok" {
		t.Fatalf("statuses: %s", got)
	}
	acme := rows[0]
	if acme.Row != 2 || acme.Client.Country != "DE" || acme.Client.DefaultCurrency != "EUR" ||
		acme.Client.PaymentTerms == nil || *acme.Client.PaymentTerms != 30 || acme.Client.TaxIDLabel != "VAT" {
		t.Fatalf("acme: %+v", acme.Client)
	}
	if got := strings.Join(fieldsOf(rows[2].Errors), ","); got != "country,paymentTerms,email,defaultCurrency" {
		t.Fatalf("beta errors: %s", got)
	}
	if !strings.Contains(rows[3].Errors[0].Message, "row 2") {
		t.Fatalf("dup message: %+v", rows[3].Errors)
	}
	if rows[5].Client.Country != "GB" || *rows[5].Client.PaymentTerms != 15 {
		t.Fatalf("gamma: %+v", rows[5].Client)
	}
	s := Summarize(rows)
	if s != (ClientImportSummary{Total: 6, Valid: 2, Invalid: 2, Duplicates: 2}) {
		t.Fatalf("summary: %+v", s)
	}
}
