// Package document defines the prepared document model handed to the
// renderer. Everything in it is display-ready: amounts are already calculated
// and formatted by the money package, labels are already translated. The
// renderer never queries the database and never does arithmetic.
package document

import (
	"embed"
	"encoding/json"
	"fmt"
)

type Data struct {
	Document  Info       `json:"document"`
	Labels    Labels     `json:"labels"`
	Business  Party      `json:"business"`
	Client    Party      `json:"client"`
	Meta      []KeyValue `json:"meta"`
	Items     []Item     `json:"items"`
	Totals    Totals     `json:"totals"`
	AmountDue AmountDue  `json:"amountDue"`
	Payment   *Payment   `json:"payment,omitempty"`
	Notes     string     `json:"notes,omitempty"`
	Footer    string     `json:"footer,omitempty"`

	// Assets are image files (logos) the document refers to by name, e.g.
	// Business.Logo = "logo.png". The renderer copies them into the job folder.
	Assets map[string][]byte `json:"-"`
}

type Info struct {
	Kind     string `json:"kind" enum:"invoice,estimate"`
	Title    string `json:"title"`
	Number   string `json:"number"`
	Currency string `json:"currency"`
	Lang     string `json:"lang,omitempty"`
}

type Labels struct {
	From        string `json:"from"`
	BilledTo    string `json:"billedTo"`
	Description string `json:"description"`
	Quantity    string `json:"quantity"`
	UnitPrice   string `json:"unitPrice"`
	Amount      string `json:"amount"`
	Notes       string `json:"notes"`
	PageOf      string `json:"pageOf" doc:"Uses {n} and {total}"`
}

type Party struct {
	Name    string   `json:"name"`
	Company string   `json:"company,omitempty"`
	Lines   []string `json:"lines,omitempty"`
	Email   string   `json:"email,omitempty"`
	TaxID   string   `json:"taxId,omitempty"`
	// Logo is a file name inside the render job folder, set by the backend.
	Logo *string `json:"logo"`
}

type KeyValue struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type Item struct {
	Description string `json:"description"`
	Detail      string `json:"detail,omitempty"`
	Quantity    string `json:"quantity"`
	Unit        string `json:"unit,omitempty"`
	UnitPrice   string `json:"unitPrice"`
	Amount      string `json:"amount"`
}

type Totals struct {
	Rows  []KeyValue `json:"rows"`
	Total KeyValue   `json:"total"`
}

type AmountDue struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Note  string `json:"note,omitempty"`
}

type Payment struct {
	Title string     `json:"title"`
	Lines []KeyValue `json:"lines"`
}

//go:embed samples/*.json samples/*.png
var samplesFS embed.FS

// SampleNames lists the built-in sample documents used for design previews.
var SampleNames = []string{"short", "long"}

// Sample returns a built-in sample document by name.
func Sample(name string) (Data, error) {
	raw, err := samplesFS.ReadFile("samples/" + name + ".json")
	if err != nil {
		return Data{}, fmt.Errorf("unknown sample %q", name)
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return Data{}, fmt.Errorf("sample %q: %w", name, err)
	}
	if d.Business.Logo != nil {
		img, err := samplesFS.ReadFile("samples/" + *d.Business.Logo)
		if err != nil {
			return Data{}, fmt.Errorf("sample %q: logo: %w", name, err)
		}
		d.Assets = map[string][]byte{*d.Business.Logo: img}
	}
	return d, nil
}
