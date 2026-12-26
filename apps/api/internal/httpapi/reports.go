package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"invoice-studio/api/internal/finance"
	"invoice-studio/api/internal/fx"
)

// ReportCSVOutput is a report downloaded as CSV.
type ReportCSVOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

type ReportPeriodInput struct {
	From  string `query:"from" doc:"Start of the period (YYYY-MM-DD); default the first of this month"`
	To    string `query:"to" doc:"End of the period (YYYY-MM-DD); default the end of this month"`
	Basis string `query:"basis" enum:"none,latest,transaction_date" default:"none" doc:"How to convert to the reporting currency; none shows each currency on its own"`
	AsOf  string `query:"asOf" doc:"Report date for aging and the latest basis (YYYY-MM-DD, your local date); default the earlier of to and today"`
}

func (in ReportPeriodInput) filter() finance.OverviewFilter {
	return finance.OverviewFilter{From: in.From, To: in.To, Basis: in.Basis, AsOf: in.AsOf}
}

// financeService builds the finance service the same way registerFinance does.
func financeService(d Deps) *finance.Service {
	rates := d.FX
	if rates == nil {
		rates = fx.New(d.DB, nil, fx.Options{Log: d.Log})
	}
	return finance.New(d.DB, rates)
}

// registerReports registers: finance reports and their CSV downloads.
func registerReports(api huma.API, d Deps) {
	svc := financeService(d)
	tags := []string{"Reports"}

	huma.Register(api, huma.Operation{
		OperationID: "getReportFinance",
		Method:      http.MethodGet,
		Path:        "/api/v1/reports",
		Summary:     "Finance reports for a period",
		Description: "Income (payments received) and expenses by month, client and project, operating surplus, FX gains and losses, fees by type and unpaid invoices by age. " +
			"Figures are per currency; different currencies are added together only when a conversion basis is chosen, and then every rate used is listed.",
		Tags: tags,
	}, func(ctx context.Context, in *ReportPeriodInput) (*struct{ Body finance.ReportFinance }, error) {
		r, err := svc.Report(ctx, in.filter())
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.ReportFinance }{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "downloadReportCsv",
		Method:      http.MethodGet,
		Path:        "/api/v1/reports/csv",
		Summary:     "Download a report as CSV",
		Description: "One row per group and currency, a converted total row per group when a basis is chosen, and the rates used. Cells are safe to open in a spreadsheet (formulas are neutralised).",
		Tags:        tags,
		Responses: map[string]*huma.Response{
			"200": {Description: "CSV file", Content: map[string]*huma.MediaType{"text/csv": {}}},
		},
	}, func(ctx context.Context, in *struct {
		ReportPeriodInput
		Report string `query:"report" required:"true" enum:"months,clients,projects,fx,fees,aging"`
	}) (*ReportCSVOutput, error) {
		name, data, err := svc.ReportCSV(ctx, in.filter(), in.Report)
		if err != nil {
			return nil, financeError(err)
		}
		return csvOutput(name, data), nil
	})
}

func csvOutput(name string, data []byte) *ReportCSVOutput {
	return &ReportCSVOutput{ContentType: "text/csv; charset=utf-8", ContentDisposition: `attachment; filename="` + name + `"`, Body: data}
}
