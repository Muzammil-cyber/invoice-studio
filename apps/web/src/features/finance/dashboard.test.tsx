import type { FinanceAmounts, FinanceOverview } from '@invoice-studio/api-client';
import { cleanup, render, screen, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AccountsSection, FiguresTable, RatesUsed } from './dashboard';

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}));

afterEach(cleanup);

const amounts = (
  byCurrency: FinanceAmounts['byCurrency'],
  converted?: FinanceAmounts['converted'],
): FinanceAmounts => ({
  byCurrency,
  converted,
});

function overview(patch: Partial<FinanceOverview>): FinanceOverview {
  const empty = amounts([]);
  return {
    reportingCurrency: 'USD',
    basis: 'none',
    from: '2027-01-01',
    to: '2027-01-31',
    asOf: '2027-01-15',
    accounts: [],
    balances: empty,
    invoiced: empty,
    invoicedCount: 0,
    collected: empty,
    expenses: empty,
    expenseCount: 0,
    operatingSurplus: empty,
    revenueByProject: [],
    outstanding: empty,
    outstandingCount: 0,
    overdue: empty,
    overdueCount: 0,
    moneyIn: empty,
    moneyOut: empty,
    fees: empty,
    feesBySource: [],
    fxGainLoss: empty,
    revenueByClient: [],
    monthlyIncome: [],
    ratesUsed: [],
    ...patch,
  };
}

describe('dashboard figures', () => {
  it('shows each currency on its own without a basis', () => {
    const o = overview({});
    const figure = amounts([
      { currency: 'EUR', amount: '300.00' },
      { currency: 'USD', amount: '1000.00' },
    ]);
    render(<FiguresTable caption="Test" overview={o} rows={[{ label: 'Invoiced', figure }]} />);
    const table = screen.getByRole('table', { name: 'Test' });
    expect(within(table).getByRole('columnheader', { name: 'EUR' })).toBeTruthy();
    expect(within(table).getByRole('columnheader', { name: 'USD' })).toBeTruthy();
    expect(within(table).queryByText(/Total in/)).toBeNull();
    render(<RatesUsed overview={o} />);
    expect(screen.getByTestId('basis-note').textContent).toMatch(/never added together/);
  });

  it('adds a converted total, marked when a rate is missing, only with a basis', () => {
    const o = overview({
      basis: 'latest',
      ratesUsed: [{ base: 'EUR', quote: 'USD', rate: '1.25', date: '2027-01-15', source: 'manual', method: 'inverse' }],
    });
    const figure = amounts(
      [
        { currency: 'EUR', amount: '300.00', converted: '375.00' },
        { currency: 'JPY', amount: '1000' },
      ],
      { currency: 'USD', amount: '375.00', complete: false, missingCurrencies: ['JPY'] },
    );
    render(<FiguresTable caption="Test" overview={o} rows={[{ label: 'Invoiced', figure }]} />);
    expect(screen.getByRole('columnheader', { name: 'Total in USD' })).toBeTruthy();
    expect(screen.getByTitle('Leaves out JPY: no rate')).toBeTruthy();
    render(<RatesUsed overview={o} />);
    expect(screen.getByTestId('basis-note').textContent).toMatch(/Converted to USD at the rates on/);
    expect(screen.getByText(/1 EUR = 1.25 USD/)).toBeTruthy();
  });

  it('shows shares only when the balance total is converted', () => {
    const o = overview({
      basis: 'latest',
      accounts: [{ id: 'a', name: 'Wallet', kind: 'wallet', currency: 'EUR', balance: '100.00', converted: '125.00' }],
      balances: amounts([{ currency: 'EUR', amount: '100.00', converted: '125.00', share: '100.0' }], {
        currency: 'USD',
        amount: '125.00',
        complete: true,
        missingCurrencies: [],
      }),
    });
    render(<AccountsSection overview={o} />);
    const dist = screen.getByRole('region', { name: 'Currency distribution' });
    expect(within(dist).getByText(/100.0%/)).toBeTruthy();
  });
});
