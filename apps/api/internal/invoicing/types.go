package invoicing

import "time"

// The types below are the invoice API's request and response shapes. Money is
// always a decimal string in the invoice's currency, never a JSON number.

// Discount on the whole invoice.
type InvoiceDiscount struct {
	Kind  string `json:"kind" enum:"percent,fixed"`
	Value string `json:"value" doc:"A percentage (0–100) or a fixed amount in the invoice currency" example:"10"`
}

// LineInput is one line item as sent by the client.
type InvoiceLineInput struct {
	Description string `json:"description" maxLength:"500" example:"Backend development"`
	Details     string `json:"details,omitempty" maxLength:"4000"`
	Quantity    string `json:"quantity" doc:"Decimal string, greater than 0" example:"20"`
	Unit        string `json:"unit,omitempty" maxLength:"30" example:"hrs"`
	UnitPrice   string `json:"unitPrice" doc:"Decimal string in the invoice currency" example:"47.50"`
	Source      string `json:"source,omitempty" maxLength:"200" doc:"Where the line came from (work_log:…, work_group:…, expense:…). Send back what you received so unbilling can find the line; empty for typed lines"`
}

// TaxInput is one tax on the whole invoice.
type InvoiceTaxInput struct {
	Name string `json:"name" maxLength:"100" example:"GST"`
	Rate string `json:"rate" doc:"Percent, 0–100" example:"17"`
}

// ChargeInput is an extra charge, such as courier or passed-on bank fees. Charges are not taxed.
type InvoiceChargeInput struct {
	Name   string `json:"name" maxLength:"100" example:"Courier"`
	Amount string `json:"amount" doc:"Decimal string in the invoice currency" example:"25.00"`
	Source string `json:"source,omitempty" maxLength:"200" doc:"Where the charge came from (expense:…). Send back what you received"`
}

// InvoiceDraftInput is the full state of a draft. PUT replaces a draft with it wholesale;
// fields left out get the same defaults as when creating.
type InvoiceDraftInput struct {
	BusinessProfileID string               `json:"businessProfileId,omitempty" format:"uuid" doc:"Defaults to the default business profile"`
	ClientID          string               `json:"clientId" format:"uuid"`
	Currency          string               `json:"currency,omitempty" minLength:"3" maxLength:"3" doc:"Defaults to the client's currency, then the profile's"`
	IssueDate         string               `json:"issueDate,omitempty" format:"date" doc:"Defaults to today"`
	DueDate           string               `json:"dueDate,omitempty" format:"date" doc:"Defaults to the issue date plus the payment terms"`
	Title             string               `json:"title,omitempty" maxLength:"100" doc:"Defaults to \"Invoice\""`
	Reference         string               `json:"reference,omitempty" maxLength:"200" doc:"The client's PO number or similar"`
	Notes             *string              `json:"notes,omitempty" maxLength:"4000" doc:"Defaults to the profile's notes"`
	Footer            *string              `json:"footer,omitempty" maxLength:"1000" doc:"Defaults to the profile's footer"`
	TemplateID        string               `json:"templateId,omitempty" maxLength:"100" doc:"Defaults to the profile's template"`
	Discount          *InvoiceDiscount     `json:"discount,omitempty" doc:"Leave out for no discount"`
	TaxBase           string               `json:"taxBase,omitempty" enum:"after_discount,before_discount" doc:"What taxes are charged on; after_discount by default"`
	Lines             []InvoiceLineInput   `json:"lines" maxItems:"500"`
	Taxes             []InvoiceTaxInput    `json:"taxes,omitempty" maxItems:"10"`
	Charges           []InvoiceChargeInput `json:"charges,omitempty" maxItems:"20"`
}

// Line is a stored line item with its calculated amount.
type InvoiceLine struct {
	Description string `json:"description"`
	Details     string `json:"details"`
	Quantity    string `json:"quantity" example:"20"`
	Unit        string `json:"unit"`
	UnitPrice   string `json:"unitPrice" example:"47.50"`
	Amount      string `json:"amount" example:"950.00"`
	Source      string `json:"source,omitempty" doc:"Where the line came from; see InvoiceLineInput.source"`
}

// Tax is a stored tax with its calculated amount.
type InvoiceTax struct {
	Name   string `json:"name"`
	Rate   string `json:"rate" example:"17"`
	Amount string `json:"amount"`
}

// Charge is a stored extra charge.
type InvoiceCharge struct {
	Name   string `json:"name"`
	Amount string `json:"amount"`
	Source string `json:"source,omitempty" doc:"Where the charge came from; see InvoiceChargeInput.source"`
}

