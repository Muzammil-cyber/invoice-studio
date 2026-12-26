import {
  type Expense,
  getExportExpensesCsvUrl,
  type ListExpensesBilled,
  listExpenses,
  useListBusinessProfiles,
} from '@invoice-studio/api-client';
import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query';
import { createFileRoute, Link } from '@tanstack/react-router';
import { Paperclip, Plus, Receipt } from 'lucide-react';
import { useState } from 'react';
import { z } from 'zod';
import { Button, buttonVariants, Segmented } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Badge, EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { CategorizeExpensesButton } from '@/features/ai/expense-categories';
import { CsvLink } from '@/features/export/csv-link';
import { BillExpensesDialog, ExpenseDialog, NewExpenseDialog } from '@/features/work/expenses';
import { Loading } from '@/features/work/shared';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';

const filters = ['all', 'unbilled', 'billed'] as const;

export const Route = createFileRoute('/expenses')({
  validateSearch: z.object({ show: z.enum(filters).optional().catch(undefined) }),
  component: ExpensesPage,
});

function ExpensesPage() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const show = search.show ?? 'all';
  const billed: ListExpensesBilled | undefined = show === 'all' ? undefined : show;
  const profiles = useListBusinessProfiles();
  const defaultCurrency =
    (profiles.data ? unwrap(profiles.data) : []).find((p) => p.isDefault)?.defaultCurrency ?? 'USD';
  const [adding, setAdding] = useState(false);
  const [open, setOpen] = useState<Expense | null>(null);
  const [selected, setSelected] = useState<Record<string, Expense>>({});
  const [billing, setBilling] = useState(false);

  const list = useInfiniteQuery({
    queryKey: ['/api/v1/expenses', 'list', billed],
    queryFn: async ({ pageParam, signal }) =>
      unwrap(await listExpenses({ billed, cursor: pageParam, limit: 50 }, { signal })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor || undefined,
    placeholderData: keepPreviousData,
  });
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const totals = list.data?.pages[0]?.totals ?? [];
  const chosen = Object.values(selected);

  return (
    <>
      <PageHeader
        title="Expenses"
        description="What you spend, with receipts. Billable expenses can be passed on to a client on an invoice."
        actions={
          <>
            <CategorizeExpensesButton />
            <CsvLink path={getExportExpensesCsvUrl()} filters={{ billed }} />
            <Button disabled={chosen.length === 0} onClick={() => setBilling(true)}>
              <Receipt className="size-3.5" aria-hidden /> Add to invoice
              {chosen.length > 0 && ` (${chosen.length})`}
            </Button>
            <Button variant="primary" onClick={() => setAdding(true)}>
              <Plus className="size-3.5" aria-hidden /> Add expense
            </Button>
          </>
        }
      />
      <PageBody className="grid gap-5">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <Segmented
            label="Show"
            value={show}
            options={[
              { value: 'all', label: 'All' },
              { value: 'unbilled', label: 'Billable, not invoiced' },
              { value: 'billed', label: 'Invoiced' },
            ]}
            onChange={(v) => {
              setSelected({});
              void navigate({ search: { show: v === 'all' ? undefined : v }, replace: true });
            }}
          />
          <section aria-label="Expense totals" className="text-right text-[13px] tabular-nums">
            {totals.map((t) => (
              <div key={t.currency}>
                <strong>{formatMoney(t.total, t.currency)}</strong>
                <span className="text-ink-muted"> · {formatMoney(t.unbilledAmount, t.currency)} not invoiced</span>
              </div>
            ))}
          </section>
        </div>
        {list.isError && <FormError>Expenses couldn't be loaded: {errorMessage(list.error)}</FormError>}
        {list.isPending ? (
          <Loading label="Loading expenses…" />
        ) : items.length === 0 ? (
          <EmptyState
            title={show === 'all' ? 'Record your first expense' : 'Nothing here'}
            action={
              show === 'all' && (
                <Button variant="primary" onClick={() => setAdding(true)}>
                  Add expense
                </Button>
              )
            }
          >
            Keep receipts for software, travel and anything else you pay for. Mark an expense billable to pass it on to
            a client.
          </EmptyState>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-line bg-panel">
            <Table aria-label="Expenses">
              <thead>
                <tr>
                  <Th className="w-8">
                    <span className="sr-only">Choose</span>
                  </Th>
                  <Th>Date</Th>
                  <Th>Paid to</Th>
                  <Th>Category</Th>
                  <Th>For</Th>
                  <Th className="text-right">Amount</Th>
                  <Th>Billing</Th>
                </tr>
              </thead>
              <tbody>
                {items.map((e) => {
                  const billable = e.billable && !e.billed;
                  const label = e.vendor || e.description;
                  return (
                    <tr key={e.id} className="hover:bg-ink/3">
                      <Td>
                        {billable && (
                          <input
                            type="checkbox"
                            aria-label={`Choose ${label}`}
                            checked={!!selected[e.id]}
                            onChange={(ev) =>
                              setSelected((s) => {
                                const next = { ...s };
                                if (ev.target.checked) next[e.id] = e;
                                else delete next[e.id];
                                return next;
                              })
                            }
                          />
                        )}
                      </Td>
                      <Td className="whitespace-nowrap">{formatDate(e.date)}</Td>
                      <Td>
                        <button
                          type="button"
                          className="text-left font-medium hover:text-accent hover:underline"
                          onClick={() => setOpen(e)}
                        >
                          {label}
                        </button>
                        {e.receipts.length > 0 && (
                          <Paperclip
                            className="ml-1.5 inline size-3 text-ink-muted"
                            aria-label={`${e.receipts.length} receipt`}
                          />
                        )}
                        {e.vendor && e.description && <div className="text-[12px] text-ink-muted">{e.description}</div>}
                      </Td>
                      <Td>{e.category || <span className="text-ink-muted">—</span>}</Td>
                      <Td>
                        {e.projectId ? (
                          <Link
                            to="/projects/$projectId"
                            params={{ projectId: e.projectId }}
                            className="hover:text-accent hover:underline"
                          >
                            {e.projectName}
                          </Link>
                        ) : (
                          e.clientName || <span className="text-ink-muted">—</span>
                        )}
                      </Td>
                      <Td className="text-right tabular-nums">{formatMoney(e.amount, e.currency)}</Td>
                      <Td>
                        {!e.billable ? (
                          <span className="text-[12px] text-ink-muted">Not billable</span>
                        ) : e.billed && e.invoiceId ? (
                          <Link
                            to="/invoices/$invoiceId"
                            params={{ invoiceId: e.invoiceId }}
                            className="text-[12px] text-accent hover:underline"
                          >
                            Billed · {e.invoiceNumber ?? 'draft invoice'}
                          </Link>
                        ) : (
                          <Badge tone="warn">Unbilled</Badge>
                        )}
                      </Td>
                    </tr>
                  );
                })}
              </tbody>
            </Table>
          </div>
        )}
        {list.hasNextPage && (
          <div>
            <button
              type="button"
              className={buttonVariants()}
              onClick={() => list.fetchNextPage()}
              disabled={list.isFetchingNextPage}
            >
              {list.isFetchingNextPage ? 'Loading…' : 'Load more'}
            </button>
          </div>
        )}
      </PageBody>
      {adding && <NewExpenseDialog open currency={defaultCurrency} onClose={() => setAdding(false)} />}
      {open && <ExpenseDialog expense={open} onClose={() => setOpen(null)} />}
      {billing && chosen.length > 0 && (
        <BillExpensesDialog
          expenses={chosen}
          onClose={() => {
            setBilling(false);
            setSelected({});
          }}
        />
      )}
    </>
  );
}
