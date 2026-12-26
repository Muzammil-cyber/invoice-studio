import { useGetHealth, useGetInvoiceSummary, useListInvoices } from '@invoice-studio/api-client';
import { createFileRoute, Link } from '@tanstack/react-router';
import { Plus } from 'lucide-react';
import { buttonVariants } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { StatusBadge } from '@/features/invoices/status';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';

export const Route = createFileRoute('/')({ component: Dashboard });

const monthName = (ym: string) => {
  const [y, m] = ym.split('-').map(Number);
  return new Intl.DateTimeFormat(undefined, { month: 'long' }).format(new Date(y ?? 1970, (m ?? 1) - 1, 1));
};

function Dashboard() {
  const summary = useGetInvoiceSummary();
  const recent = useListInvoices({ limit: 6 });
  const health = useGetHealth();
  const s = summary.data ? unwrap(summary.data) : undefined;
  const items = recent.data ? unwrap(recent.data).items : undefined;
  const h = health.data ? unwrap(health.data) : undefined;
  const month = s ? monthName(s.month) : '';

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
        {summary.isError && <FormError>Figures could not be loaded: {errorMessage(summary.error)}</FormError>}

        {s && s.currencies.length > 0 && (
          <section aria-labelledby="money-heading" className="grid gap-3">
            <h2 id="money-heading" className="text-[14px] font-semibold">
              Money by currency
            </h2>
            <p className="text-[13px] text-ink-muted">
              Each currency is shown on its own; amounts in different currencies are never added together.
            </p>
            <div className="overflow-x-auto rounded-lg border border-line bg-panel">
              <Table>
                <thead>
                  <tr>
                    <Th>Currency</Th>
                    <Th className="text-right">Outstanding</Th>
                    <Th className="text-right">Overdue</Th>
                    <Th className="text-right">Invoiced in {month}</Th>
                    <Th className="text-right">Collected in {month}</Th>
                  </tr>
                </thead>
                <tbody>
                  {s.currencies.map((c) => (
                    <tr key={c.currency}>
                      <Td className="font-medium">{c.currency}</Td>
                      <Td className="text-right tabular-nums">
                        <Link
                          to="/invoices"
                          search={{ status: 'unpaid' }}
                          className="text-[15px] font-semibold hover:underline"
                        >
                          {formatMoney(c.outstanding, c.currency)}
                        </Link>
                        <div className="text-[12px] text-ink-muted">
                          {c.outstandingCount} {c.outstandingCount === 1 ? 'invoice' : 'invoices'}
                        </div>
                      </Td>
                      <Td className="text-right tabular-nums">
                        {c.overdueCount > 0 ? (
                          <Link
                            to="/invoices"
                            search={{ status: 'overdue' }}
                            className="text-[15px] font-semibold text-danger hover:underline"
                          >
                            {formatMoney(c.overdue, c.currency)}
                          </Link>
                        ) : (
                          <span className="text-ink-muted">Nothing overdue</span>
                        )}
                        {c.overdueCount > 0 && (
                          <div className="text-[12px] text-ink-muted">
                            {c.overdueCount} {c.overdueCount === 1 ? 'invoice' : 'invoices'}
                          </div>
                        )}
                      </Td>
                      <Td className="text-right tabular-nums">
                        {formatMoney(c.issuedThisMonth, c.currency)}
                        <div className="text-[12px] text-ink-muted">{c.issuedThisMonthCount} issued</div>
                      </Td>
                      <Td className="text-right tabular-nums">{formatMoney(c.collectedThisMonth, c.currency)}</Td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            </div>
          </section>
        )}

        {s && s.draftCount > 0 && (
          <p className="text-[13px]">
            <Link to="/invoices" search={{ status: 'draft' }} className="text-accent hover:underline">
              {s.draftCount} {s.draftCount === 1 ? 'draft is' : 'drafts are'} waiting to be issued
            </Link>
          </p>
        )}

        <section aria-labelledby="recent-heading" className="grid gap-3">
          <div className="flex items-baseline justify-between">
            <h2 id="recent-heading" className="text-[14px] font-semibold">
              Recent invoices
            </h2>
            {items && items.length > 0 && (
              <Link to="/invoices" className="text-[13px] text-accent hover:underline">
                All invoices
              </Link>
            )}
          </div>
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
        </section>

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
