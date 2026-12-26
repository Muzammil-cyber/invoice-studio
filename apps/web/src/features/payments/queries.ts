import {
  getListPaymentsQueryKey,
  type ListPaymentsParams,
  listClients,
  listPayments,
  type PaymentDetail,
  type PaymentInput,
  recordPayment,
} from '@invoice-studio/api-client';
import { keepPreviousData, useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { useCallback } from 'react';
import { unwrap } from '@/lib/api';
import { useDebounced } from '@/lib/use-debounced';

/**
 * Refreshes everything a payment change can affect: payments, invoices (their
 * amount paid and balance) and client credit.
 */
export function useRefreshAfterPayment() {
  const qc = useQueryClient();
  return useCallback(
    () =>
      qc.invalidateQueries({
        predicate: (q) => {
          const k = q.queryKey[0];
          return (
            (typeof k === 'string' && /^\/api\/v1\/(payments|invoices|clients)/.test(k)) || k === 'payment-preview'
          );
        },
      }),
    [qc],
  );
}

/**
 * Asks the server what a payment would do (dryRun), so the dialog can say how
 * much is applied and how much becomes credit without calculating anything.
 */
export function usePaymentPreview(input: PaymentInput | null) {
  const debounced = useDebounced(input, 300);
  return useQuery<PaymentDetail>({
    queryKey: ['payment-preview', debounced],
    enabled: debounced !== null,
    placeholderData: keepPreviousData,
    retry: false,
    staleTime: 0,
    queryFn: async ({ signal }) => {
      if (!debounced) throw new Error('nothing to preview');
      return unwrap(await recordPayment({ ...debounced, dryRun: true }, { signal })) as PaymentDetail;
    },
  });
}

/** Payments newest first, a page at a time. */
export function usePaymentPages(params: Omit<ListPaymentsParams, 'cursor'>) {
  return useInfiniteQuery({
    queryKey: [...getListPaymentsQueryKey(params), 'pages'],
    initialPageParam: '',
    queryFn: async ({ pageParam, signal }) =>
      unwrap(await listPayments({ ...params, cursor: pageParam || undefined }, { signal })),
    getNextPageParam: (last) => last.nextCursor || undefined,
  });
}

export type ClientOption = { id: string; name: string };

/**
 * Clients to choose from when recording a payment.
 * TODO(lead): switch to the generated clients hook once the clients API is merged;
 * this reads GET /api/v1/clients and accepts either a list or { items: [...] }.
 */
export function useClientOptions() {
  return useQuery<ClientOption[]>({
    queryKey: ['/api/v1/clients', 'payment-options'],
    queryFn: async ({ signal }) => {
      const res = await listClients({ limit: 200 }, { signal });
      return unwrap(res)
        .items.map((c) => ({ id: c.id, name: c.name }))
        .sort((a, b) => a.name.localeCompare(b.name));
    },
  });
}
