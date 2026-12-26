import type { ReportRow } from '@invoice-studio/api-client';
import { cleanup, render, screen, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReportRowsTable, reportRange } from './reports';

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}));

afterEach(cleanup);

describe('reportRange', () => {
  const now = new Date(2027, 4, 20);
  it('uses named periods', () => {
    expect(reportRange({}, now)).toEqual({ from: '2027-05-01', to: '2027-05-31' });
    expect(reportRange({ period: 'quarter' }, now)).toEqual({ from: '2027-04-01', to: '2027-06-30' });
  });
  it('uses custom dates only when both are set', () => {
    expect(reportRange({ period: 'custom', from: '2027-01-10', to: '2027-02-20' }, now)).toEqual({
      from: '2027-01-10',
      to: '2027-02-20',
    });
    expect(reportRange({ period: 'custom', from: '2027-01-10' }, now)).toEqual({
      from: '2027-05-01',
      to: '2027-05-31',
    });
  });
});

describe('ReportRowsTable', () => {
  const row = (label: string, income: [string, string][], expenses: [string, string][]): ReportRow => ({
    key: label,
    label,
    incomeCount: income.length,
    expenseCount: expenses.length,
    income: { byCurrency: income.map(([currency, amount]) => ({ currency, amount })) },
    expenses: { byCurrency: expenses.map(([currency, amount]) => ({ currency, amount })) },
    surplus: { byCurrency: income.map(([currency, amount]) => ({ currency, amount })) },
  });

  it('keeps each currency on its own line and leaves out empty groups', () => {
    render(
      <ReportRowsTable
        caption="By client"
        label="Client"
        rows={[
          row(
            'Acme',
            [
              ['USD', '1500.00'],
              ['EUR', '20.00'],
            ],
            [],
          ),
          row('Empty', [], []),
        ]}
      />,
    );
    const table = screen.getByRole('table', { name: 'By client' });
    expect(within(table).getByText('Acme')).toBeTruthy();
    expect(within(table).queryByText('Empty')).toBeNull();
    expect(within(table).getAllByText(/1,500\.00/).length).toBeGreaterThan(0);
    expect(within(table).getAllByText(/20\.00/).length).toBeGreaterThan(0);
  });

  it('says so when nothing happened', () => {
    render(<ReportRowsTable caption="By month" label="Month" rows={[row('Jan 2027', [], [])]} />);
    expect(screen.getByText('Nothing in this period.')).toBeTruthy();
  });
});
