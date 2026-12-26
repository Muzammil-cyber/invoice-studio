import { type ListEstimatesStatus, listEstimates } from '@invoice-studio/api-client';
import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query';
import { createFileRoute, Link } from '@tanstack/react-router';
import { Plus } from 'lucide-react';
import { z } from 'zod';
import { buttonVariants, Segmented } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { EstimateStatusBadge, Loading } from '@/features/work/shared';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';

const tabs = ['all', 'draft', 'sent', 'accepted', 'declined', 'expired'] as const;

export const Route = createFileRoute('/estimates/')({
  validateSearch: z.object({ status: z.enum(tabs).optional().catch(undefined) }),
  component: EstimatesPage,
});

function EstimatesPage() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const tab = search.status ?? 'all';
  const status: ListEstimatesStatus | undefined = tab === 'all' ? undefined : tab;
  const list = useInfiniteQuery({
    queryKey: ['/api/v1/estimates', 'list', status],
    queryFn: async ({ pageParam, signal }) =>
      unwrap(await listEstimates({ status, cursor: pageParam, limit: 50 }, { signal })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor || undefined,
    placeholderData: keepPreviousData,
  });
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];

  return (
    <>
      <PageHeader
        title="Estimates"
        description="Quotes for clients. Once accepted, an estimate becomes an invoice draft in one step."
        actions={
          <Link to="/estimates/new" className={buttonVariants({ variant: 'primary' })}>
            <Plus className="size-3.5" aria-hidden /> New estimate
          </Link>
        }
      />
      <PageBody className="grid gap-5">
        <Segmented
          label="Status"
          value={tab}
          options={tabs.map((t) => ({ value: t, label: t[0]?.toUpperCase() + t.slice(1) }))}
          onChange={(v) => void navigate({ search: { status: v === 'all' ? undefined : v }, replace: true })}
        />
        {list.isError && <FormError>Estimates couldn't be loaded: {errorMessage(list.error)}</FormError>}
        {list.isPending ? (
          <Loading label="Loading estimates…" />
        ) : items.length === 0 ? (
          <EmptyState
            title={tab === 'all' ? 'Write your first estimate' : 'No estimates here'}
            action={
              tab === 'all' && (
                <Link to="/estimates/new" className={buttonVariants({ variant: 'primary' })}>
                  New estimate
                </Link>
              )
            }
          >
            An estimate prices the work before you start. It has its own numbers (EST-…) and prints with your design.
          </EmptyState>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-line bg-panel">
            <Table aria-label="Estimates">
              <thead>
                <tr>
                  <Th>Number</Th>
                  <Th>Client</Th>
                  <Th>Status</Th>
                  <Th>Valid until</Th>
                  <Th className="text-right">Total</Th>
                </tr>
              </thead>
              <tbody>
                {items.map((e) => (
                  <tr key={e.id} className="hover:bg-ink/3">
                    <Td className="font-medium">
                      <Link
                        to="/estimates/$estimateId"
                        params={{ estimateId: e.id }}
                        className="hover:text-accent hover:underline"
                      >
                        {e.number}
                      </Link>
                      {e.title !== 'Estimate' && <div className="text-[12px] text-ink-muted">{e.title}</div>}
                    </Td>
                    <Td>
                      {e.clientName}
                      {e.projectName && <div className="text-[12px] text-ink-muted">{e.projectName}</div>}
                    </Td>
                    <Td>
                      <EstimateStatusBadge status={e.displayStatus} />
                      {e.convertedInvoiceId && <span className="ml-2 text-[12px] text-ink-muted">Invoiced</span>}
                    </Td>
                    <Td>{formatDate(e.validUntil)}</Td>
                    <Td className="text-right tabular-nums">{formatMoney(e.total, e.currency)}</Td>
                  </tr>
                ))}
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
    </>
  );
}
