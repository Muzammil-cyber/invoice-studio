package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"invoice-studio/api/internal/finance"
	"invoice-studio/api/internal/fx"
)

// FinanceVoidInput is the reason a finance record is voided.
type FinanceVoidInput struct {
	Reason string `json:"reason,omitempty" maxLength:"500" doc:"Why, e.g. \"Entered twice\""`
}

// FinanceSettings are the finance settings.
type FinanceSettings struct {
	ReportingCurrency          string              `json:"reportingCurrency" example:"USD"`
	ReportingCurrencyIsDefault bool                `json:"reportingCurrencyIsDefault" doc:"Not chosen yet: the default business profile's currency is used"`
	DefaultBasis               string              `json:"defaultBasis" enum:"none,latest,transaction_date" doc:"How the dashboard and accounts convert figures to the reporting currency unless another basis is picked there; none shows each currency separately"`
	Provider                   fx.FxProviderStatus `json:"provider"`
}

// FinanceSettingsInput changes the finance settings.
type FinanceSettingsInput struct {
	ReportingCurrency string `json:"reportingCurrency" example:"USD"`
	DefaultBasis      string `json:"defaultBasis,omitempty" enum:"none,latest,transaction_date" doc:"Omit to keep the current one"`
}

type financeIDInput struct {
	ID string `path:"id"`
}

type financeVoidRequest struct {
	ID   string `path:"id"`
	Body FinanceVoidInput
}

type FinanceIdempotencyHeader struct {
	IdempotencyKey string `header:"Idempotency-Key" maxLength:"200" doc:"Retrying with the same key and body returns the first response instead of recording twice"`
}

type FinanceReplayedHeader struct {
	Replayed string `header:"Idempotent-Replayed" doc:"\"true\" when this is the stored response of an earlier request with the same key"`
}

func replayed(b bool) string {
	if b {
		return "true"
	}
	return ""
}

func idemFor(key, scope string, body any) (*finance.Idempotency, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return &finance.Idempotency{Key: key, Scope: scope, RequestHash: hex.EncodeToString(sum[:])}, nil
}

