package recurring

import (
	"time"

	"invoice-studio/api/internal/invoicing"
)

// RecurringRuleInput says when a schedule runs.
type RecurringRuleInput struct {
	Frequency      string `json:"frequency" enum:"daily,weekly,monthly,quarterly,yearly"`
	Interval       *int   `json:"interval,omitempty" minimum:"1" maximum:"366" doc:"Repeat every N days, weeks, months or years, counted from the start date (weekly with 4 is every 4 weeks). Defaults to 1; quarterly is always 1"`
	DayOfMonth     *int   `json:"dayOfMonth,omitempty" minimum:"1" maximum:"31" doc:"Monthly, quarterly and yearly: the day of the month (clamped to short months). Defaults to the start date's day"`
	LastDayOfMonth bool   `json:"lastDayOfMonth,omitempty" doc:"Monthly, quarterly and yearly: run on the last day of the month instead"`
	StartDate      string `json:"startDate,omitempty" format:"date" doc:"The first run is on or after this date. Defaults to today. Weekly schedules run on its weekday; every-N, quarterly and yearly schedules count from it"`
	EndDate        string `json:"endDate,omitempty" format:"date" doc:"No drafts are created after this date"`
	MaxRuns        *int   `json:"maxRuns,omitempty" minimum:"1" maximum:"1000" doc:"Stop after creating this many drafts"`
	BackfillPast   bool   `json:"backfillPast,omitempty" doc:"Also create drafts for periods before today. Off by default: a past start date then only sets the rhythm"`
}

// RecurringPastDrafts says what a past start date would mean, before saving.
type RecurringPastDrafts struct {
	Count     int     `json:"count" doc:"Periods before today that backfillPast would create drafts for"`
	FirstDate *string `json:"firstDate" format:"date" doc:"The first draft when they are skipped; null when the schedule would already be over"`
}

// RecurringScheduleInput is a whole schedule: when it runs and what each draft
// contains. Content follows the invoice rules exactly (it is validated like an
// invoice draft). Line descriptions, details, the title, reference and notes
// may contain placeholders such as {month} and {year}.
type RecurringScheduleInput struct {
	RecurringRuleInput
	Name              string                         `json:"name,omitempty" maxLength:"200" doc:"Defaults to the client's name and the frequency"`
	BusinessProfileID string                         `json:"businessProfileId,omitempty" format:"uuid" doc:"Defaults to the default business profile"`
	ClientID          string                         `json:"clientId" format:"uuid"`
	Currency          string                         `json:"currency,omitempty" minLength:"3" maxLength:"3" doc:"Defaults to the client's currency, then the profile's"`
	Title             string                         `json:"title,omitempty" maxLength:"100"`
	Reference         string                         `json:"reference,omitempty" maxLength:"200"`
	Notes             *string                        `json:"notes,omitempty" maxLength:"4000" doc:"Defaults to the profile's notes"`
	Footer            *string                        `json:"footer,omitempty" maxLength:"1000" doc:"Defaults to the profile's footer"`
	TemplateID        string                         `json:"templateId,omitempty" maxLength:"100"`
	Discount          *invoicing.InvoiceDiscount     `json:"discount,omitempty"`
	TaxBase           string                         `json:"taxBase,omitempty" enum:"after_discount,before_discount"`
	PaymentTermsDays  *int                           `json:"paymentTermsDays,omitempty" minimum:"0" maximum:"365" doc:"Days from the draft's date to its due date. Defaults to the client's terms, then the profile's. Ignored for a project's schedule, which uses the project's terms"`
	ProjectID         string                         `json:"projectId,omitempty" format:"uuid" doc:"Make this the project's billing. Set when the schedule is created; updates keep it"`
	BillTime          *bool                          `json:"billTime,omitempty" doc:"Take each draft's lines from the project's unbilled time instead of lines. Needs a project; updates that leave it out keep it"`
	Lines             []invoicing.InvoiceLineInput   `json:"lines,omitempty" maxItems:"500" doc:"At least one, unless billTime"`
	Taxes             []invoicing.InvoiceTaxInput    `json:"taxes,omitempty" maxItems:"10"`
	Charges           []invoicing.InvoiceChargeInput `json:"charges,omitempty" maxItems:"20"`
}

// RecurringFromInvoiceInput makes a schedule that copies an existing invoice:
// its client, business profile, lines, rates, currency, taxes, discount,
// charges, terms, template, title, reference, notes and footer.
type RecurringFromInvoiceInput struct {
	RecurringRuleInput
	InvoiceID string `json:"invoiceId" format:"uuid"`
	Name      string `json:"name,omitempty" maxLength:"200"`
}

// RecurringLine is a line copied onto every draft (placeholders unrendered).
type RecurringLine struct {
	Description string `json:"description"`
	Details     string `json:"details"`
	Quantity    string `json:"quantity"`
	Unit        string `json:"unit"`
	UnitPrice   string `json:"unitPrice" doc:"Exactly as it is copied onto each draft"`
}

// RecurringTax is a tax copied onto every draft.
type RecurringTax struct {
	Name string `json:"name"`
	Rate string `json:"rate"`
}

