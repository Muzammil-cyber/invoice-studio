// Business profiles and clients for the invoice pickers, reduced to the fields
// invoices need.
import { listBusinessProfiles, listClients } from '@invoice-studio/api-client';
import { useQuery } from '@tanstack/react-query';
import { unwrap } from '@/lib/api';

export type ProfileOption = { id: string; name: string; isDefault?: boolean; defaultCurrency?: string };
export type ClientOption = { id: string; name: string; defaultCurrency?: string | null };

type Named = { id?: unknown; name?: unknown };

/** Pulls { id, name, … } rows out of a list response of either shape. */
export function listItems<T extends { id: string; name: string }>(data: unknown): T[] {
  const rows = Array.isArray(data) ? data : (data as { items?: unknown } | null)?.items;
  if (!Array.isArray(rows)) return [];
  return rows.filter((r: Named): r is T => typeof r?.id === 'string' && typeof r?.name === 'string');
}

export function useProfileOptions() {
  return useQuery({
    queryKey: ['invoice-pickers', 'business-profiles'],
    queryFn: async ({ signal }): Promise<ProfileOption[]> =>
      unwrap(await listBusinessProfiles(undefined, { signal })).map((p) => ({
        id: p.id,
        name: p.name,
        isDefault: p.isDefault,
        defaultCurrency: p.defaultCurrency,
      })),
    retry: false,
  });
}

export function useClientOptions() {
  return useQuery({
    queryKey: ['invoice-pickers', 'clients'],
    queryFn: async ({ signal }): Promise<ClientOption[]> =>
      unwrap(await listClients({ limit: 200 }, { signal })).items.map((c) => ({
        id: c.id,
        name: c.name,
        defaultCurrency: c.defaultCurrency || null,
      })),
    retry: false,
  });
}
