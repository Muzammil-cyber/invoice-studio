import { getGetClientQueryKey, type ListClientsParams } from '@invoice-studio/api-client';
import type { QueryClient } from '@tanstack/react-query';

// Every client list query starts with this key, so one invalidation refreshes them all.
const LIST = '/api/v1/clients';

export const clientListKey = (params: ListClientsParams) => [LIST, params, 'pages'] as const;

/** Refreshes client lists, and the client's own page when id is given. */
export async function invalidateClients(qc: QueryClient, id?: string) {
  await Promise.all([
    qc.invalidateQueries({ queryKey: [LIST] }),
    id ? qc.invalidateQueries({ queryKey: getGetClientQueryKey(id) }) : undefined,
  ]);
}
