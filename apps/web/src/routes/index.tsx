import {
  useGetFinanceOverview,
  useGetFinanceSettings,
  useGetHealth,
  useGetInvoiceSummary,
  useListInvoices,
} from '@invoice-studio/api-client';
import { keepPreviousData } from '@tanstack/react-query';
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router';
import { Plus } from 'lucide-react';
import { z } from 'zod';
import { buttonVariants, Field, Segmented, Select } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td } from '@/components/ui/table';
import {
  AccountsSection,
  FiguresTable,
  gainLossTone,
  MonthlyIncome,
  RatesUsed,
  RevenueByClient,
  RevenueByProject,
} from '@/features/finance/dashboard';
import { type Basis, basisOptions } from '@/features/finance/model';
import { type Period, periodRange, periods } from '@/features/finance/period';
import { EnterOnceBanner } from '@/features/guide/enter-once-banner';
import { StatusBadge } from '@/features/invoices/status';
import { todayISO } from '@/features/payments/model';
import { RecurringDashboardCard } from '@/features/recurring/dashboard-card';
import { ExpectedIncome } from '@/features/recurring/expected-income';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';

const search = z.object({
  period: z.enum(['month', 'last-month', 'year', '12-months']).optional(),
  basis: z.enum(['none', 'latest', 'transaction_date']).optional(),
});

export const Route = createFileRoute('/')({ validateSearch: search, component: Dashboard });

function Section({
  id,
  title,
  children,
  aside,
}: {
  id: string;
  title: string;
  children: React.ReactNode;
  aside?: React.ReactNode;
}) {
  return (
    <section aria-labelledby={id} className="grid gap-3">
      <div className="flex items-baseline justify-between gap-4">
        <h2 id={id} className="text-[14px] font-semibold">
          {title}
        </h2>
        {aside}
      </div>
      {children}
    </section>
  );
}

