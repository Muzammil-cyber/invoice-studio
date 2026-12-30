package finance

import (
	"context"

	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/fx"
)

// LatestTotal adds up amounts per currency code in the reporting currency at
// today's latest rates, for money that has no rate of its own yet.
func (s *Service) LatestTotal(ctx context.Context, sums map[string]decimal.Decimal) (*FinanceConvertedTotal, []fx.FxRateUsed, error) {
	p, err := s.period(ctx, OverviewFilter{Basis: BasisLatest, AsOf: s.fx.Today().Format("2006-01-02")})
	if err != nil {
		return nil, nil, err
	}
	entries := make([]entry, 0, len(sums))
	for code, sum := range sums {
		entries = append(entries, entry{currency: code, date: p.asOf, amount: sum})
	}
	a, err := p.cv.amounts(entries, true)
	if err != nil {
		return nil, nil, err
	}
	return a.Converted, p.cv.ratesUsed(), nil
}