// Invoice is the full invoice as returned by the API.
type Invoice struct {
	ID                string           `json:"id" format:"uuid"`
	BusinessProfileID string           `json:"businessProfileId" format:"uuid"`
	BusinessName      string           `json:"businessName"`
	ClientID          string           `json:"clientId" format:"uuid"`
	ClientName        string           `json:"clientName"`
	Status            string           `json:"status" enum:"draft,issued,void"`
	DisplayStatus     string           `json:"displayStatus" enum:"draft,unpaid,partial,overdue,paid,void" doc:"Status as shown to people, including payment state"`
	Number            *string          `json:"number" nullable:"true" doc:"Assigned when the invoice is issued"`
	Title             string           `json:"title"`
	Currency          string           `json:"currency" example:"USD"`
	IssueDate         *string          `json:"issueDate" nullable:"true" format:"date"`
	DueDate           *string          `json:"dueDate" nullable:"true" format:"date"`
	Reference         string           `json:"reference"`
	Notes             string           `json:"notes"`
	Footer            string           `json:"footer"`
	TemplateID        string           `json:"templateId"`
	TaxBase           string           `json:"taxBase" enum:"after_discount,before_discount"`
	Discount          *InvoiceDiscount `json:"discount,omitempty" doc:"Absent when there is no discount"`
	Lines             []InvoiceLine    `json:"lines"`
	Taxes             []InvoiceTax     `json:"taxes"`
	Charges           []InvoiceCharge  `json:"charges"`
	Subtotal          string           `json:"subtotal"`
	DiscountTotal     string           `json:"discountTotal"`
	Taxable           string           `json:"taxable" doc:"The amount taxes were charged on"`
	TaxTotal          string           `json:"taxTotal"`
	ChargeTotal       string           `json:"chargeTotal"`
	Total             string           `json:"total"`
	AmountPaid        string           `json:"amountPaid"`
	Balance           string           `json:"balance"`
	IssuedAt          *time.Time       `json:"issuedAt" nullable:"true"`
	VoidedAt          *time.Time       `json:"voidedAt" nullable:"true"`
	VoidReason        string           `json:"voidReason"`
	ReplacesInvoiceID *string          `json:"replacesInvoiceId" nullable:"true" format:"uuid"`
	CreatedAt         time.Time        `json:"createdAt"`
	UpdatedAt         time.Time        `json:"updatedAt"`
}

// InvoiceListItem is one row of the invoice list.
type InvoiceListItem struct {
	ID                string  `json:"id" format:"uuid"`
	BusinessProfileID string  `json:"businessProfileId" format:"uuid"`
	ClientID          string  `json:"clientId" format:"uuid"`
	ClientName        string  `json:"clientName"`
	Status            string  `json:"status" enum:"draft,issued,void"`
	DisplayStatus     string  `json:"displayStatus" enum:"draft,unpaid,partial,overdue,paid,void"`
	Number            *string `json:"number" nullable:"true"`
	Title             string  `json:"title"`
	Currency          string  `json:"currency"`
	IssueDate         *string `json:"issueDate" nullable:"true" format:"date"`
	DueDate           *string `json:"dueDate" nullable:"true" format:"date"`
	Total             string  `json:"total"`
	AmountPaid        string  `json:"amountPaid"`
	Balance           string  `json:"balance"`
}

// InvoiceCurrencyTotals sums the filtered invoices in one currency.
type InvoiceCurrencyTotals struct {
	Currency     string `json:"currency"`
	InvoiceCount int64  `json:"invoiceCount"`
	Outstanding  string `json:"outstanding" doc:"Unpaid balance of issued invoices"`
	Overdue      string `json:"overdue" doc:"Unpaid balance of issued invoices past their due date"`
}

// InvoiceListFilter narrows the invoice list. Empty fields don't filter.
type InvoiceListFilter struct {
	Status            string `query:"status" enum:"draft,issued,void,overdue,paid,unpaid" doc:"overdue = issued, unpaid and past due"`
	ClientID          string `query:"client" format:"uuid"`
	BusinessProfileID string `query:"businessProfile" format:"uuid"`
	IssuedFrom        string `query:"issuedFrom" format:"date"`
	IssuedTo          string `query:"issuedTo" format:"date"`
	Search            string `query:"q" maxLength:"100" doc:"Matches the number, client name or title"`
	Cursor            string `query:"cursor" doc:"nextCursor from the previous page"`
	Limit             int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

// InvoiceListResult is a page of invoices plus totals for the whole filtered set.
type InvoiceListResult struct {
	Items      []InvoiceListItem       `json:"items"`
	NextCursor *string                 `json:"nextCursor" nullable:"true" doc:"Pass as cursor to get the next page; null on the last page"`
	Totals     []InvoiceCurrencyTotals `json:"totals"`
}

// InvoiceCurrencySummary is the dashboard's figures in one currency.
type InvoiceCurrencySummary struct {
	Currency             string `json:"currency"`
	Outstanding          string `json:"outstanding"`
	OutstandingCount     int64  `json:"outstandingCount"`
	Overdue              string `json:"overdue"`
	OverdueCount         int64  `json:"overdueCount"`
	IssuedThisMonth      string `json:"issuedThisMonth"`
	IssuedThisMonthCount int64  `json:"issuedThisMonthCount"`
	CollectedThisMonth   string `json:"collectedThisMonth" doc:"Applied to invoices: the part of payments received this month that was applied to invoices in this currency (client credit left over is not included). The finance dashboard's \"Payments received\" is the whole payment; see docs/financial-rules.md."`
}

// Summary is the dashboard data.
type InvoiceSummary struct {
	Currencies []InvoiceCurrencySummary `json:"currencies"`
	DraftCount int64                    `json:"draftCount"`
	Month      string                   `json:"month" doc:"The month the 'this month' figures cover, YYYY-MM" example:"2027-01"`
}