// RecurringCharge is a charge copied onto every draft.
type RecurringCharge struct {
	Name   string `json:"name"`
	Amount string `json:"amount"`
}

// RecurringRun is one period a schedule has handled.
type RecurringRun struct {
	ID            string  `json:"id" format:"uuid"`
	RunDate       string  `json:"runDate" format:"date"`
	PeriodStart   string  `json:"periodStart" format:"date"`
	PeriodEnd     string  `json:"periodEnd" format:"date"`
	InvoiceID     *string `json:"invoiceId" nullable:"true" format:"uuid" doc:"Null when the draft was deleted"`
	InvoiceStatus *string `json:"invoiceStatus" nullable:"true" enum:"draft,issued,void"`
	InvoiceNumber *string `json:"invoiceNumber" nullable:"true"`
}

// RecurringSchedule is a schedule as returned by the API.
type RecurringSchedule struct {
	ID                string                     `json:"id" format:"uuid"`
	Name              string                     `json:"name"`
	Status            string                     `json:"status" enum:"active,paused,ended"`
	BusinessProfileID string                     `json:"businessProfileId" format:"uuid"`
	ClientID          string                     `json:"clientId" format:"uuid"`
	ClientName        string                     `json:"clientName"`
	Frequency         string                     `json:"frequency" enum:"daily,weekly,monthly,quarterly,yearly"`
	Interval          int                        `json:"interval" doc:"Repeats every this many days, weeks, months or years"`
	DayOfMonth        *int                       `json:"dayOfMonth" nullable:"true"`
	LastDayOfMonth    bool                       `json:"lastDayOfMonth"`
	StartDate         string                     `json:"startDate" format:"date"`
	EndDate           *string                    `json:"endDate" nullable:"true" format:"date"`
	MaxRuns           *int                       `json:"maxRuns" nullable:"true"`
	RunsCreated       int                        `json:"runsCreated" doc:"Drafts created so far"`
	NextRunDate       *string                    `json:"nextRunDate" nullable:"true" format:"date" doc:"Null once the schedule has ended"`
	NextPeriodStart   *string                    `json:"nextPeriodStart" nullable:"true" format:"date"`
	NextPeriodEnd     *string                    `json:"nextPeriodEnd" nullable:"true" format:"date"`
	Description       string                     `json:"description" doc:"When it runs, e.g. Monthly on day 1"`
	Currency          string                     `json:"currency"`
	Title             string                     `json:"title"`
	Reference         string                     `json:"reference"`
	Notes             string                     `json:"notes"`
	Footer            string                     `json:"footer"`
	TemplateID        string                     `json:"templateId"`
	TaxBase           string                     `json:"taxBase" enum:"after_discount,before_discount"`
	Discount          *invoicing.InvoiceDiscount `json:"discount,omitempty"`
	PaymentTermsDays  int                        `json:"paymentTermsDays"`
	Lines             []RecurringLine            `json:"lines"`
	Taxes             []RecurringTax             `json:"taxes"`
	Charges           []RecurringCharge          `json:"charges"`
	Total             string                     `json:"total" doc:"The total of each draft"`
	NextLinePreview   []string                   `json:"nextLinePreview" doc:"Line descriptions of the next draft with placeholders filled in"`
	SourceInvoiceID   *string                    `json:"sourceInvoiceId" nullable:"true" format:"uuid"`
	ProjectID         *string                    `json:"projectId" nullable:"true" format:"uuid" doc:"The project this schedule bills, if any"`
	ProjectName       string                     `json:"projectName"`
	BillTime          bool                       `json:"billTime" doc:"Drafts take their lines from the project's unbilled time"`
	ProjectEndDate    *string                    `json:"projectEndDate" nullable:"true" format:"date" doc:"Billing stops at the project's end date; nextRunDate is null once nothing is left"`
	LastError         string                     `json:"lastError" doc:"Why the last attempt made no draft (for example the client was archived); empty when fine"`
	Runs              []RecurringRun             `json:"runs" doc:"Recent periods, newest first (only on single-schedule responses)"`
	CreatedAt         time.Time                  `json:"createdAt"`
	UpdatedAt         time.Time                  `json:"updatedAt"`
}

// RecurringDraft is a draft a schedule created that has not been issued or
// deleted yet: the "Drafts ready to review" list.
type RecurringDraft struct {
	InvoiceID    string    `json:"invoiceId" format:"uuid"`
	ScheduleID   string    `json:"scheduleId" format:"uuid"`
	ScheduleName string    `json:"scheduleName"`
	ClientName   string    `json:"clientName"`
	Currency     string    `json:"currency"`
	Total        string    `json:"total"`
	RunDate      string    `json:"runDate" format:"date"`
	PeriodStart  string    `json:"periodStart" format:"date"`
	PeriodEnd    string    `json:"periodEnd" format:"date"`
	CreatedAt    time.Time `json:"createdAt"`
}

// RecurringRunResult reports what a run of due schedules did.
type RecurringRunResult struct {
	Created  int      `json:"created" doc:"Drafts created"`
	Invoices []string `json:"invoiceIds" doc:"The new drafts"`
	Failed   int      `json:"failed" doc:"Schedules that are due but could not make a draft (see their lastError)"`
}
