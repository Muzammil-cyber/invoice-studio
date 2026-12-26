import { getExportPaymentsCsvUrl, type Payment, useListCurrencies } from '@invoice-studio/api-client';
import { Link, useNavigate } from '@tanstack/react-router';
import { LoaderCircle, Plus } from 'lucide-react';
import { useState } from 'react';
import { Button, Field, Select, Switch } from '@/components/ui/controls';
import { FormError, TextInput } from '@/components/ui/form';
import { Badge, EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { RowLink, Table, Td, Th } from '@/components/ui/table';
import { CsvLink } from '@/features/export/csv-link';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { isZero, statusLabels } from './model';
import { useClientOptions, usePaymentPages } from './queries';
import { RecordPaymentDialog } from './record-payment-dialog';

export type PaymentFilters = {
  client?: string;
  currency?: string;
  from?: string;
  to?: string;
  voided?: boolean;
};

export function PaymentsList({
  filters,
  onFilters,
}: {
  filters: PaymentFilters;
  onFilters: (f: PaymentFilters) => void;
}) {
  const navigate = useNavigate();
  const [recording, setRecording] = useState(false);
  const clients = useClientOptions();
  const currencies = useListCurrencies();
  const query = {
    clientId: filters.client,
    currency: filters.currency,
    from: filters.from,
    to: filters.to,
    includeVoided: filters.voided || undefined,
  };
  const pages = usePaymentPages(query);
  const rows = pages.data?.pages.flatMap((p) => p.items) ?? [];
  const filtered = Object.values(filters).some(Boolean);
  const set = (patch: PaymentFilters) => onFilters({ ...filters, ...patch });

  return (
    <>
      <PageHeader
        title="Payments"
        description="Money received from clients. Anything not applied to an invoice stays as the client's credit."
        actions={
          <>
            <CsvLink path={getExportPaymentsCsvUrl()} filters={query} />
            <Button variant="primary" onClick={() => setRecording(true)}>
              <Plus className="size-3.5" aria-hidden />
              Record payment
            </Button>
          </>
        }
      />
      <PageBody className="grid gap-5">
        <div className="flex flex-wrap items-end gap-3 text-[13px]">
          <Field label="Client">
            <Select
              className="w-52"
              value={filters.client ?? ''}
              onChange={(e) => set({ client: e.target.value || undefined })}
            >
              <option value="">All clients</option>
              {(clients.data ?? []).map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Currency">
            <Select
              className="w-28"
              value={filters.currency ?? ''}
              onChange={(e) => set({ currency: e.target.value || undefined })}
            >
              <option value="">All</option>
              {(currencies.data ? unwrap(currencies.data) : []).map((c) => (
                <option key={c.code} value={c.code}>
                  {c.code}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Received from">
            <TextInput
              type="date"
              className="w-40"
              value={filters.from ?? ''}
              onChange={(e) => set({ from: e.target.value || undefined })}
            />
          </Field>
          <Field label="To">
            <TextInput
              type="date"
              className="w-40"
              value={filters.to ?? ''}
              onChange={(e) => set({ to: e.target.value || undefined })}
            />
          </Field>
          <div className="h-8 content-center">
            <Switch label="Show voided" checked={!!filters.voided} onChange={(v) => set({ voided: v || undefined })} />
          </div>
          {filtered && (
            <Button variant="ghost" onClick={() => onFilters({})}>
              Clear filters
            </Button>
          )}
        </div>

        {pages.isPending ? (
          <p className="text-[13px] text-ink-muted">Loading payments…</p>
        ) : pages.isError ? (
          <FormError>Payments could not be loaded: {errorMessage(pages.error)}</FormError>
        ) : rows.length === 0 ? (
          filtered ? (
            <EmptyState title="No payments match these filters">Change or clear the filters to see more.</EmptyState>
          ) : (
            <EmptyState
              title="No payments yet"
              action={
                <Button variant="primary" onClick={() => setRecording(true)}>
                  Record payment
                </Button>
              }
            >
              Record money as it arrives. Apply it to issued invoices, and anything left over becomes the client's
              credit for later invoices.
            </EmptyState>
          )
        ) : (
          <div className="overflow-x-auto">
            <Table>
              <thead>
                <tr>
                  <Th>Received</Th>
                  <Th>Client</Th>
                  <Th>Method</Th>
                  <Th>Reference</Th>
                  <Th className="text-right">Amount</Th>
                  <Th className="text-right">Applied</Th>
                  <Th className="text-right">Credit left</Th>
                  <Th>Status</Th>
                </tr>
              </thead>
              <tbody>
                {rows.map((p) => (
                  <PaymentRow
                    key={p.id}
                    p={p}
                    onOpen={() => navigate({ to: '/payments/$paymentId', params: { paymentId: p.id } })}
                  />
                ))}
              </tbody>
            </Table>
          </div>
        )}

        {pages.hasNextPage && (
          <div>
            <Button onClick={() => pages.fetchNextPage()} disabled={pages.isFetchingNextPage}>
              {pages.isFetchingNextPage && <LoaderCircle className="size-3.5 animate-spin" aria-hidden />}
              Show more
            </Button>
          </div>
        )}
      </PageBody>

      <RecordPaymentDialog
        open={recording}
        onClose={() => setRecording(false)}
        onRecorded={(p) => navigate({ to: '/payments/$paymentId', params: { paymentId: p.id } })}
      />
    </>
  );
}

function PaymentRow({ p, onOpen }: { p: Payment; onOpen: () => void }) {
  const s = statusLabels[p.status] ?? { label: p.status, tone: 'neutral' as const };
  const voided = p.status === 'voided';
  return (
    <RowLink onClick={onOpen} className={voided ? 'text-ink-muted' : undefined}>
      <Td className="whitespace-nowrap">
        <Link
          to="/payments/$paymentId"
          params={{ paymentId: p.id }}
          className="hover:underline"
          onClick={(e) => e.stopPropagation()}
        >
          {formatDate(p.receivedOn)}
        </Link>
      </Td>
      <Td>{p.clientName}</Td>
      <Td>{p.method || <span className="text-ink-muted">—</span>}</Td>
      <Td className="max-w-48 truncate">{p.reference || <span className="text-ink-muted">—</span>}</Td>
      <Td className={voided ? 'text-right tabular-nums line-through' : 'text-right tabular-nums font-medium'}>
        {formatMoney(p.amount, p.currency)}
      </Td>
      <Td className="text-right tabular-nums">{voided ? '—' : formatMoney(p.allocated, p.currency)}</Td>
      <Td className="text-right tabular-nums">
        {voided || isZero(p.unallocated) ? (
          <span className="text-ink-muted">—</span>
        ) : (
          formatMoney(p.unallocated, p.currency)
        )}
      </Td>
      <Td>
        <Badge tone={s.tone}>{s.label}</Badge>
      </Td>
    </RowLink>
  );
}
