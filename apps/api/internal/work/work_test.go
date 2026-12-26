package work

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/document"
)

func TestPrepareAttachmentChecksContent(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	jpg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")
	pdf := []byte("%PDF-1.7\n%%EOF\n")
	ok := []struct {
		name, ct, filename string
		data               []byte
	}{
		{"receipt.pdf", "application/pdf", "receipt.pdf", pdf},
		{"photo.jpeg", "image/jpeg", "photo.jpg", jpg},
		{"scan", "image/png", "scan.png", png},
		{`..\..\etc/passwd.pdf`, "image/png", "passwd.png", png},
		{`"quoted";.png`, "image/png", "quoted.png", png},
	}
	for _, c := range ok {
		a, err := PrepareAttachment(c.name, c.data)
		if err != nil || a.ContentType != c.ct || a.Filename != c.filename {
			t.Errorf("%s: got %+v, %v", c.name, a, err)
		}
	}
	bad := map[string][]byte{
		"svg":     []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		"html":    []byte("<html><script>alert(1)</script></html>"),
		"empty":   {},
		"gif":     []byte("GIF89a"),
		"too big": append(append([]byte{}, pdf...), make([]byte, MaxAttachmentBytes)...),
	}
	for name, data := range bad {
		if _, err := PrepareAttachment(name, data); !errors.Is(err, ErrAttachment) {
			t.Errorf("%s: want ErrAttachment, got %v", name, err)
		}
	}
}

func TestParseQuantity(t *testing.T) {
	cases := map[string]string{"1.5": "1.5", "1:30": "1.5", "0:45": "0.75", "2:20": "2.3333", "8": "8"}
	for in, want := range cases {
		var fe fieldErrors
		got, ok := parseQuantity(&fe, "q", in)
		if !ok || got.String() != want {
			t.Errorf("%s: got %s (%v)", in, got, fe)
		}
	}
	for _, in := range []string{"0", "0:00", "1:60", "1:5", "-1", "abc", ""} {
		var fe fieldErrors
		if _, ok := parseQuantity(&fe, "q", in); ok || len(fe) == 0 {
			t.Errorf("%q should be refused", in)
		}
	}
}

func TestContractState(t *testing.T) {
	today := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	d := func(days int) *time.Time { t := today.AddDate(0, 0, days); return &t }
	now := time.Now()
	cases := []struct {
		c    dbq.Contract
		want string
	}{
		{dbq.Contract{}, "active"},
		{dbq.Contract{EndDate: d(ExpiringSoonDays)}, "expiring"},
		{dbq.Contract{EndDate: d(0)}, "expiring"},
		{dbq.Contract{EndDate: d(ExpiringSoonDays + 1)}, "active"},
		{dbq.Contract{EndDate: d(-1)}, "ended"},
		{dbq.Contract{StartDate: d(5), EndDate: d(100)}, "upcoming"},
		{dbq.Contract{ArchivedAt: &now}, "archived"},
	}
	for i, c := range cases {
		if got, _ := contractState(c.c, today); got != c.want {
			t.Errorf("case %d: got %s, want %s", i, got, c.want)
		}
	}
}

func TestWorkLinesGroupByProjectUnitAndRate(t *testing.T) {
	p1, p2 := uuid.New(), uuid.New()
	day := func(n int) time.Time { return time.Date(2027, 1, n, 0, 0, 0, 0, time.UTC) }
	dec := decimal.RequireFromString
	logs := []billLog{
		{projectID: p1, projectName: "Site", date: day(3), quantity: dec("2"), unit: "hrs", rate: dec("50")},
		{projectID: p1, projectName: "Site", date: day(5), quantity: dec("1.25"), unit: "hrs", rate: dec("50")},
		{projectID: p1, projectName: "Site", date: day(4), quantity: dec("1"), unit: "days", rate: dec("400")},
		{projectID: p2, projectName: "App", date: day(6), quantity: dec("3"), unit: "hrs", rate: dec("50"), desc: "Push notifications"},
	}
	lines := workLines(logs, "project")
	if len(lines) != 3 {
		t.Fatalf("lines: %+v", lines)
	}
	if lines[0].Description != "Site" || lines[0].Quantity != "3.25" || lines[0].Details != "2 entries, 3 Jan 2027 – 5 Jan 2027" {
		t.Errorf("line 0: %+v", lines[0])
	}
	if lines[1].Unit != "days" || lines[1].UnitPrice != "400" || lines[1].Details != "1 entry, 4 Jan 2027" {
		t.Errorf("line 1: %+v", lines[1])
	}
	entry := workLines(logs, "entry")
	if len(entry) != 4 || entry[3].Description != "Push notifications" || entry[3].Details != "App · 6 Jan 2027" || entry[0].Description != "Site" {
		t.Errorf("per entry: %+v", entry)
	}
}

func TestEstimateDocumentReadsAsAnEstimate(t *testing.T) {
	issue := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	e := dbq.Estimate{
		ID: uuid.New(), Number: "EST-2027-004", Title: "Estimate", Currency: "USD", Status: "sent",
		IssueDate: issue, ValidUntil: issue.AddDate(0, 0, 30), TaxBase: "after_discount",
		Subtotal: decimal.RequireFromString("1000"), Total: decimal.RequireFromString("1170"),
	}
	lines := []dbq.EstimateLineItem{{Description: "Design", Quantity: decimal.RequireFromString("10"), UnitPrice: decimal.RequireFromString("100"), Amount: decimal.RequireFromString("1000")}}
	taxes := []dbq.EstimateTax{{Name: "GST", Rate: decimal.RequireFromString("17"), Amount: decimal.RequireFromString("170")}}
	biz := document.BusinessSnapshot{Name: "Example Studio", PaymentDetails: []document.KeyValue{{Label: "Bank", Value: "Example Bank"}}}
	doc, err := buildEstimateDocument(e, lines, taxes, nil, biz, document.ClientSnapshot{Name: "Northwind Labs"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Document.Kind != "estimate" || doc.Document.Number != "EST-2027-004" || doc.Labels.BilledTo != "Prepared for" {
		t.Errorf("header: %+v %+v", doc.Document, doc.Labels)
	}
	var labels []string
	for _, m := range doc.Meta {
		labels = append(labels, m.Label)
	}
	if got := strings.Join(labels, ","); got != "Date,Valid until,Currency" {
		t.Errorf("meta labels: %s", got)
	}
	if doc.Totals.Total.Label != "Estimate total" || doc.Totals.Total.Value != "$1,170.00" || doc.AmountDue.Label != "Estimate total" {
		t.Errorf("totals: %+v / %+v", doc.Totals.Total, doc.AmountDue)
	}
	if doc.AmountDue.Note != "Valid until 3 Mar 2027" {
		t.Errorf("note: %q", doc.AmountDue.Note)
	}
	if doc.Payment != nil {
		t.Error("estimates shouldn't print payment details")
	}
	for _, s := range []string{doc.Labels.BilledTo, doc.Totals.Total.Label, doc.AmountDue.Label, doc.AmountDue.Note} {
		if strings.Contains(strings.ToLower(s), "due") || strings.Contains(strings.ToLower(s), "invoice") {
			t.Errorf("invoice wording on an estimate: %q", s)
		}
	}
}
