package httpapi

import (
	"testing"

	"invoice-studio/api/internal/document"
)

func TestApplyPaymentTerms(t *testing.T) {
	meta := func(d document.Data, label string) string {
		for _, kv := range d.Meta {
			if kv.Label == label {
				return kv.Value
			}
		}
		return ""
	}
	cases := []struct {
		days       int
		terms, due string
	}{
		{7, "Net 7", "12 Jan 2027"}, // the sample is issued 5 Jan 2027
		{30, "Net 30", "4 Feb 2027"},
		{0, "Due on receipt", "5 Jan 2027"},
	}
	for _, c := range cases {
		doc, err := document.Sample("short")
		if err != nil {
			t.Fatal(err)
		}
		applyPaymentTerms(&doc, c.days)
		if got := meta(doc, "Terms"); got != c.terms {
			t.Errorf("%d days: terms %q, want %q", c.days, got, c.terms)
		}
		if got := meta(doc, "Due"); got != c.due {
			t.Errorf("%d days: due %q, want %q", c.days, got, c.due)
		}
		if doc.AmountDue.Note != "Due "+c.due {
			t.Errorf("%d days: amount due note %q", c.days, doc.AmountDue.Note)
		}
	}
}