// registerFinance registers: accounts, transactions, transfers, currency
// conversions, payment settlements, exchange rates and the finance overview.
func registerFinance(api huma.API, d Deps) {
	rates := d.FX
	if rates == nil {
		rates = fx.New(d.DB, nil, fx.Options{Log: d.Log})
	}
	svc := finance.New(d.DB, rates)
	tags := []string{"Finance"}
	fxTags := []string{"Exchange rates"}

	// ── Overview and settings ──
	huma.Register(api, huma.Operation{
		OperationID: "getFinanceOverview",
		Method:      http.MethodGet,
		Path:        "/api/v1/finance/overview",
		Summary:     "Dashboard figures",
		Description: "Balances, invoicing, cash flow, fees and FX differences for a period, per currency. Different currencies are added together only when a conversion basis is chosen: latest (rates on the report date) or transaction_date (rates on each amount's own date). Converted figures list the rates used.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		From  string `query:"from" doc:"Start of the period (YYYY-MM-DD); default the first of this month"`
		To    string `query:"to" doc:"End of the period (YYYY-MM-DD); default the end of this month"`
		Basis string `query:"basis" enum:"none,latest,transaction_date" default:"none" doc:"How to convert to the reporting currency; none shows each currency on its own"`
		AsOf  string `query:"asOf" doc:"Report date for balances and the latest basis (YYYY-MM-DD, your local date); default the earlier of to and today"`
	}) (*struct{ Body finance.FinanceOverview }, error) {
		res, err := svc.Overview(ctx, finance.OverviewFilter{From: in.From, To: in.To, Basis: in.Basis, AsOf: in.AsOf})
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceOverview }{res}, nil
	})

	getSettings := func(ctx context.Context) (*struct{ Body FinanceSettings }, error) {
		code, isDefault, err := rates.ReportingCurrency(ctx)
		if err != nil {
			return nil, err
		}
		basis, err := rates.DefaultBasis(ctx)
		if err != nil {
			return nil, err
		}
		return &struct{ Body FinanceSettings }{FinanceSettings{ReportingCurrency: code, ReportingCurrencyIsDefault: isDefault, DefaultBasis: basis, Provider: rates.Status(ctx)}}, nil
	}
	huma.Register(api, huma.Operation{
		OperationID: "getFinanceSettings",
		Method:      http.MethodGet,
		Path:        "/api/v1/finance/settings",
		Summary:     "Reporting currency and exchange-rate provider",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body FinanceSettings }, error) {
		return getSettings(ctx)
	})
	huma.Register(api, huma.Operation{
		OperationID: "updateFinanceSettings",
		Method:      http.MethodPut,
		Path:        "/api/v1/finance/settings",
		Summary:     "Change the reporting currency and default conversion basis",
		Tags:        tags,
	}, func(ctx context.Context, in *struct{ Body FinanceSettingsInput }) (*struct{ Body FinanceSettings }, error) {
		set := rates.SetReportingCurrency
		if in.Body.DefaultBasis != "" {
			set = func(ctx context.Context, code string) error {
				return rates.SetReportingSettings(ctx, code, in.Body.DefaultBasis)
			}
		}
		if err := set(ctx, in.Body.ReportingCurrency); err != nil {
			return nil, financeError(err)
		}
		return getSettings(ctx)
	})

	// ── Exchange rates ──
	huma.Register(api, huma.Operation{
		OperationID: "listFxRates",
		Method:      http.MethodGet,
		Path:        "/api/v1/fx/rates",
		Summary:     "Stored exchange rates",
		Description: "Dated snapshots from the provider and entered by hand, newest first.",
		Tags:        fxTags,
	}, func(ctx context.Context, in *struct {
		Currency string `query:"currency" doc:"Only pairs with this currency on either side"`
		Quote    string `query:"quote" doc:"Only pairs with this currency on either side as well"`
		Source   string `query:"source" doc:"Only this source, e.g. manual"`
		Cursor   string `query:"cursor"`
		Limit    int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
	}) (*struct{ Body fx.FxRatePage }, error) {
		page, err := rates.ListRates(ctx, fx.RateFilter{Currency: in.Currency, Quote: in.Quote, Source: in.Source, Cursor: in.Cursor, Limit: in.Limit})
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body fx.FxRatePage }{page}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID:   "addFxRate",
		Method:        http.MethodPost,
		Path:          "/api/v1/fx/rates",
		Summary:       "Enter an exchange rate by hand",
		Description:   "Saved as a new snapshot. Earlier ones are kept; for the same pair and date the newest manual rate is used.",
		Tags:          fxTags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body fx.FxManualRateInput }) (*struct{ Body fx.FxRateSnapshot }, error) {
		r, err := rates.AddManualRate(ctx, in.Body)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body fx.FxRateSnapshot }{r}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "refreshFxRates",
		Method:      http.MethodPost,
		Path:        "/api/v1/fx/refresh",
		Summary:     "Fetch the latest rates from the provider",
		Tags:        fxTags,
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body fx.FxRefreshResult }, error) {
		res, err := rates.Refresh(ctx, nil)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body fx.FxRefreshResult }{res}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "resolveFxRate",
		Method:      http.MethodGet,
		Path:        "/api/v1/fx/rate",
		Summary:     "The rate used for a pair on a date",
		Description: "Uses the rules in docs/financial-rules.md; may refresh from the provider when the newest rate is stale. 404 when there is no usable rate.",
		Tags:        fxTags,
	}, func(ctx context.Context, in *struct {
		Base  string `query:"base" required:"true" example:"USD"`
		Quote string `query:"quote" required:"true" example:"EUR"`
		Date  string `query:"date" doc:"YYYY-MM-DD; default today"`
	}) (*struct{ Body fx.FxRateUsed }, error) {
		on := rates.Today()
		if in.Date != "" {
			t, err := time.Parse(time.DateOnly, in.Date)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("Enter the date as YYYY-MM-DD.", &huma.ErrorDetail{Location: "query.date", Message: "Enter the date as YYYY-MM-DD."})
			}
			on = t
		}
		r, err := rates.Resolve(ctx, in.Base, in.Quote, on)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body fx.FxRateUsed }{r.API()}, nil
	})

	// ── Accounts ──
	huma.Register(api, huma.Operation{
		OperationID: "listFinanceAccounts",
		Method:      http.MethodGet,
		Path:        "/api/v1/accounts",
		Summary:     "List accounts with balances",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		IncludeArchived bool   `query:"includeArchived"`
		Cursor          string `query:"cursor"`
		Limit           int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
	}) (*struct{ Body finance.FinanceAccountPage }, error) {
		page, err := svc.ListAccounts(ctx, finance.AccountFilter{IncludeArchived: in.IncludeArchived, Cursor: in.Cursor, Limit: in.Limit})
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceAccountPage }{page}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID:   "createFinanceAccount",
		Method:        http.MethodPost,
		Path:          "/api/v1/accounts",
		Summary:       "Add an account",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body finance.FinanceAccountInput }) (*struct{ Body finance.FinanceAccount }, error) {
		a, err := svc.CreateAccount(ctx, in.Body)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceAccount }{a}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "getFinanceAccount",
		Method:      http.MethodGet,
		Path:        "/api/v1/accounts/{id}",
		Summary:     "Get an account with its balance",
		Tags:        tags,
	}, func(ctx context.Context, in *financeIDInput) (*struct{ Body finance.FinanceAccount }, error) {
		id, err := parsePathID(in.ID, "Account not found.")
		if err != nil {
			return nil, err
		}
		a, err := svc.GetAccount(ctx, id)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceAccount }{a}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "updateFinanceAccount",
		Method:      http.MethodPut,
		Path:        "/api/v1/accounts/{id}",
		Summary:     "Edit an account",
		Description: "The currency can change only while the account has no transactions; the opening date can't move past the first transaction. Changes are written to the audit log.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body finance.FinanceAccountInput
	}) (*struct{ Body finance.FinanceAccount }, error) {
		id, err := parsePathID(in.ID, "Account not found.")
		if err != nil {
			return nil, err
		}
		a, err := svc.UpdateAccount(ctx, id, in.Body)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceAccount }{a}, nil
	})
	for _, archived := range []bool{true, false} {
		op, summary := "archiveFinanceAccount", "Archive an account"
		path := "/api/v1/accounts/{id}/archive"
		if !archived {
			op, summary, path = "unarchiveFinanceAccount", "Unarchive an account", "/api/v1/accounts/{id}/unarchive"
		}
		huma.Register(api, huma.Operation{OperationID: op, Method: http.MethodPost, Path: path, Summary: summary, Tags: tags},
			func(ctx context.Context, in *financeIDInput) (*struct{ Body finance.FinanceAccount }, error) {
				id, err := parsePathID(in.ID, "Account not found.")
				if err != nil {
					return nil, err
				}
				a, err := svc.SetArchived(ctx, id, archived)
				if err != nil {
					return nil, financeError(err)
				}
				return &struct{ Body finance.FinanceAccount }{a}, nil
			})
	}
	huma.Register(api, huma.Operation{
		OperationID: "listFinanceAccountTransactions",
		Method:      http.MethodGet,
		Path:        "/api/v1/accounts/{id}/transactions",
		Summary:     "An account's transactions",
		Description: "Newest first, each with the balance after it.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID            string `path:"id"`
		From          string `query:"from"`
		To            string `query:"to"`
		IncludeVoided bool   `query:"includeVoided"`
		Cursor        string `query:"cursor"`
		Limit         int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
	}) (*struct {
		Body finance.FinanceTransactionPage
	}, error) {
		id, err := parsePathID(in.ID, "Account not found.")
		if err != nil {
			return nil, err
		}
		page, err := svc.ListAccountTransactions(ctx, id, finance.TransactionFilter{From: in.From, To: in.To, IncludeVoided: in.IncludeVoided, Cursor: in.Cursor, Limit: in.Limit})
		if err != nil {
			return nil, financeError(err)
		}
		return &struct {
			Body finance.FinanceTransactionPage
		}{page}, nil
	})

	// ── Transactions ──
	huma.Register(api, huma.Operation{
		OperationID:   "recordFinanceTransaction",
		Method:        http.MethodPost,
		Path:          "/api/v1/transactions",
		Summary:       "Record a transaction",
		Description:   "Money in or out of an account, entered by hand. Transfers, conversions and client payments have their own endpoints.",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		FinanceIdempotencyHeader
		Body finance.FinanceTransactionInput
	}) (*struct {
		FinanceReplayedHeader
		Body finance.FinanceTransaction
	}, error) {
		idem, err := idemFor(in.IdempotencyKey, "POST /api/v1/transactions", in.Body)
		if err != nil {
			return nil, err
		}
		res, err := svc.RecordTransaction(ctx, in.Body, idem)
		if err != nil {
			return nil, financeError(err)
		}
		out := &struct {
			FinanceReplayedHeader
			Body finance.FinanceTransaction
		}{Body: res.Transaction}
		out.Replayed = replayed(res.Replayed)
		return out, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "getFinanceTransaction",
		Method:      http.MethodGet,
		Path:        "/api/v1/transactions/{id}",
		Summary:     "Get a transaction with what it is linked to",
		Tags:        tags,
	}, func(ctx context.Context, in *financeIDInput) (*struct {
		Body finance.FinanceTransactionDetail
	}, error) {
		id, err := parsePathID(in.ID, "Transaction not found.")
		if err != nil {
			return nil, err
		}
		t, err := svc.GetTransaction(ctx, id)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct {
			Body finance.FinanceTransactionDetail
		}{t}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "updateFinanceTransaction",
		Method:      http.MethodPut,
		Path:        "/api/v1/transactions/{id}",
		Summary:     "Edit a transaction entered by hand",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body finance.FinanceTransactionUpdate
	}) (*struct{ Body finance.FinanceTransaction }, error) {
		id, err := parsePathID(in.ID, "Transaction not found.")
		if err != nil {
			return nil, err
		}
		t, err := svc.UpdateTransaction(ctx, id, in.Body)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceTransaction }{t}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "voidFinanceTransaction",
		Method:      http.MethodPost,
		Path:        "/api/v1/transactions/{id}/void",
		Summary:     "Void a transaction entered by hand",
		Description: "Also voids fees charged on it. Transactions made by a transfer, conversion or settlement are voided through that record.",
		Tags:        tags,
	}, func(ctx context.Context, in *financeVoidRequest) (*struct{ Body finance.FinanceTransaction }, error) {
		id, err := parsePathID(in.ID, "Transaction not found.")
		if err != nil {
			return nil, err
		}
		t, err := svc.VoidTransaction(ctx, id, in.Body.Reason)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceTransaction }{t}, nil
	})

	// ── Transfers ──
	huma.Register(api, huma.Operation{
		OperationID:   "recordFinanceTransfer",
		Method:        http.MethodPost,
		Path:          "/api/v1/transfers",
		Summary:       "Move money between two accounts",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		FinanceIdempotencyHeader
		Body finance.FinanceTransferInput
	}) (*struct {
		FinanceReplayedHeader
		Body finance.FinanceTransfer
	}, error) {
		idem, err := idemFor(in.IdempotencyKey, "POST /api/v1/transfers", in.Body)
		if err != nil {
			return nil, err
		}
		res, err := svc.RecordTransfer(ctx, in.Body, idem)
		if err != nil {
			return nil, financeError(err)
		}
		out := &struct {
			FinanceReplayedHeader
			Body finance.FinanceTransfer
		}{Body: res.Transfer}
		out.Replayed = replayed(res.Replayed)
		return out, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "getFinanceTransfer",
		Method:      http.MethodGet,
		Path:        "/api/v1/transfers/{id}",
		Summary:     "Get a transfer",
		Tags:        tags,
	}, func(ctx context.Context, in *financeIDInput) (*struct{ Body finance.FinanceTransfer }, error) {
		id, err := parsePathID(in.ID, "Transfer not found.")
		if err != nil {
			return nil, err
		}
		t, err := svc.GetTransfer(ctx, id)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceTransfer }{t}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "voidFinanceTransfer",
		Method:      http.MethodPost,
		Path:        "/api/v1/transfers/{id}/void",
		Summary:     "Void a transfer and its transactions",
		Tags:        tags,
	}, func(ctx context.Context, in *financeVoidRequest) (*struct{ Body finance.FinanceTransfer }, error) {
		id, err := parsePathID(in.ID, "Transfer not found.")
		if err != nil {
			return nil, err
		}
		t, err := svc.VoidTransfer(ctx, id, in.Body.Reason)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceTransfer }{t}, nil
	})

	// ── Conversions ──
	huma.Register(api, huma.Operation{
		OperationID:   "recordFinanceConversion",
		Method:        http.MethodPost,
		Path:          "/api/v1/conversions",
		Summary:       "Convert currency between two accounts",
		Description:   "Give the amount received or the rate. Send dryRun to work it out without saving.",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		FinanceIdempotencyHeader
		Body finance.FinanceConversionInput
	}) (*struct {
		FinanceReplayedHeader
		Body finance.FinanceConversion
	}, error) {
		idem, err := idemFor(in.IdempotencyKey, "POST /api/v1/conversions", in.Body)
		if err != nil {
			return nil, err
		}
		res, err := svc.RecordConversion(ctx, in.Body, idem)
		if err != nil {
			return nil, financeError(err)
		}
		out := &struct {
			FinanceReplayedHeader
			Body finance.FinanceConversion
		}{Body: res.Conversion}
		out.Replayed = replayed(res.Replayed)
		return out, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "getFinanceConversion",
		Method:      http.MethodGet,
		Path:        "/api/v1/conversions/{id}",
		Summary:     "Get a conversion",
		Tags:        tags,
	}, func(ctx context.Context, in *financeIDInput) (*struct{ Body finance.FinanceConversion }, error) {
		id, err := parsePathID(in.ID, "Conversion not found.")
		if err != nil {
			return nil, err
		}
		c, err := svc.GetConversion(ctx, id)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceConversion }{c}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "voidFinanceConversion",
		Method:      http.MethodPost,
		Path:        "/api/v1/conversions/{id}/void",
		Summary:     "Void a conversion and its transactions",
		Tags:        tags,
	}, func(ctx context.Context, in *financeVoidRequest) (*struct{ Body finance.FinanceConversion }, error) {
		id, err := parsePathID(in.ID, "Conversion not found.")
		if err != nil {
			return nil, err
		}
		c, err := svc.VoidConversion(ctx, id, in.Body.Reason)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceConversion }{c}, nil
	})

	// ── Settlements ──
	huma.Register(api, huma.Operation{
		OperationID: "listFinanceUnsettledPayments",
		Method:      http.MethodGet,
		Path:        "/api/v1/finance/unsettled-payments",
		Summary:     "Payments not yet recorded as landed in an account",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body []finance.FinanceUnsettledPayment
	}, error) {
		list, err := svc.UnsettledPayments(ctx)
		if err != nil {
			return nil, err
		}
		return &struct {
			Body []finance.FinanceUnsettledPayment
		}{list}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "listFinancePaymentSettlements",
		Method:      http.MethodGet,
		Path:        "/api/v1/payments/{id}/settlements",
		Summary:     "Where a payment landed",
		Tags:        tags,
	}, func(ctx context.Context, in *financeIDInput) (*struct {
		Body finance.FinancePaymentSettlements
	}, error) {
		id, err := parsePathID(in.ID, "Payment not found.")
		if err != nil {
			return nil, err
		}
		res, err := svc.PaymentSettlements(ctx, id)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct {
			Body finance.FinancePaymentSettlements
		}{res}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID:   "settleFinancePayment",
		Method:        http.MethodPost,
		Path:          "/api/v1/payments/{id}/settlements",
		Summary:       "Record where a payment landed",
		Description:   "Adds a deposit of amount credited + fee to the account, a separate fee transaction, and the FX difference against the market rate on the payment's received date. Send dryRun to see the figures without saving.",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		FinanceIdempotencyHeader
		ID   string `path:"id"`
		Body finance.FinanceSettlementInput
	}) (*struct {
		FinanceReplayedHeader
		Body finance.FinanceSettlement
	}, error) {
		id, err := parsePathID(in.ID, "Payment not found.")
		if err != nil {
			return nil, err
		}
		idem, err := idemFor(in.IdempotencyKey, "POST /api/v1/payments/"+id.String()+"/settlements", in.Body)
		if err != nil {
			return nil, err
		}
		res, err := svc.Settle(ctx, id, in.Body, idem)
		if err != nil {
			return nil, financeError(err)
		}
		out := &struct {
			FinanceReplayedHeader
			Body finance.FinanceSettlement
		}{Body: res.Settlement}
		out.Replayed = replayed(res.Replayed)
		return out, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "voidFinanceSettlement",
		Method:      http.MethodPost,
		Path:        "/api/v1/settlements/{id}/void",
		Summary:     "Void a settlement",
		Description: "Voids its deposit and fee transactions and its FX difference. The payment itself is unchanged.",
		Tags:        tags,
	}, func(ctx context.Context, in *financeVoidRequest) (*struct{ Body finance.FinanceSettlement }, error) {
		id, err := parsePathID(in.ID, "Settlement not found.")
		if err != nil {
			return nil, err
		}
		s, err := svc.VoidSettlement(ctx, id, in.Body.Reason)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceSettlement }{s}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "moveFinanceSettlement",
		Method:      http.MethodPost,
		Path:        "/api/v1/settlements/{id}/move",
		Summary:     "Move a settlement to another account",
		Description: "For money that arrived somewhere else: voids the deposit and fee and records them in the new account, which must use the same currency.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			AccountID uuid.UUID `json:"accountId"`
		}
	}) (*struct{ Body finance.FinanceSettlement }, error) {
		id, err := parsePathID(in.ID, "Settlement not found.")
		if err != nil {
			return nil, err
		}
		s, err := svc.MoveSettlement(ctx, id, in.Body.AccountID)
		if err != nil {
			return nil, financeError(err)
		}
		return &struct{ Body finance.FinanceSettlement }{s}, nil
	})
}

// financeError turns finance and fx errors into HTTP problems.
func financeError(err error) error {
	var fe *finance.Error
	var xe *fx.Error
	var missing *fx.MissingRateError
	switch {
	case errors.As(err, &fe):
		switch fe.Kind {
		case finance.NotFound:
			return huma.Error404NotFound(fe.Message)
		case finance.Conflict:
			return huma.Error409Conflict(fe.Message)
		}
		if fe.Field != "" {
			return huma.Error422UnprocessableEntity(fe.Message, &huma.ErrorDetail{Location: fe.Field, Message: fe.Message})
		}
		return huma.Error422UnprocessableEntity(fe.Message)
	case errors.As(err, &missing):
		return huma.Error404NotFound(missing.Error())
	case errors.As(err, &xe):
		if xe.Kind == fx.Unavailable {
			return huma.Error503ServiceUnavailable(xe.Message)
		}
		if xe.Field != "" {
			loc := xe.Field
			if !strings.Contains(loc, ".") {
				loc = "query." + loc
			}
			return huma.Error422UnprocessableEntity(xe.Message, &huma.ErrorDetail{Location: loc, Message: xe.Message})
		}
		return huma.Error422UnprocessableEntity(xe.Message)
	}
	return err
}
