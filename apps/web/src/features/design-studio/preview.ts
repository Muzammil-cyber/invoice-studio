import {
  type PreviewOutputBody,
  previewDesign,
  type RenderRequestSample,
  type RenderRequestVariant,
  type Spec,
} from '@invoice-studio/api-client';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { unwrap } from '@/lib/api';
import { useDebounced } from '@/lib/use-debounced';

/**
 * Server-rendered preview. Edits are debounced, the previous render stays on
 * screen while the next one loads, and stale requests are cancelled.
 */
export function usePreview(
  spec: Spec | undefined,
  sample: RenderRequestSample,
  variant: RenderRequestVariant,
  businessProfileId?: string,
) {
  const req = useDebounced(spec ? { spec, sample, variant, businessProfileId } : undefined, 250);
  return useQuery<PreviewOutputBody>({
    queryKey: ['design-preview', req],
    queryFn: async ({ signal }) => {
      if (!req) throw new Error('no design');
      return unwrap(await previewDesign(req, { signal }));
    },
    enabled: !!req,
    placeholderData: keepPreviousData,
    staleTime: Number.POSITIVE_INFINITY,
    retry: false,
  });
}

/** Friendly names for component types, used on the canvas and in the inspector. */
export const componentLabels: Record<string, string> = {
  title: 'Title',
  brand: 'Brand',
  masthead: 'Masthead',
  business: 'From',
  client: 'Billed to',
  meta: 'Details',
  amountDue: 'Amount due',
  lineItems: 'Line items',
  totals: 'Totals',
  payment: 'Payment details',
  notes: 'Notes',
  divider: 'Divider',
  spacer: 'Spacer',
};
