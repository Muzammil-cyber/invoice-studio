import { estimatePDF, previewEstimate, type Spec } from '@invoice-studio/api-client';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { Canvas, useFitZoom } from '@/features/design-studio/canvas';
import { errorMessage, unwrap } from '@/lib/api';

const noSpec = { components: {} } as unknown as Spec;

/** The estimate's server-rendered pages, refreshed when version (its updatedAt) changes. */
export function EstimateDesk({ id, version }: { id: string; version: string }) {
  const preview = useQuery({
    queryKey: ['/api/v1/estimates', id, 'preview', version],
    queryFn: async ({ signal }) => unwrap(await previewEstimate(id, { signal })),
    placeholderData: keepPreviousData,
    staleTime: Number.POSITIVE_INFINITY,
    retry: false,
  });
  const { ref, fit } = useFitZoom(preview.data?.pageSize.width);
  return (
    <div ref={ref} className="relative min-h-full bg-desk">
      {preview.data ? (
        <Canvas
          preview={{ ...preview.data, elements: [], issues: [] } as never}
          spec={noSpec}
          zoom={fit}
          selected={null}
          onSelect={() => {}}
        />
      ) : (
        <div className="grid min-h-[60vh] place-items-center px-8 text-center text-[13px] text-ink-muted">
          {preview.isError ? (
            `The preview could not be drawn: ${errorMessage(preview.error)}`
          ) : (
            <LoaderCircle aria-label="Drawing preview" className="size-5 animate-spin" />
          )}
        </div>
      )}
    </div>
  );
}

/** Downloads an estimate's PDF under the server's file name (e.g. EST-2027-001.pdf). */
export async function downloadEstimatePDF(id: string, fallbackName: string) {
  const res = await estimatePDF(id, { download: true });
  const disposition = res.headers.get('content-disposition') ?? '';
  const name = /filename="([^"]+)"/.exec(disposition)?.[1] ?? fallbackName;
  const a = document.createElement('a');
  a.href = URL.createObjectURL(res.data as Blob);
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 5_000);
}
