package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/recurring"
)

type RecurringScheduleOutput struct{ Body recurring.RecurringSchedule }

type RecurringScheduleListOutput struct{ Body []recurring.RecurringSchedule }

type RecurringDraftListOutput struct{ Body []recurring.RecurringDraft }

type RecurringRunOutput struct{ Body recurring.RecurringRunResult }

type RecurringIDInput struct {
	ID uuid.UUID `path:"id" format:"uuid"`
}

func recurringErr(err error) error {
	switch {
	case errors.Is(err, recurring.ErrNotFound):
		return huma.Error404NotFound("recurring schedule not found")
	case errors.Is(err, invoicing.ErrNotFound):
		return huma.Error404NotFound("the invoice, business profile or client was not found")
	}
	return invoiceErr(err)
}

// registerRecurring registers: recurring invoice schedules, the drafts they
// made that are waiting for review, and "create due drafts now". Schedules
// only ever create drafts: nothing here issues or sends an invoice.
func registerRecurring(api huma.API, d Deps) {
	money := financeService(d)
	svc := d.Recurring
	if svc == nil {
		svc = recurring.New(d.DB, invoicing.New(d.DB, d.Storage, d.Renderer), d.Log)
	}
	tags := []string{"Recurring invoices"}
	base := "/api/v1/recurring-invoices"

	huma.Register(api, huma.Operation{
		OperationID: "listRecurringSchedules", Method: http.MethodGet, Path: base, Summary: "List recurring schedules",
		Description: "Active and paused schedules first, by next run date; ended ones last.", Tags: tags,
	}, func(ctx context.Context, in *struct {
		ClientID string `query:"client" format:"uuid" doc:"Only this client's schedules"`
	}) (*RecurringScheduleListOutput, error) {
		var client *uuid.UUID
		if in.ClientID != "" {
			id, err := uuid.Parse(in.ClientID)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("client is not a valid id", &huma.ErrorDetail{Location: "query.client", Message: "must be a valid id"})
			}
			client = &id
		}
		rows, err := svc.List(ctx, client)
		if err != nil {
			return nil, err
		}
		return &RecurringScheduleListOutput{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listRecurringDraftsToReview", Method: http.MethodGet, Path: base + "/drafts", Summary: "Drafts ready to review",
		Description: "Drafts created by schedules that haven't been issued or deleted yet, newest first.", Tags: tags,
	}, func(ctx context.Context, _ *struct{}) (*RecurringDraftListOutput, error) {
		rows, err := svc.DraftsToReview(ctx)
		if err != nil {
			return nil, err
		}
		return &RecurringDraftListOutput{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "previewRecurringPastDrafts", Method: http.MethodGet, Path: base + "/past-drafts",
		Summary:     "Count the drafts a past start date would create",
		Description: "Saves nothing. Takes the rule fields of a schedule.", Tags: tags,
	}, func(ctx context.Context, in *struct {
		Frequency      string `query:"frequency" required:"true" enum:"daily,weekly,monthly,quarterly,yearly"`
		Interval       int    `query:"interval"`
		DayOfMonth     int    `query:"dayOfMonth"`
		LastDayOfMonth bool   `query:"lastDayOfMonth"`
		StartDate      string `query:"startDate" format:"date"`
		EndDate        string `query:"endDate" format:"date"`
		MaxRuns        int    `query:"maxRuns"`
		ScheduleID     string `query:"scheduleId" format:"uuid" doc:"The schedule being changed"`
	}) (*struct{ Body recurring.RecurringPastDrafts }, error) {
		rule := recurring.RecurringRuleInput{
			Frequency: in.Frequency, LastDayOfMonth: in.LastDayOfMonth, StartDate: in.StartDate, EndDate: in.EndDate,
		}
		for _, f := range []struct {
			v  int
			to **int
		}{{in.Interval, &rule.Interval}, {in.DayOfMonth, &rule.DayOfMonth}, {in.MaxRuns, &rule.MaxRuns}} {
			if f.v != 0 {
				*f.to = &f.v
			}
		}
		var id *uuid.UUID
		if in.ScheduleID != "" {
			v, err := parsePathID(in.ScheduleID, "Schedule not found.")
			if err != nil {
				return nil, err
			}
			id = &v
		}
		res, err := svc.PastDrafts(ctx, rule, id)
		if err != nil {
			return nil, recurringErr(err)
		}
		return &struct{ Body recurring.RecurringPastDrafts }{res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getExpectedIncome", Method: http.MethodGet, Path: base + "/expected",
		Summary:     "What the schedules will invoice in the next 12 months",
		Description: "Per schedule and per currency, including drafts not yet issued. With convert, also one total in the reporting currency at the latest rates. Saves nothing.", Tags: tags,
	}, func(ctx context.Context, in *struct {
		Convert bool `query:"convert" doc:"Also total everything in the reporting currency"`
	}) (*struct{ Body recurring.ExpectedIncome }, error) {
		res, err := svc.Expected(ctx)
		if err != nil {
			return nil, recurringErr(err)
		}
		if in.Convert && len(res.Totals) > 0 {
			sums := map[string]decimal.Decimal{}
			for _, t := range res.Totals {
				sum, err := decimal.NewFromString(t.Amount)
				if err != nil {
					return nil, err
				}
				sums[t.Currency] = sum
			}
			total, used, err := money.LatestTotal(ctx, sums)
			if err != nil {
				return nil, err
			}
			res.Total, res.RatesUsed = total, used
		}
		return &struct{ Body recurring.ExpectedIncome }{res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "runRecurringSchedules", Method: http.MethodPost, Path: base + "/run", Summary: "Create due drafts now",
		Description: "Creates the drafts of every active schedule due today or earlier, exactly as the hourly job does. " +
			"Each period gets at most one draft, so running it again creates nothing new. Nothing is issued or sent.",
		Tags: tags,
	}, func(ctx context.Context, _ *struct{}) (*RecurringRunOutput, error) {
		res, err := svc.RunDue(ctx)
		if err != nil {
			return nil, err
		}
		return &RecurringRunOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createRecurringSchedule", Method: http.MethodPost, Path: base, Summary: "Create a recurring schedule",
		Description: "From scratch: the lines, taxes and other content are validated like an invoice draft. " +
			"Descriptions may use {month}, {year}, {quarter}, {period_start}, {period_end} and {date}.",
		Tags: tags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		Body recurring.RecurringScheduleInput
	}) (*RecurringScheduleOutput, error) {
		out, err := svc.Create(ctx, in.Body)
		if err != nil {
			return nil, recurringErr(err)
		}
		return &RecurringScheduleOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createRecurringScheduleFromInvoice", Method: http.MethodPost, Path: base + "/from-invoice",
		Summary:     "Repeat an invoice on a schedule",
		Description: "Copies the invoice's client, business profile, lines, rates, currency, taxes, discount, charges, terms, template, title, reference, notes and footer.",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		Body recurring.RecurringFromInvoiceInput
	}) (*RecurringScheduleOutput, error) {
		out, err := svc.CreateFromInvoice(ctx, in.Body)
		if err != nil {
			return nil, recurringErr(err)
		}
		return &RecurringScheduleOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getRecurringSchedule", Method: http.MethodGet, Path: base + "/{id}", Summary: "Get a recurring schedule",
		Description: "With its recent runs.", Tags: tags,
	}, func(ctx context.Context, in *RecurringIDInput) (*RecurringScheduleOutput, error) {
		out, err := svc.Get(ctx, in.ID)
		if err != nil {
			return nil, recurringErr(err)
		}
		return &RecurringScheduleOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateRecurringSchedule", Method: http.MethodPut, Path: base + "/{id}", Summary: "Update a recurring schedule",
		Description: "Replaces the timing and content. Drafts it already created are never changed.", Tags: tags,
	}, func(ctx context.Context, in *struct {
		ID   uuid.UUID `path:"id" format:"uuid"`
		Body recurring.RecurringScheduleInput
	}) (*RecurringScheduleOutput, error) {
		out, err := svc.Update(ctx, in.ID, in.Body)
		if err != nil {
			return nil, recurringErr(err)
		}
		return &RecurringScheduleOutput{Body: out}, nil
	})

	for _, a := range []struct {
		op, path, summary, desc string
		fn                      func(context.Context, uuid.UUID) (recurring.RecurringSchedule, error)
	}{
		{"pauseRecurringSchedule", "pause", "Pause a schedule", "No drafts are created until it is resumed.", svc.Pause},
		{"resumeRecurringSchedule", "resume", "Resume a schedule", "Periods that passed while it was paused are skipped.", svc.Resume},
		{"endRecurringSchedule", "end", "End a schedule", "It creates no more drafts. Drafts it made are kept.", svc.End},
	} {
		huma.Register(api, huma.Operation{
			OperationID: a.op, Method: http.MethodPost, Path: base + "/{id}/" + a.path, Summary: a.summary,
			Description: a.desc, Tags: tags, Errors: []int{http.StatusNotFound, http.StatusConflict},
		}, func(ctx context.Context, in *RecurringIDInput) (*RecurringScheduleOutput, error) {
			out, err := a.fn(ctx, in.ID)
			if err != nil {
				return nil, recurringErr(err)
			}
			return &RecurringScheduleOutput{Body: out}, nil
		})
	}
}
