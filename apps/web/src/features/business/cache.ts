import type { QueryClient } from '@tanstack/react-query';

/** Refetches everything that shows business profiles, including Design Studio previews. */
export function invalidateBusiness(qc: QueryClient) {
  return qc.invalidateQueries({
    predicate: (q) => {
      const k = q.queryKey[0];
      return (typeof k === 'string' && k.startsWith('/api/v1/business-profiles')) || k === 'design-preview';
    },
  });
}
