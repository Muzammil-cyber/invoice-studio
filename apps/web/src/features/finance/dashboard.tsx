import type { FinanceAmounts, FinanceGroupAmounts, FinanceOverview } from '@invoice-studio/api-client';
import { Link } from '@tanstack/react-router';
import { type ReactNode, useState } from 'react';
import { Table, Td, Th } from '@/components/ui/table';
import { formatDate, formatMoney } from '@/lib/format';
import { accountKindLabel, type Basis, describeBasis, isNegative } from './model';

// Dashboard sections built from GET /api/v1/finance/overview. Every figure is
// per currency; converted columns appear only when a conversion basis is chosen.
// New figures (expenses, operating surplus, revenue by project) are new rows in
// FiguresTable or new sections here.

/** What a table needs to know about conversion: the basis and the reporting currency. */
export type ConversionContext = { basis: string; reportingCurrency: string };

/** The currencies that appear in any of the given figures, sorted. */
export function currenciesOf(...figures: FinanceAmounts[]): string[] {
  const set = new Set<string>();
  for (const f of figures) for (const c of f.byCurrency) set.add(c.currency);
  return [...set].sort();
}

function amountIn(f: FinanceAmounts, currency: string): string | undefined {
  return f.byCurrency.find((c) => c.currency === currency)?.amount;
}

/** The converted total of a figure, marked when it leaves currencies out. */
export function Converted({ f }: { f: FinanceAmounts }) {
  if (!f.converted) return null;
  if (f.byCurrency.length > 0 && f.converted.missingCurrencies.length === f.byCurrency.length) {
    return <span className="font-normal text-warn">No rate</span>;
  }
  return (
    <span title={f.converted.complete ? undefined : `Leaves out ${f.converted.missingCurrencies.join(', ')}: no rate`}>
      {formatMoney(f.converted.amount, f.converted.currency)}
      {!f.converted.complete && <span className="text-warn"> *</span>}
    </span>
  );
}

export type FigureRow = { label: ReactNode; figure: FinanceAmounts; hint?: string; tone?: (amount: string) => string };

