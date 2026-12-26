package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"invoice-studio/api/internal/money"
)

type CurrencyListOutput struct {
	Body []money.Currency
}

func registerMoney(api huma.API) {
	// Public: the setup wizard lists currencies before anyone is signed in.
	huma.Register(api, public(huma.Operation{
		OperationID: "listCurrencies",
		Method:      http.MethodGet,
		Path:        "/api/v1/currencies",
		Summary:     "Supported currencies",
		Tags:        []string{"Money"},
	}), func(ctx context.Context, _ *struct{}) (*CurrencyListOutput, error) {
		return &CurrencyListOutput{Body: money.All()}, nil
	})
}
