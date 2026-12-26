import {
  type DownloadReportCsvReport,
  type FinanceAmounts,
  getDownloadReportCsvUrl,
  type ReportFinance,
  type ReportRow,
  useGetReportFinance,
} from '@invoice-studio/api-client';
import { keepPreviousData } from '@tanstack/react-query';
import { Download } from 'lucide-react';
import type { ReactNode } from 'react';
import { buttonVariants, Field, Segmented, Select } from '@/components/ui/controls';
import { FormError, TextInput } from '@/components/ui/form';
import { PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { todayISO } from '@/features/payments/model';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { Converted, FiguresTable, GroupTable, gainLossTone, RatesUsed } from './dashboard';
import { type Basis, basisOptions, isNegative } from './model';
import { periodRange, type ReportPeriod, reportPeriods } from './period';

// The reports page: GET /api/v1/reports for a period. Figures are per currency;
// totals in the reporting currency appear only with a conversion basis, with
// every rate used listed. Each section downloads as CSV.

export type ReportSearch = { period?: ReportPeriod; from?: string; to?: string; basis?: Basis };

/** The dates a report covers: a named period, or the custom dates (falling back to this month). */
export function reportRange(s: ReportSearch, now = new Date()): { from: string; to: string } {
  if (s.period === 'custom' && s.from && s.to) return { from: s.from, to: s.to };
  const p = s.period && s.period !== 'custom' ? s.period : 'month';
  return periodRange(p, now);
}

function Section({
  id,
  title,
  csv,
  children,
  description,
}: {
  id: string;
  title: string;
  csv?: string;
  children: ReactNode;
  description?: string;
}) {
  return (
    <section aria-labelledby={id} className="grid gap-3">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <div>
          <h2 id={id} className="text-[14px] font-semibold">
            {title}
          </h2>
          {description && <p className="text-[12px] text-ink-muted">{description}</p>}
        </div>
        {csv && (
          <a href={csv} download className={buttonVariants({ variant: 'ghost', size: 'sm' })}>
            <Download className="size-3.5" aria-hidden /> Download CSV
          </a>
        )}
      </div>
      {children}
    </section>
  );
}

function Amounts({ f, tone }: { f: FinanceAmounts; tone?: (a: string) => string }) {
  if (f.byCurrency.length === 0) return <span className="text-ink-muted">—</span>;
  return (
    <>
      {f.byCurrency.map((c) => (
        <div key={c.currency} className={tone ? tone(c.amount) : undefined}>
          {formatMoney(c.amount, c.currency)}
        </div>
      ))}
      {f.converted && (
        <div className="border-t border-line pt-0.5 font-semibold">
          <Converted f={f} />
        </div>
      )}
    </>
  );
}

/** Income, expenses and surplus per group; each cell lists its currencies, then the converted total. */
export function ReportRowsTable({ rows, label, caption }: { rows: ReportRow[]; label: string; caption: string }) {
  const used = rows.filter((r) => r.incomeCount > 0 || r.expenseCount > 0);
  if (used.length === 0) return <p className="text-[13px] text-ink-muted">Nothing in this period.</p>;
  return (
    <div className="overflow-x-auto rounded-lg border border-line bg-panel">
      <Table aria-label={caption}>
        <thead>
          <tr>
            <Th>{label}</Th>
            <Th className="text-right">Income</Th>
            <Th className="text-right">Expenses</Th>
            <Th className="text-right">Operating surplus</Th>
          </tr>
        </thead>
        <tbody>
          {used.map((r) => (
            <tr key={r.key}>
              <Td>
                {r.label}
                <div className="text-[12px] text-ink-muted">
                  {r.incomeCount} {r.incomeCount === 1 ? 'payment' : 'payments'} · {r.expenseCount}{' '}
                  {r.expenseCount === 1 ? 'expense' : 'expenses'}
                </div>
              </Td>
              <Td className="text-right tabular-nums">
                <Amounts f={r.income} />
              </Td>
              <Td className="text-right tabular-nums">
                <Amounts f={r.expenses} />
              </Td>
              <Td className="text-right tabular-nums">
                <Amounts f={r.surplus} tone={gainLossTone} />
              </Td>
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}

function FxTable({ r }: { r: ReportFinance }) {
  if (r.fxDifferences.length === 0) {
    return <p className="text-[13px] text-ink-muted">No payments landed in another currency in this period.</p>;
  }
  return (
    <div className="overflow-x-auto rounded-lg border border-line bg-panel">
      <Table aria-label="FX gains and losses">
        <thead>
          <tr>
            <Th>Date</Th>
            <Th>Payment</Th>
            <Th className="text-right">Market rate</Th>
            <Th className="text-right">Actual rate</Th>
            <Th className="text-right">Gain or loss</Th>
          </tr>
        </thead>
        <tbody>
          {r.fxDifferences.map((d) => (
            <tr key={`${d.paymentId}-${d.date}-${d.accountName}`}>
              <Td className="whitespace-nowrap">{formatDate(d.date)}</Td>
              <Td>
                {formatMoney(d.paymentAmount, d.paymentCurrency)} from {d.clientName}
                <div className="text-[12px] text-ink-muted">Into {d.accountName}</div>
              </Td>
              <Td className="text-right tabular-nums">
                {d.marketRate}
                <div className="text-[12px] text-ink-muted">
                  {formatDate(d.marketRateDate)} ·{' '}
                  {d.marketRateSource === 'manual' ? 'entered by hand' : d.marketRateSource}
                </div>
              </Td>
              <Td className="text-right tabular-nums">{d.actualRate}</Td>
              <Td className={`text-right tabular-nums ${isNegative(d.amount) ? 'text-danger' : 'text-accent'}`}>
                {formatMoney(d.amount, d.currency)}
              </Td>
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}

export function Reports({ search, onSearch }: { search: ReportSearch; onSearch: (s: Partial<ReportSearch>) => void }) {
  const period = search.period ?? 'month';
  const basis = search.basis ?? 'none';
  const range = reportRange(search);
  const asOf = [range.to, todayISO()].sort()[0]; // ISO dates sort as strings
  const params = { ...range, basis, asOf };
  const report = useGetReportFinance(params, { query: { placeholderData: keepPreviousData } });
  const r = report.data ? unwrap(report.data) : undefined;
  const csv = (name: DownloadReportCsvReport) => getDownloadReportCsvUrl({ ...params, report: name });

  return (
    <>
      <PageHeader
        title="Reports"
        description="Income, expenses, FX and fees for a period, and what clients still owe. Amounts stay in their own currency unless you choose a conversion basis."
      />
      <PageBody className="grid max-w-5xl gap-10">
        <div className="flex flex-wrap items-end gap-4">
          <Field label="Period">
            <Select
              className="w-44"
              value={period}
              onChange={(e) => {
                const p = e.target.value as ReportPeriod;
                onSearch(p === 'custom' ? { period: p, ...range } : { period: p, from: undefined, to: undefined });
              }}
            >
              {reportPeriods.map((p) => (
                <option key={p.value} value={p.value}>
                  {p.label}
                </option>
              ))}
            </Select>
          </Field>
          {period === 'custom' && (
            <>
              <Field label="From">
                <TextInput
                  type="date"
                  className="w-40"
                  value={range.from}
                  onChange={(e) => e.target.value && onSearch({ from: e.target.value })}
                />
              </Field>
              <Field label="To">
                <TextInput
                  type="date"
                  className="w-40"
                  value={range.to}
                  onChange={(e) => e.target.value && onSearch({ to: e.target.value })}
                />
              </Field>
            </>
          )}
          <div className="grid gap-1.5 text-[12px] text-ink-muted">
            Totals
            <Segmented<Basis>
              label="Conversion basis"
              value={basis}
              options={basisOptions.map((b) => ({ value: b.value, label: b.label }))}
              onChange={(v) => onSearch({ basis: v })}
            />
          </div>
          {r && (
            <span className="pb-1.5 text-[12px] text-ink-muted" data-testid="report-range">
              {formatDate(r.from)} – {formatDate(r.to)}
            </span>
          )}
        </div>

        {report.isError && <FormError>Reports could not be loaded: {errorMessage(report.error)}</FormError>}

        {r && (
          <>
            <RatesUsed overview={r} />

            <Section
              id="summary-heading"
              title="Income and expenses"
              description="Income is payments received; operating surplus is income − expenses. Fees and FX differences are below, not in the surplus."
            >
              <FiguresTable
                caption="Income and expenses"
                overview={r}
                rows={[
                  { label: 'Income', hint: `${r.incomeCount} payments received`, figure: r.income },
                  { label: 'Expenses', hint: `${r.expenseCount} expenses`, figure: r.expenses },
                  { label: 'Operating surplus', figure: r.operatingSurplus, tone: gainLossTone },
                ]}
              />
            </Section>

            <Section id="months-heading" title="By month" csv={csv('months')}>
              <ReportRowsTable rows={r.byMonth} label="Month" caption="By month" />
            </Section>
            <Section
              id="clients-heading"
              title="By client"
              csv={csv('clients')}
              description="Expenses with no client are grouped as No client."
            >
              <ReportRowsTable rows={r.byClient} label="Client" caption="By client" />
            </Section>
            <Section
              id="projects-heading"
              title="By project"
              csv={csv('projects')}
              description="Income follows how payments were applied to invoices. An invoice billing several projects is one group, never split."
            >
              <ReportRowsTable rows={r.byProject} label="Project" caption="By project" />
            </Section>

            <Section
              id="fx-heading"
              title="FX gains and losses"
              csv={csv('fx')}
              description="Where a payment landed in another currency: what arrived (fees included) vs the market rate that day."
            >
              <FiguresTable
                caption="FX total"
                overview={r}
                rows={[{ label: 'Total', figure: r.fxGainLoss, tone: gainLossTone }]}
              />
              <FxTable r={r} />
            </Section>

            <Section id="fees-heading" title="Fees by type" csv={csv('fees')}>
              <GroupTable groups={r.feesByType} overview={r} label="Fees" caption="Fees by type" countLabel="fees" />
            </Section>

            <Section
              id="aging-heading"
              title="Outstanding by age"
              csv={csv('aging')}
              description={`Unpaid invoices issued by ${formatDate(r.asOf)}, by days past their due date. Invoices without a due date count as not due yet.`}
            >
              <GroupTable
                groups={r.aging.map((b) => ({ key: b.key, label: b.label, count: b.count, amounts: b.amounts }))}
                overview={r}
                label="Age"
                caption="Outstanding by age"
                countLabel="invoices"
              />
            </Section>
          </>
        )}
      </PageBody>
    </>
  );
}