/** Figures as rows, currencies as columns, plus a converted column when a basis is chosen. */
export function FiguresTable({
  rows,
  overview,
  caption,
}: {
  rows: FigureRow[];
  overview: ConversionContext;
  caption: string;
}) {
  const currencies = currenciesOf(...rows.map((r) => r.figure));
  const converted = overview.basis !== 'none';
  if (currencies.length === 0) {
    return <p className="text-[13px] text-ink-muted">Nothing yet for this period.</p>;
  }
  return (
    <div className="overflow-x-auto rounded-lg border border-line bg-panel">
      <Table aria-label={caption}>
        <thead>
          <tr>
            <Th>Figure</Th>
            {currencies.map((c) => (
              <Th key={c} className="text-right">
                {c}
              </Th>
            ))}
            {converted && <Th className="text-right">Total in {overview.reportingCurrency}</Th>}
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: rows are a fixed list
            <tr key={i}>
              <Td className="font-medium">
                {r.label}
                {r.hint && <div className="text-[12px] font-normal text-ink-muted">{r.hint}</div>}
              </Td>
              {currencies.map((c) => {
                const a = amountIn(r.figure, c);
                return (
                  <Td key={c} className={`text-right tabular-nums ${a && r.tone ? r.tone(a) : ''}`}>
                    {a ? formatMoney(a, c) : <span className="text-ink-muted">—</span>}
                  </Td>
                );
              })}
              {converted && (
                <Td className="text-right font-semibold tabular-nums">
                  <Converted f={r.figure} />
                </Td>
              )}
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}

export const gainLossTone = (a: string) => (isNegative(a) ? 'text-danger' : 'text-accent');

/** Accounts with balances; converted at the rates on asOf when a basis is chosen. */
export function AccountsSection({ overview }: { overview: FinanceOverview }) {
  const converted = overview.basis !== 'none';
  if (overview.accounts.length === 0) {
    return (
      <p className="text-[13px] text-ink-muted">
        No accounts yet.{' '}
        <Link to="/accounts" className="text-accent hover:underline">
          Add the accounts money lands in
        </Link>{' '}
        to see balances here.
      </p>
    );
  }
  return (
    <div className="grid gap-4 md:grid-cols-[1fr_18rem]">
      <div className="overflow-x-auto rounded-lg border border-line bg-panel">
        <Table aria-label="Account balances">
          <thead>
            <tr>
              <Th>Account</Th>
              <Th className="text-right">Balance</Th>
              {converted && <Th className="text-right">In {overview.reportingCurrency}</Th>}
            </tr>
          </thead>
          <tbody>
            {overview.accounts.map((a) => (
              <tr key={a.id}>
                <Td>
                  <Link to="/accounts/$accountId" params={{ accountId: a.id }} className="font-medium hover:underline">
                    {a.name}
                  </Link>
                  <div className="text-[12px] text-ink-muted">{accountKindLabel(a.kind)}</div>
                </Td>
                <Td className={`text-right tabular-nums ${isNegative(a.balance) ? 'text-danger' : ''}`}>
                  {formatMoney(a.balance, a.currency)}
                </Td>
                {converted && (
                  <Td className="text-right tabular-nums">
                    {a.converted ? (
                      formatMoney(a.converted, overview.reportingCurrency)
                    ) : (
                      <span className="text-warn">No rate</span>
                    )}
                  </Td>
                )}
              </tr>
            ))}
          </tbody>
        </Table>
      </div>
      <section
        className="grid content-start gap-2 rounded-lg border border-line bg-panel p-4"
        aria-label="Currency distribution"
      >
        <h3 className="text-[13px] font-semibold">By currency</h3>
        {overview.balances.byCurrency.map((c) => (
          <div key={c.currency} className="grid gap-1">
            <div className="flex justify-between text-[13px]">
              <span>{c.currency}</span>
              <span className="tabular-nums">
                {formatMoney(c.amount, c.currency)}
                {c.share && <span className="ml-1 text-ink-muted">· {c.share}%</span>}
              </span>
            </div>
            {c.share && (
              <div className="h-1.5 rounded-full bg-ink/8" aria-hidden>
                <div className="h-1.5 rounded-full bg-accent" style={{ width: `${Math.min(100, Number(c.share))}%` }} />
              </div>
            )}
          </div>
        ))}
        {overview.balances.converted && (
          <div className="mt-1 flex justify-between border-t border-line pt-2 text-[13px] font-semibold">
            <span>Total</span>
            <Converted f={overview.balances} />
          </div>
        )}
        {!overview.balances.converted && (
          <p className="text-[12px] text-ink-muted">Pick a conversion basis to see shares and a total.</p>
        )}
      </section>
    </div>
  );
}

/** Revenue (invoiced) per project; invoices billing several projects are one group, never split. */
export function RevenueByProject({ overview }: { overview: FinanceOverview }) {
  return (
    <GroupTable
      groups={overview.revenueByProject}
      overview={overview}
      label="Project"
      caption="Revenue by project"
      countLabel="invoices"
    />
  );
}

/** Revenue (invoiced) per client. */
export function RevenueByClient({ overview }: { overview: FinanceOverview }) {
  return (
    <GroupTable
      groups={overview.revenueByClient}
      overview={overview}
      label="Client"
      caption="Revenue by client"
      countLabel="invoices"
    />
  );
}

export function GroupTable({
  groups,
  overview,
  label,
  caption,
  countLabel,
}: {
  groups: FinanceGroupAmounts[];
  overview: ConversionContext;
  label: string;
  caption: string;
  countLabel: string;
}) {
  if (groups.length === 0) return <p className="text-[13px] text-ink-muted">Nothing yet for this period.</p>;
  const converted = overview.basis !== 'none';
  return (
    <div className="overflow-x-auto rounded-lg border border-line bg-panel">
      <Table aria-label={caption}>
        <thead>
          <tr>
            <Th>{label}</Th>
            <Th className="text-right">Amount</Th>
            {converted && <Th className="text-right">In {overview.reportingCurrency}</Th>}
          </tr>
        </thead>
        <tbody>
          {groups.map((g) => (
            <tr key={g.key}>
              <Td>
                {g.label}
                <div className="text-[12px] text-ink-muted">
                  {g.count} {countLabel}
                </div>
              </Td>
              <Td className="text-right tabular-nums">
                {g.amounts.byCurrency.map((c) => (
                  <div key={c.currency}>{formatMoney(c.amount, c.currency)}</div>
                ))}
              </Td>
              {converted && (
                <Td className="text-right tabular-nums">
                  <Converted f={g.amounts} />
                </Td>
              )}
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}

/**
 * Monthly income (payments received). A bar chart when there is one series to
 * plot (a single currency, or every month converted); otherwise a table, since
 * amounts in different currencies can't share an axis.
 */
export function MonthlyIncome({ overview }: { overview: FinanceOverview }) {
  const [showTable, setShowTable] = useState(false);
  const months = overview.monthlyIncome;
  const currencies = new Set(months.flatMap((m) => m.amounts.byCurrency.map((c) => c.currency)));
  const converted = overview.basis !== 'none' && months.every((m) => m.amounts.converted?.complete !== false);
  const single = currencies.size === 1 ? [...currencies][0] : undefined;
  const seriesCurrency = converted ? overview.reportingCurrency : single;
  const value = (m: FinanceGroupAmounts): string =>
    converted
      ? (m.amounts.converted?.amount ?? '0')
      : (m.amounts.byCurrency.find((c) => c.currency === single)?.amount ?? '0');

  if (currencies.size === 0)
    return <p className="text-[13px] text-ink-muted">No payments received in the last 12 months.</p>;

  const table = (
    <div className="overflow-x-auto rounded-lg border border-line bg-panel">
      <Table aria-label="Monthly income">
        <thead>
          <tr>
            <Th>Month</Th>
            <Th className="text-right">Received</Th>
            {overview.basis !== 'none' && <Th className="text-right">In {overview.reportingCurrency}</Th>}
          </tr>
        </thead>
        <tbody>
          {months.map((m) => (
            <tr key={m.key}>
              <Td>{m.label}</Td>
              <Td className="text-right tabular-nums">
                {m.amounts.byCurrency.length === 0 ? (
                  <span className="text-ink-muted">—</span>
                ) : (
                  m.amounts.byCurrency.map((c) => <div key={c.currency}>{formatMoney(c.amount, c.currency)}</div>)
                )}
              </Td>
              {overview.basis !== 'none' && (
                <Td className="text-right tabular-nums">
                  <Converted f={m.amounts} />
                </Td>
              )}
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
  if (!seriesCurrency) return table;

  // Bar heights are display geometry only; the amounts shown come from the server.
  const values = months.map((m) => Math.max(0, Number(value(m))));
  const max = Math.max(...values, 0) || 1;
  return (
    <div className="grid gap-2">
      <figure className="m-0 rounded-lg border border-line bg-panel p-4">
        <figcaption className="mb-3 text-[12px] text-ink-muted">
          Payments received per month, in {seriesCurrency}
        </figcaption>
        <div className="flex h-36 items-end gap-1 border-b border-line-strong">
          {months.map((m, i) => (
            <div
              key={m.key}
              className="group relative flex h-full flex-1 items-end"
              title={`${m.label}: ${formatMoney(value(m), seriesCurrency)}`}
            >
              <div
                className="w-full rounded-t bg-accent opacity-90 group-hover:opacity-100"
                style={{ height: `${((values[i] ?? 0) / max) * 100}%`, minHeight: values[i] ? 2 : 0 }}
              />
              <span className="pointer-events-none absolute -top-6 left-1/2 z-10 hidden -translate-x-1/2 rounded bg-ink px-1.5 py-0.5 text-[11px] whitespace-nowrap text-chrome group-hover:block">
                {formatMoney(value(m), seriesCurrency)}
              </span>
            </div>
          ))}
        </div>
        <div className="mt-1 flex gap-1 text-[10px] text-ink-muted">
          {months.map((m) => (
            <span key={m.key} className="flex-1 text-center">
              {m.label.slice(0, 3)}
            </span>
          ))}
        </div>
      </figure>
      <button
        type="button"
        className="justify-self-start text-[12px] text-accent hover:underline"
        onClick={() => setShowTable((v) => !v)}
      >
        {showTable ? 'Hide table' : 'Show as a table'}
      </button>
      {showTable && table}
    </div>
  );
}

/** The basis sentence and every rate used. */
export function RatesUsed({
  overview,
}: {
  overview: ConversionContext & { asOf: string; ratesUsed: FinanceOverview['ratesUsed'] };
}) {
  return (
    <div className="grid gap-2 text-[13px]">
      <p className="text-ink-muted" data-testid="basis-note">
        {describeBasis(overview.basis as Basis, overview.reportingCurrency, formatDate(overview.asOf))}
      </p>
      {overview.basis !== 'none' && overview.ratesUsed.length > 0 && (
        <details>
          <summary className="cursor-pointer text-accent">Rates used ({overview.ratesUsed.length})</summary>
          <ul className="mt-2 grid gap-1 text-[12px] text-ink-muted">
            {overview.ratesUsed.map((r) => (
              <li key={`${r.base}-${r.quote}-${r.date}-${r.source}`}>
                1 {r.base} = {r.rate} {r.quote} on {formatDate(r.date)} (
                {r.source === 'manual' ? 'entered by hand' : r.source}
                {r.method !== 'direct' ? `, ${r.method}` : ''})
              </li>
            ))}
          </ul>
        </details>
      )}
      {overview.basis !== 'none' && (
        <p className="text-[12px] text-ink-muted">
          * Leaves out currencies with no rate.{' '}
          <Link to="/settings/finance" className="text-accent hover:underline">
            Enter or refresh rates
          </Link>
          .
        </p>
      )}
    </div>
  );
}
