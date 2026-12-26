import { type InvoicePreviewOutputBody, previewInvoice, type Spec } from '@invoice-studio/api-client';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { Canvas, useFitZoom } from '@/features/design-studio/canvas';
import { errorMessage, unwrap } from '@/lib/api';

/**
 * The invoice's server-rendered pages. version changes whenever the invoice is
 * saved (its updatedAt), which fetches a fresh render while the old one stays up.
 */
export function useInvoicePreview(id: string | undefined, version: string | undefined) {
  return useQuery<InvoicePreviewOutputBody>({
    queryKey: ['invoice-preview', id, version],
    queryFn: async ({ signal }) => unwrap(await previewInvoice(id as string, { signal })),
    enabled: !!id,
    placeholderData: keepPreviousData,
    staleTime: Number.POSITIVE_INFINITY,
    retry: false,
  });
}

// The canvas draws selection boxes for design components; an invoice preview has
// none to select, so it gets no elements and an empty spec.
const noSpec = { components: {} } as unknown as Spec;

/** The invoice on the desk: paper pages on the grey background, fitted to the width. */
export function InvoiceDesk({ id, version, empty }: { id?: string; version?: string; empty?: string }) {
  const preview = useInvoicePreview(id, version);
  const { ref, fit } = useFitZoom(preview.data?.pageSize.width);
  return (
    <div ref={ref} className="relative min-h-full bg-desk">
      {preview.isFetching && preview.data && (
        <LoaderCircle
          aria-label="Updating preview"
          className="absolute top-3 right-3 size-4 animate-spin text-ink-muted"
        />
      )}
      {preview.data ? (
        <Canvas
          preview={{ ...preview.data, elements: [], issues: [] }}
          spec={noSpec}
          zoom={fit}
          selected={null}
          onSelect={() => {}}
        />
      ) : (
        <div className="grid min-h-[60vh] place-items-center px-8 text-center text-[13px] text-ink-muted">
          {!id ? (
            (empty ?? 'Choose a client to start the invoice.')
          ) : preview.isError ? (
            `The preview could not be drawn: ${errorMessage(preview.error)}`
          ) : (
            <LoaderCircle aria-label="Drawing preview" className="size-5 animate-spin" />
          )}
        </div>
      )}
    </div>
  );
}
