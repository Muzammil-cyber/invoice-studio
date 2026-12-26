package document

import (
	"strings"

	"github.com/google/uuid"
)

// BusinessSnapshot is a business profile as it was when an invoice was issued.
// It is stored as JSON in invoices.business_snapshot and never changes afterwards.
// The business feature builds it from a profile; invoicing stores and renders it.
type BusinessSnapshot struct {
	ProfileID      uuid.UUID  `json:"profileId"`
	Name           string     `json:"name"`
	LegalName      string     `json:"legalName,omitempty"`
	Tagline        string     `json:"tagline,omitempty"`
	Email          string     `json:"email,omitempty"`
	Phone          string     `json:"phone,omitempty"`
	Website        string     `json:"website,omitempty"`
	Address        string     `json:"address,omitempty"` // multi-line
	Country        string     `json:"country,omitempty"` // ISO 3166-1 alpha-2
	TaxIDLabel     string     `json:"taxIdLabel,omitempty"`
	TaxID          string     `json:"taxId,omitempty"`
	LogoFileID     *uuid.UUID `json:"logoFileId,omitempty"`
	PaymentDetails []KeyValue `json:"paymentDetails,omitempty"`
}

// ClientSnapshot is a client as it was when an invoice was issued.
type ClientSnapshot struct {
	ClientID    uuid.UUID `json:"clientId"`
	Name        string    `json:"name"`
	ContactName string    `json:"contactName,omitempty"`
	Email       string    `json:"email,omitempty"`
	Phone       string    `json:"phone,omitempty"`
	Address     string    `json:"address,omitempty"`
	Country     string    `json:"country,omitempty"`
	TaxIDLabel  string    `json:"taxIdLabel,omitempty"`
	TaxID       string    `json:"taxId,omitempty"`
}

// Party converts the snapshot to the block printed under "From". logo is the
// asset file name the renderer will find the logo under ("" for none).
func (b BusinessSnapshot) Party(logo string) Party {
	p := Party{Name: b.Name, Email: b.Email, TaxID: taxID(b.TaxIDLabel, b.TaxID)}
	if b.Tagline != "" {
		p.Lines = append(p.Lines, b.Tagline)
	}
	p.Lines = append(p.Lines, addressLines(b.Address, b.Country)...)
	if logo != "" {
		p.Logo = &logo
	}
	return p
}

// Party converts the snapshot to the block printed under "Billed to".
func (c ClientSnapshot) Party() Party {
	p := Party{Name: c.Name, Email: c.Email, TaxID: taxID(c.TaxIDLabel, c.TaxID)}
	if c.ContactName != "" {
		p.Lines = append(p.Lines, c.ContactName)
	}
	p.Lines = append(p.Lines, addressLines(c.Address, c.Country)...)
	return p
}

func taxID(label, id string) string {
	if id == "" {
		return ""
	}
	if label == "" {
		return id
	}
	return label + " " + id
}

func addressLines(address, country string) []string {
	var out []string
	for _, l := range strings.Split(address, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	if name := CountryName(country); name != "" {
		out = append(out, name)
	}
	return out
}
