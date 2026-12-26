import { useQueryClient } from '@tanstack/react-query';
import { useCallback } from 'react';

/**
 * Refreshes everything a change to accounts or money moves can affect:
 * accounts, transactions, transfers, conversions, settlements, payments,
 * exchange rates and the dashboard figures.
 */
export function useRefreshFinance() {
  const qc = useQueryClient();
  return useCallback(
    () =>
      qc.invalidateQueries({
        predicate: (q) => {
          const k = q.queryKey[0];
          return (
            (typeof k === 'string' &&
              /^\/api\/v1\/(accounts|transactions|transfers|conversions|finance|fx|payments|settlements)/.test(k)) ||
            k === 'finance-preview'
          );
        },
      }),
    [qc],
  );
}
