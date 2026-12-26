package invoicing

import (
	"fmt"
	"invoice-studio/api/internal/business"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/document"
	"invoice-studio/api/internal/money"
)

func TestFormatNumber(t *testing.T) {
	cases := []struct {
		format string
		seq    int64
		want   string
		period string
	}{
		{"{prefix}-{year}-{seq:3}", 7, "INV-2027-007", "2027"},
		{"{prefix}-{year}-{seq:3}", 1234, "INV-2027-1234", "2027"},
		{"{prefix}{seq}", 42, "INV42", ""},
		{"{year}/{seq:5}", 3, "2027/00003", "2027"},
		{"{prefix}-{seq:4}-{unknown}", 9, "INV-0009-{unknown}", ""},
	}
	for _, c := range cases {
		if got := business.FormatNumber(c.format, "INV", 2027, c.seq); got != c.want {
			t.Errorf("formatNumber(%q) = %q, want %q", c.format, got, c.want)
		}
		if got := business.Period(c.format, 2027); got != c.period {
			t.Errorf("numberPeriod(%q) = %q, want %q", c.format, got, c.period)
		}
	}
}

func TestPriceString(t *testing.T) {
	for in, want := range map[string]string{"47.5": "47.50", "0.125": "0.125", "100": "100.00", "3333.5000": "3333.50"} {
		if got := priceString(decimal.RequireFromString(in), 2); got != want {
			t.Errorf("priceString(%s) = %s, want %s", in, got, want)
		}
	}
	usd, _ := money.Lookup("USD")
	if got := formatPrice(usd, decimal.RequireFromString("0.125")); got != "$0.125" {
		t.Errorf("formatPrice = %s", got)
	}
	if got := formatPrice(usd, decimal.RequireFromString("1250.5")); got != "$1,250.50" {
		t.Errorf("formatPrice = %s", got)
	}
}

func TestBuildDocument(t *testing.T) {
	d := func(s string) decimal.Decimal { return decimal.RequireFromString(s) }
	issue := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	due := issue.AddDate(0, 0, 14)
	number := "INV-2027-001"
	kind := "percent"
	inv := dbq.Invoice{
		ID: uuid.New(), Status: "issued", Number: &number, Title: "Invoice", Currency: "USD",
		IssueDate: &issue, DueDate: &due, Reference: "PO-9", TaxBase: "before_discount",
		DiscountKind: &kind, DiscountValue: invPtr(d("10")),
		Subtotal: d("1000"), DiscountTotal: d("100"), TaxTotal: d("170"), ChargeTotal: d("25"), Total: d("1095"),
		AmountPaid: d("95"), Notes: "Thanks", Footer: "Northwind Studio",
	}
	lines := []dbq.InvoiceLineItem{{Description: "Dev", Quantity: d("20.0000"), Unit: "hrs", UnitPrice: d("50.0000"), Amount: d("1000")}}
	taxes := []dbq.InvoiceTax{{Name: "GST", Rate: d("17.0000"), Amount: d("170")}}
	charges := []dbq.InvoiceCharge{{Name: "Courier", Amount: d("25")}}
	biz := document.BusinessSnapshot{Name: "Northwind Studio", PaymentDetails: []document.KeyValue{{Label: "Bank", Value: "Wise"}}}
	cli := document.ClientSnapshot{Name: "Northwind"}

	doc, err := buildDocument(inv, lines, taxes, charges, biz, cli)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Document.Number != number || doc.Items[0].Quantity != "20" || doc.Items[0].UnitPrice != "$50.00" || doc.Items[0].Amount != "$1,000.00" {
		t.Errorf("header/items: %+v %+v", doc.Document, doc.Items)
	}
	wantMeta := "[{Issued 5 Jan 2027} {Due 19 Jan 2027} {Reference PO-9} {Currency USD} {Terms Net 14}]"
	if got := fmt.Sprint(doc.Meta); got != wantMeta {
		t.Errorf("meta = %s", got)
	}
	wantRows := "[{Subtotal $1,000.00} {Discount (10%) −$100.00} {GST (17% before discount) $170.00} {Courier $25.00} {Total $1,095.00} {Paid −$95.00}]"
	if got := fmt.Sprint(doc.Totals.Rows); got != wantRows {
		t.Errorf("rows = %s", got)
	}
	if doc.Totals.Total.Label != "Balance due" || doc.Totals.Total.Value != "$1,000.00" || doc.AmountDue.Value != "$1,000.00" || doc.AmountDue.Note != "Due 19 Jan 2027" {
		t.Errorf("total/due: %+v %+v", doc.Totals.Total, doc.AmountDue)
	}
	if doc.Payment == nil || fmt.Sprint(doc.Payment.Lines) != "[{Bank Wise} {Reference INV-2027-001}]" {
		t.Errorf("payment: %+v", doc.Payment)
	}

	// A draft with no payments and no discount.
	inv.Status, inv.Number, inv.AmountPaid, inv.DiscountKind, inv.DiscountValue, inv.DiscountTotal = "draft", nil, decimal.Zero, nil, nil, decimal.Zero
	inv.TaxBase = "after_discount"
	doc, _ = buildDocument(inv, lines, taxes, nil, biz, cli)
	if doc.Document.Number != "Draft" || doc.Totals.Total.Label != "Total" || fmt.Sprint(doc.Totals.Rows) != "[{Subtotal $1,000.00} {GST (17%) $170.00}]" {
		t.Errorf("draft: %+v %+v", doc.Document, doc.Totals)
	}
	if fmt.Sprint(doc.Payment.Lines) != "[{Bank Wise}]" {
		t.Errorf("draft payment lines: %+v", doc.Payment.Lines)
	}
}

func TestPDFFilename(t *testing.T) {
	id := uuid.MustParse("1234abcd-0000-0000-0000-000000000000")
	if got := PDFFilename(dbq.Invoice{ID: id}); got != "draft-1234abcd.pdf" {
		t.Errorf("draft: %s", got)
	}
	if got := PDFFilename(dbq.Invoice{ID: id, Number: invPtr("INV/2027 #1")}); got != "INV-2027-1.pdf" {
		t.Errorf("issued: %s", got)
	}
}

func TestDisplayStatus(t *testing.T) {
	today := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	past, future := today.AddDate(0, 0, -1), today.AddDate(0, 0, 1)
	d := decimal.RequireFromString
	cases := []struct {
		status, total, paid string
		due                 time.Time
		want                string
	}{
		{"draft", "10", "0", past, "draft"},
		{"void", "10", "0", past, "void"},
		{"issued", "10", "10", past, "paid"},
		{"issued", "10", "5", past, "overdue"},
		{"issued", "10", "5", future, "partial"},
		{"issued", "10", "0", today, "unpaid"},
	}
	for _, c := range cases {
		if got := displayStatus(c.status, d(c.total), d(c.paid), &c.due, today); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}

func invPtr[T any](v T) *T { return &v }
