import {
  getGetTemplateQueryKey,
  getListTemplatesQueryKey,
  getTemplateVersion,
  listTemplateVersions,
  restoreTemplateVersion,
  type TemplateSummary,
  type TemplateVersionSummary,
} from '@invoice-studio/api-client';
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { errorMessage, unwrap } from '@/lib/api';
import { cn } from '@/lib/cn';
import { usePreview } from './preview';

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

/** The "History" dialog: lists a saved design's versions, previews any of them and restores one. */
export function VersionHistory({
  template,
  changed,
  businessId,
  open,
  onClose,
}: {
  template: TemplateSummary;
  changed: boolean;
  businessId?: string;
  open: boolean;
  onClose: () => void;
}) {
  return open ? (
    <HistoryDialog template={template} changed={changed} businessId={businessId} onClose={onClose} />
  ) : null;
}

export function versionNote(v: TemplateVersionSummary): string {
  if (v.source === 'restore' && v.restoredFrom) return `Restored from version ${v.restoredFrom}`;
  if (v.source === 'import') return 'Imported from a file';
  return v.version === 1 ? 'First saved' : 'Saved';
}

function HistoryDialog({
  template,
  changed,
  businessId,
  onClose,
}: {
  template: TemplateSummary;
  changed: boolean;
  businessId?: string;
  onClose: () => void;
}) {
  const qc = useQueryClient();
  const versionsKey = ['template-versions', template.id] as const;
  const versions = useInfiniteQuery({
    queryKey: versionsKey,
    queryFn: async ({ pageParam }) =>
      unwrap(await listTemplateVersions(template.id, { limit: 20, cursor: pageParam || undefined })),
    initialPageParam: '',
    getNextPageParam: (last) => last.nextCursor || undefined,
  });
  const items = useMemo(() => versions.data?.pages.flatMap((p) => p.items) ?? [], [versions.data]);
  const [picked, setPicked] = useState<number>();
  const selected = picked ?? items[0]?.version;
  const entry = items.find((v) => v.version === selected);

  const spec = useQuery({
    queryKey: ['template-version', template.id, selected],
    queryFn: async () => unwrap(await getTemplateVersion(template.id, selected ?? 0)),
    enabled: selected !== undefined,
    staleTime: Number.POSITIVE_INFINITY,
  });
  const preview = usePreview(spec.data, 'short', 'default', businessId);
  const firstPage = preview.data?.pages[0];
  const url = useMemo(
    () => (firstPage ? URL.createObjectURL(new Blob([firstPage], { type: 'image/svg+xml' })) : undefined),
    [firstPage],
  );
  useEffect(() => () => (url ? URL.revokeObjectURL(url) : undefined), [url]);

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  async function restore() {
    if (!selected) return;
    setBusy(true);
    setError(undefined);
    try {
      unwrap(await restoreTemplateVersion(template.id, selected));
      await Promise.all([
        qc.invalidateQueries({ queryKey: versionsKey }),
        qc.invalidateQueries({ queryKey: getListTemplatesQueryKey() }),
        qc.invalidateQueries({ queryKey: getGetTemplateQueryKey(template.id) }),
      ]);
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open onClose={onClose} title={`Versions of ${template.name}`} className="max-w-3xl">
      <div className="grid grid-cols-[220px_minmax(0,1fr)] gap-4">
        <div className="grid max-h-[420px] content-start gap-1 overflow-y-auto pr-1">
          {versions.isPending && <LoaderCircle className="m-4 size-4 animate-spin text-ink-muted" />}
          {versions.isError && <FormError>{errorMessage(versions.error)}</FormError>}
          <ul aria-label="Versions" className="m-0 grid list-none gap-1 p-0">
            {items.map((v) => (
              <li key={v.version}>
                <button
                  type="button"
                  aria-pressed={v.version === selected}
                  onClick={() => setPicked(v.version)}
                  className={cn(
                    'w-full rounded-md border px-3 py-2 text-left transition-colors',
                    v.version === selected
                      ? 'border-accent bg-accent-soft'
                      : 'border-transparent hover:border-line-strong',
                  )}
                >
                  <span className="flex items-baseline justify-between gap-2 text-[13px] font-medium">
                    Version {v.version}
                    {v.current && <span className="text-[11px] font-normal text-accent">Current</span>}
                  </span>
                  <span className="block text-[12px] text-ink-muted">{dateFormat.format(new Date(v.createdAt))}</span>
                  <span className="block text-[12px] text-ink-muted">{versionNote(v)}</span>
                </button>
              </li>
            ))}
          </ul>
          {versions.hasNextPage && (
            <Button variant="ghost" size="sm" onClick={() => versions.fetchNextPage()}>
              {versions.isFetchingNextPage && <LoaderCircle className="size-3.5 animate-spin" />}
              Show older versions
            </Button>
          )}
        </div>
        <div className="grid min-h-[420px] place-items-center rounded-md bg-desk p-4">
          {url && preview.data ? (
            <img
              src={url}
              alt={`Version ${selected}, page 1`}
              className="max-h-[388px] w-auto bg-white shadow-paper"
              style={{ aspectRatio: `${preview.data.pageSize.width} / ${preview.data.pageSize.height}` }}
            />
          ) : spec.isError || preview.isError ? (
            <p className="px-6 text-center text-[13px] text-ink-muted">{errorMessage(spec.error ?? preview.error)}</p>
          ) : (
            <LoaderCircle className="size-5 animate-spin text-ink-muted" />
          )}
        </div>
      </div>
      {entry && !entry.current && (
        <p className="mt-3 mb-0 text-[12px] text-ink-muted">
          Restoring saves version {entry.version} as a new version. The versions in between stay in the history.
          {changed && ' Your unsaved changes will be discarded.'}
        </p>
      )}
      {error && <FormError>{error}</FormError>}
      <div className="mt-4 flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          Close
        </Button>
        <Button variant="primary" onClick={restore} disabled={!entry || entry.current || busy}>
          {busy && <LoaderCircle className="size-3.5 animate-spin" />}
          {entry && !entry.current ? `Restore version ${entry.version}` : 'Restore'}
        </Button>
      </div>
    </Dialog>
  );
}
