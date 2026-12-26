import type { QueryClient } from '@tanstack/react-query';

/** Refreshes schedules, the drafts-to-review list and invoice lists. */
export function invalidateRecurring(qc: QueryClient) {
  return qc.invalidateQueries({
    predicate: (q) => {
      const key = String(q.queryKey[0]);
      return key.startsWith('/api/v1/recurring-invoices') || key.startsWith('/api/v1/invoices');
    },
  });
}
