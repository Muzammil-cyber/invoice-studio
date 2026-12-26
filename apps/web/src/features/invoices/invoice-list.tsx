import {
  getExportInvoicesCsvUrl,
  type InvoiceCurrencyTotals,
  type InvoiceListResult,
  type ListInvoicesParams,
  listInvoices,
} from '@invoice-studio/api-client';
import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { LoaderCircle, Plus, Repeat, Search } from 'lucide-react';
import { useEffect, useState } from 'react';
import { Button, buttonVariants, Select } from '@/components/ui/controls';
import { FormError, TextInput } from '@/components/ui/form';
import { EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { RowLink, Table, Td, Th } from '@/components/ui/table';
import { CsvLink } from '@/features/export/csv-link';
import { DraftsToReview } from '@/features/recurring/drafts-to-review';
import { errorMessage, unwrap } from '@/lib/api';
import { cn } from '@/lib/cn';
import { formatDate, formatMoney } from '@/lib/format';
import { useDebounced } from '@/lib/use-debounced';
import { useClientOptions } from './pickers';
import { StatusBadge } from './status';

export type ListTab = 'all' | 'draft' | 'unpaid' | 'overdue' | 'paid' | 'void';
export type ListSearch = { status?: ListTab; client?: string; q?: string };

const tabs: { value: ListTab; label: string }[] = [
  { value: 'all', label: 'All' },
  { value: 'draft', label: 'Drafts' },
  { value: 'unpaid', label: 'Unpaid' },
  { value: 'overdue', label: 'Overdue' },
  { value: 'paid', label: 'Paid' },
  { value: 'void', label: 'Void' },
];

/** The list request for the page's search params. */
export function listParams(s: ListSearch): ListInvoicesParams {
  const p: ListInvoicesParams = { limit: 50 };
  if (s.status && s.status !== 'all') p.status = s.status;
  if (s.client) p.client = s.client;
  if (s.q?.trim()) p.q = s.q.trim();
  return p;
}

export function InvoiceList({ search, onSearch }: { search: ListSearch; onSearch: (s: Partial<ListSearch>) => void }) {
  const navigate = useNavigate();
  const clients = useClientOptions();
  const [text, setText] = useState(search.q ?? '');
  const q = useDebounced(text, 300);
  useEffect(() => {
    if ((search.q ?? '') !== q) onSearch({ q: q || undefined });
  }, [q, search.q, onSearch]);

  const params = listParams(search);
  const list = useInfiniteQuery({
    queryKey: ['/api/v1/invoices', 'infinite', params],
    queryFn: async ({ pageParam, signal }): Promise<InvoiceListResult> =>
      unwrap(await listInvoices({ ...params, cursor: pageParam }, { signal })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    placeholderData: keepPreviousData,
  });
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const totals = list.data?.pages[0]?.totals ?? [];
  const active = search.status ?? 'all';
  const filtered = active !== 'all' || !!search.client || !!search.q;

  return (
    <>
      <PageHeader
        title="Invoices"
        actions={
          <>
            <Link to="/invoices/recurring" className={buttonVariants({})}>
              <Repeat className="size-3.5" aria-hidden /> Recurring
            </Link>
            <CsvLink
              path={getExportInvoicesCsvUrl()}
              filters={{ status: params.status, client: params.client, q: params.q }}
            />
            <Link
              to="/invoices/new"
              search={search.client ? { client: search.client } : {}}
              className={buttonVariants({ variant: 'primary' })}
            >
              <Plus className="size-3.5" /> New invoice
            </Link>
          </>
        }
      />
      <PageBody className="grid gap-5">
        <DraftsToReview />
        <div className="flex flex-wrap items-center gap-3">
          <nav aria-label="Filter by status" className="flex rounded-md border border-line bg-panel p-0.5">
            {tabs.map((t) => (
              <button
                key={t.value}
                type="button"
                aria-pressed={active === t.value}
                onClick={() => onSearch({ status: t.value === 'all' ? undefined : t.value })}
                className={cn(
                  'h-7 rounded px-3 text-[13px] font-medium text-ink-muted',
                  active === t.value ? 'bg-ink text-chrome' : 'hover:text-ink',
                )}
              >
                {t.label}
              </button>
            ))}
          </nav>
          <Select
            aria-label="Client"
            className="w-48"
            value={search.client ?? ''}
            onChange={(e) => onSearch({ client: e.target.value || undefined })}
          >
            <option value="">All clients</option>
            {search.client && !clients.data?.some((c) => c.id === search.client) && (
              <option value={search.client}>Selected client</option>
            )}
            {clients.data?.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </Select>
          <div className="relative w-64">
            <Search className="pointer-events-none absolute top-2 left-2.5 size-4 text-ink-muted" />
            <TextInput
              type="search"
              aria-label="Search invoices"
              placeholder="Number, client or title"
              className="pl-8"
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
          </div>
          {list.isFetching && !list.isFetchingNextPage && (
            <LoaderCircle aria-label="Loading" className="size-4 animate-spin text-ink-muted" />
          )}
        </div>

        <CurrencyTotals totals={totals} />

        {list.isError ? (
          <FormError>Invoices could not be loaded: {errorMessage(list.error)}</FormError>
        ) : list.data && items.length === 0 ? (
          filtered ? (
            <EmptyState title="No invoices match">
              Try another status, client or search. Clear the filters to see every invoice.
            </EmptyState>
          ) : (
            <EmptyState
              title="No invoices yet"
              action={
                <Link to="/invoices/new" className={buttonVariants({ variant: 'primary' })}>
                  <Plus className="size-3.5" /> New invoice
                </Link>
              }
            >
              Create a draft, check it on the page, then issue it when it's ready to send.
            </EmptyState>
          )
        ) : (
          <div className="overflow-x-auto rounded-lg border border-line bg-panel">
            <Table>
              <thead>
                <tr>
                  <Th>Number</Th>
                  <Th>Client</Th>
                  <Th>Issued</Th>
                  <Th>Due</Th>
                  <Th className="text-right">Total</Th>
                  <Th className="text-right">Balance</Th>
                  <Th>Status</Th>
                </tr>
              </thead>
              <tbody>
                {items.map((inv) => (
                  <RowLink
                    key={inv.id}
                    onClick={() => void navigate({ to: '/invoices/$invoiceId', params: { invoiceId: inv.id } })}
                  >
                    <Td className="font-medium">
                      <Link
                        to="/invoices/$invoiceId"
                        params={{ invoiceId: inv.id }}
                        onClick={(e) => e.stopPropagation()}
                        className={inv.number ? '' : 'text-ink-muted'}
                      >
                        {inv.number ?? 'Draft'}
                      </Link>
                    </Td>
                    <Td>{inv.clientName}</Td>
                    <Td className="text-ink-muted">{formatDate(inv.issueDate)}</Td>
                    <Td className="text-ink-muted">{formatDate(inv.dueDate)}</Td>
                    <Td className="text-right tabular-nums">{formatMoney(inv.total, inv.currency)}</Td>
                    <Td className={cn('text-right tabular-nums', inv.status !== 'issued' && 'text-ink-muted')}>
                      {inv.status === 'issued' ? formatMoney(inv.balance, inv.currency) : '—'}
                    </Td>
                    <Td>
                      <StatusBadge status={inv.displayStatus} />
                    </Td>
                  </RowLink>
                ))}
              </tbody>
            </Table>
          </div>
        )}
        {list.hasNextPage && (
          <div>
            <Button onClick={() => void list.fetchNextPage()} disabled={list.isFetchingNextPage}>
              {list.isFetchingNextPage ? 'Loading…' : 'Show more'}
            </Button>
          </div>
        )}
      </PageBody>
    </>
  );
}

/** Outstanding and overdue per currency, never added across currencies. */
function CurrencyTotals({ totals }: { totals: InvoiceCurrencyTotals[] }) {
  const open = totals.filter((t) => Number(t.outstanding) > 0);
  if (!open.length) return null;
  return (
    <dl className="flex flex-wrap gap-x-10 gap-y-3">
      {open.map((t) => (
        <div key={t.currency} className="grid gap-0.5">
          <dt className="text-[12px] text-ink-muted">Outstanding in {t.currency}</dt>
          <dd className="text-[18px] font-semibold tabular-nums">
            {formatMoney(t.outstanding, t.currency)}
            {Number(t.overdue) > 0 && (
              <span className="ml-2 text-[13px] font-medium text-danger">
                {formatMoney(t.overdue, t.currency)} overdue
              </span>
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}