function Dashboard() {
  const search = Route.useSearch();
  const period = search.period ?? 'month';
  // The basis picked here wins; otherwise the one chosen in Settings → Finance.
  const settings = useGetFinanceSettings();
  const saved = settings.data ? (unwrap(settings.data).defaultBasis as Basis) : undefined;
  const basis = search.basis ?? saved ?? 'none';
  const navigate = useNavigate({ from: Route.fullPath });
  const range = periodRange(period as Period);
  // The report date is the owner's local today (or the period's end if earlier).
  const today = todayISO();
  const asOf = [range.to, today].sort()[0]; // ISO dates sort as strings
  const overview = useGetFinanceOverview(
    { ...range, basis, asOf },
    { query: { placeholderData: keepPreviousData, enabled: search.basis !== undefined || !settings.isPending } },
  );
  const summary = useGetInvoiceSummary();
  const recent = useListInvoices({ limit: 6 });
  const health = useGetHealth();
  const o = overview.data ? unwrap(overview.data) : undefined;
  const s = summary.data ? unwrap(summary.data) : undefined;
  const items = recent.data ? unwrap(recent.data).items : undefined;
  const h = health.data ? unwrap(health.data) : undefined;
  const periodLabel = periods.find((p) => p.value === period)?.label.toLowerCase() ?? '';

  return (
    <>
      <PageHeader
        title="Dashboard"
        actions={
          <Link to="/invoices/new" className={buttonVariants({ variant: 'primary' })}>
            <Plus className="size-3.5" /> New invoice
          </Link>
        }
      />
      <PageBody className="grid max-w-5xl gap-10">
        <EnterOnceBanner />
        <RecurringDashboardCard />
        <ExpectedIncome convert={basis !== 'none'} />
        <div className="flex flex-wrap items-end gap-4">
          <Field label="Period">
            <Select
              className="w-44"
              value={period}
              onChange={(e) =>
                navigate({ search: (prev) => ({ ...prev, period: e.target.value as Period }), replace: true })
              }
            >
              {periods.map((p) => (
                <option key={p.value} value={p.value}>
                  {p.label}
                </option>
              ))}
            </Select>
          </Field>
          <div className="grid gap-1.5 text-[12px] text-ink-muted">
            Totals
            <Segmented<Basis>
              label="Conversion basis"
              value={basis}
              options={basisOptions.map((b) => ({ value: b.value, label: b.label }))}
              onChange={(v) => navigate({ search: (prev) => ({ ...prev, basis: v }), replace: true })}
            />
          </div>
          {o && (
            <span className="pb-1.5 text-[12px] text-ink-muted">
              {formatDate(o.from)} – {formatDate(o.to)}
            </span>
          )}
        </div>

        {overview.isError && <FormError>Figures could not be loaded: {errorMessage(overview.error)}</FormError>}

        {o && (
          <>
            <RatesUsed overview={o} />

            <Section id="invoicing-heading" title="Invoicing and cash">
              <FiguresTable
                caption="Invoicing and cash"
                overview={o}
                rows={[
                  { label: 'Invoiced', hint: `${o.invoicedCount} issued ${periodLabel}`, figure: o.invoiced },
                  {
                    label: 'Payments received',
                    hint: `Every payment received ${periodLabel}, including any left as client credit`,
                    figure: o.collected,
                  },
                  {
                    label: (
                      <Link to="/invoices" search={{ status: 'unpaid' }} className="hover:underline">
                        Outstanding
                      </Link>
                    ),
                    hint: `${o.outstandingCount} unpaid ${o.outstandingCount === 1 ? 'invoice' : 'invoices'}, now`,
                    figure: o.outstanding,
                  },
                  {
                    label: (
                      <Link to="/invoices" search={{ status: 'overdue' }} className="hover:underline">
                        Overdue
                      </Link>
                    ),
                    hint: `${o.overdueCount} past due, now`,
                    figure: o.overdue,
                    tone: () => 'text-danger',
                  },
                ]}
              />
            </Section>

            <Section
              id="accounts-heading"
              title="Accounts"
              aside={
                <Link to="/accounts" className="text-[13px] text-accent hover:underline">
                  All accounts
                </Link>
              }
            >
              <AccountsSection overview={o} />
            </Section>

            <Section
              id="surplus-heading"
              title="Income and expenses"
              aside={
                <Link
                  to="/reports"
                  search={{ period: period === '12-months' ? undefined : period, basis }}
                  className="text-[13px] text-accent hover:underline"
                >
                  Reports
                </Link>
              }
            >
              <FiguresTable
                caption="Income and expenses"
                overview={o}
                rows={[
                  { label: 'Income', hint: 'Payments received', figure: o.collected },
                  {
                    label: (
                      <Link to="/expenses" className="hover:underline">
                        Expenses
                      </Link>
                    ),
                    hint: `${o.expenseCount} recorded ${periodLabel}`,
                    figure: o.expenses,
                  },
                  {
                    label: 'Operating surplus',
                    hint: 'Income − expenses; fees and FX differences are shown separately',
                    figure: o.operatingSurplus,
                    tone: gainLossTone,
                  },
                ]}
              />
            </Section>

            <Section id="flows-heading" title="Money in and out">
              <FiguresTable
                caption="Money in and out"
                overview={o}
                rows={[
                  { label: 'Money in', hint: 'Into your accounts; transfers between them excluded', figure: o.moneyIn },
                  { label: 'Money out', hint: 'Fees included', figure: o.moneyOut },
                  { label: 'Fees', figure: o.fees },
                  ...o.feesBySource.map((g) => ({
                    label: <span className="pl-3 font-normal">{g.label}</span>,
                    figure: g.amounts,
                  })),
                  {
                    label: 'FX gains and losses',
                    hint: 'Where payments landed vs the market rate',
                    figure: o.fxGainLoss,
                    tone: gainLossTone,
                  },
                ]}
              />
            </Section>

            <div className="grid gap-10 md:grid-cols-2">
              <Section id="clients-heading" title="Revenue by client">
                <RevenueByClient overview={o} />
              </Section>
              <Section id="projects-heading" title="Revenue by project">
                <RevenueByProject overview={o} />
              </Section>
            </div>
            <Section id="income-heading" title="Monthly income">
              <MonthlyIncome overview={o} />
            </Section>
          </>
        )}

        {s && s.draftCount > 0 && (
          <p className="text-[13px]">
            <Link to="/invoices" search={{ status: 'draft' }} className="text-accent hover:underline">
              {s.draftCount} {s.draftCount === 1 ? 'draft is' : 'drafts are'} waiting to be issued
            </Link>
          </p>
        )}

        <Section
          id="recent-heading"
          title="Recent invoices"
          aside={
            items && items.length > 0 ? (
              <Link to="/invoices" className="text-[13px] text-accent hover:underline">
                All invoices
              </Link>
            ) : undefined
          }
        >
          {recent.isError ? (
            <FormError>Recent invoices could not be loaded: {errorMessage(recent.error)}</FormError>
          ) : items && items.length === 0 ? (
            <EmptyState
              title="No invoices yet"
              action={
                <Link to="/invoices/new" className={buttonVariants({ variant: 'primary' })}>
                  <Plus className="size-3.5" /> New invoice
                </Link>
              }
            >
              Outstanding, overdue and collected totals appear here once you issue invoices.
            </EmptyState>
          ) : items ? (
            <div className="overflow-x-auto rounded-lg border border-line bg-panel">
              <Table>
                <tbody>
                  {items.map((inv) => (
                    <tr key={inv.id} className="hover:bg-ink/3">
                      <Td className="w-36 font-medium">
                        <Link
                          to="/invoices/$invoiceId"
                          params={{ invoiceId: inv.id }}
                          className={inv.number ? 'hover:underline' : 'text-ink-muted hover:underline'}
                        >
                          {inv.number ?? 'Draft'}
                        </Link>
                      </Td>
                      <Td>{inv.clientName}</Td>
                      <Td className="text-ink-muted">{inv.dueDate ? `Due ${formatDate(inv.dueDate)}` : ''}</Td>
                      <Td className="text-right tabular-nums">{formatMoney(inv.total, inv.currency)}</Td>
                      <Td className="w-28">
                        <StatusBadge status={inv.displayStatus} />
                      </Td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            </div>
          ) : null}
        </Section>

        <dl className="grid max-w-sm grid-cols-[auto_1fr] gap-x-6 gap-y-1 border-t border-line pt-4 text-[12px] text-ink-muted">
          <dt>Server</dt>
          <dd>{health.isError ? 'Not reachable' : h ? (h.status === 'ok' ? 'Running' : 'Degraded') : 'Checking…'}</dd>
          <dt>Version</dt>
          <dd>{h?.version ?? '—'}</dd>
        </dl>
      </PageBody>
    </>
  );
}
