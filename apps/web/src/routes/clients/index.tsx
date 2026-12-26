import { getExportClientsCsvUrl, type ListClientsParams, listClients } from '@invoice-studio/api-client';
import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query';
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router';
import { LoaderCircle, Plus, Search, Upload } from 'lucide-react';
import { useEffect, useState } from 'react';
import { z } from 'zod';
import { buttonVariants, Switch } from '@/components/ui/controls';
import { FormError, TextInput } from '@/components/ui/form';
import { Badge, EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { Balances } from '@/features/clients/balances';
import { countryName } from '@/features/clients/countries';
import { clientListKey } from '@/features/clients/queries';
import { CsvLink } from '@/features/export/csv-link';
import { errorMessage, unwrap } from '@/lib/api';
import { useDebounced } from '@/lib/use-debounced';

export const Route = createFileRoute('/clients/')({
  validateSearch: z.object({ q: z.string().optional(), archived: z.boolean().optional() }),
  component: ClientsPage,
});

const PAGE_SIZE = 50;

function ClientsPage() {
  const search = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });
  const [text, setText] = useState(search.q ?? '');
  const q = useDebounced(text.trim(), 250);
  const archived = search.archived ?? false;

  // Keep the search in the URL so back and reload return to the same list.
  useEffect(() => {
    if ((search.q ?? '') !== q) navigate({ search: (s) => ({ ...s, q: q || undefined }), replace: true });
  }, [q, search.q, navigate]);

  const params: ListClientsParams = { q: q || undefined, archived: archived ? 'only' : 'exclude', limit: PAGE_SIZE };
  const list = useInfiniteQuery({
    queryKey: clientListKey(params),
    queryFn: async ({ pageParam, signal }) => unwrap(await listClients({ ...params, cursor: pageParam }, { signal })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor || undefined,
    placeholderData: keepPreviousData,
  });
  const clients = list.data?.pages.flatMap((p) => p.items) ?? [];
  const firstLoad = list.isPending;
  const nothingYet = !firstLoad && clients.length === 0 && !q && !archived;

  return (
    <>
      <PageHeader
        title="Clients"
        description="Everyone you bill, with what they still owe you and any credit they hold."
        actions={
          <>
            <CsvLink path={getExportClientsCsvUrl()} filters={{ q: params.q, archived: params.archived }} />
            <Link to="/clients/import" className={buttonVariants()}>
              <Upload className="size-3.5" aria-hidden />
              Import CSV
            </Link>
            <Link to="/clients/new" className={buttonVariants({ variant: 'primary' })}>
              <Plus className="size-3.5" aria-hidden />
              Add client
            </Link>
          </>
        }
      />
      <PageBody className="grid gap-5">
        {!nothingYet && (
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div className="relative w-full max-w-xs">
              <Search
                className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-ink-muted"
                aria-hidden
              />
              <TextInput
                type="search"
                value={text}
                onChange={(e) => setText(e.target.value)}
                placeholder="Search name, contact or email"
                aria-label="Search clients"
                className="pl-8"
              />
            </div>
            <div className="w-44">
              <Switch
                label="Show archived"
                checked={archived}
                onChange={(v) => navigate({ search: (s) => ({ ...s, archived: v || undefined }), replace: true })}
              />
            </div>
          </div>
        )}

        {list.isError && <FormError>Clients couldn't be loaded: {errorMessage(list.error)}</FormError>}

        {firstLoad ? (
          <p className="flex items-center gap-2 text-[13px] text-ink-muted">
            <LoaderCircle className="size-4 animate-spin" aria-hidden /> Loading clients…
          </p>
        ) : nothingYet ? (
          <EmptyState
            title="Add your first client"
            action={
              <div className="flex gap-2">
                <Link to="/clients/new" className={buttonVariants({ variant: 'primary' })}>
                  Add client
                </Link>
                <Link to="/clients/import" className={buttonVariants()}>
                  Import from a CSV file
                </Link>
              </div>
            }
          >
            Clients are the people and companies you invoice. Add one by hand, or bring your list over from a
            spreadsheet or another invoicing app.
          </EmptyState>
        ) : clients.length === 0 ? (
          <p className="text-[13px] text-ink-muted">
            {q
              ? `No ${archived ? 'archived ' : ''}clients match “${q}”. Check the spelling or search for part of the name.`
              : 'No archived clients. Clients you archive are kept here with their invoices and payments.'}
          </p>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-line bg-panel">
            <Table className={list.isPlaceholderData ? 'opacity-60' : undefined}>
              <thead>
                <tr>
                  <Th>Name</Th>
                  <Th>Contact</Th>
                  <Th>Country</Th>
                  <Th className="text-right">Outstanding</Th>
                  <Th className="text-right">Credit</Th>
                </tr>
              </thead>
              <tbody>
                {clients.map((c) => (
                  <tr key={c.id} className="hover:bg-ink/3">
                    <Td className="font-medium">
                      <Link
                        to="/clients/$clientId"
                        params={{ clientId: c.id }}
                        className="hover:text-accent hover:underline"
                      >
                        {c.name}
                      </Link>
                      {c.archivedAt && (
                        <span className="ml-2">
                          <Badge>Archived</Badge>
                        </span>
                      )}
                    </Td>
                    <Td>
                      <div>{c.contactName || <span className="text-ink-muted">—</span>}</div>
                      {c.email && <div className="text-[12px] text-ink-muted">{c.email}</div>}
                    </Td>
                    <Td>{c.country ? countryName(c.country) : <span className="text-ink-muted">—</span>}</Td>
                    <Td className="text-right">
                      <Balances amounts={c.outstanding} />
                    </Td>
                    <Td className="text-right">
                      <Balances amounts={c.credit} />
                    </Td>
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
