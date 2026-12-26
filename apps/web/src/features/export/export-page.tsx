import {
  type ExportRun,
  getDownloadExportUrl,
  getListExportsQueryKey,
  useCreateExport,
  useListExports,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { Download, LoaderCircle } from 'lucide-react';
import { Button } from '@/components/ui/controls';
import { Badge, EmptyState } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { formatBytes } from '@/features/backups/format';
import { errorMessage, unwrap } from '@/lib/api';
import { describeContents, exportStatusLabel, exportStatusTone, hasActiveExport } from './format';

const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

/** Settings → Export: everything you own as one ZIP of CSV and JSON files. */
export function ExportPage() {
  const qc = useQueryClient();
  const list = useListExports({
    query: {
      refetchInterval: (query) => {
        const data = query.state.data;
        return data && hasActiveExport(unwrap(data).items) ? 1500 : false;
      },
    },
  });
  const create = useCreateExport({
    mutation: { onSettled: () => qc.invalidateQueries({ queryKey: getListExportsQueryKey() }) },
  });
  const data = list.data ? unwrap(list.data) : undefined;
  const busy = create.isPending || hasActiveExport(data?.items);

  return (
    <div className="grid max-w-4xl gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-[16px] font-semibold">Export your data</h2>
          <p className="mt-1 max-w-prose text-[13px] text-ink-muted">
            One ZIP with every record you own as both CSV (for spreadsheets) and JSON (for other software), plus your
            logos, receipts, contract files and issued invoice PDFs. A README and manifest.json describe every file and
            field. Passwords and sign-in sessions are never included.
          </p>
        </div>
        <Button variant="primary" onClick={() => create.mutate()} disabled={busy}>
          {busy ? <LoaderCircle className="size-3.5 animate-spin" aria-hidden /> : null}
          {busy ? 'Exporting…' : 'Export everything'}
        </Button>
      </div>

      {create.isError && (
        <p role="alert" className="text-[13px] text-danger">
          {errorMessage(create.error)}
        </p>
      )}

      {list.isPending ? (
        <LoaderCircle className="size-5 animate-spin text-ink-muted" aria-label="Loading" />
      ) : list.isError ? (
        <p role="alert" className="text-[13px] text-danger">
          Couldn’t load exports: {errorMessage(list.error)}
        </p>
      ) : data && data.items.length === 0 ? (
        <EmptyState title="No exports yet">
          Choose “Export everything” to make one. It runs in the background.
        </EmptyState>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-line bg-panel">
          <Table aria-label="Data exports">
            <thead>
              <tr>
                <Th>Requested</Th>
                <Th>Status</Th>
                <Th>Contents</Th>
                <Th className="text-right">Size</Th>
                <Th>
                  <span className="sr-only">Download</span>
                </Th>
              </tr>
            </thead>
            <tbody>
              {data?.items.map((r) => (
                <Row key={r.id} run={r} />
              ))}
            </tbody>
          </Table>
        </div>
      )}

      {data && data.retention > 0 && (
        <p className="text-[12px] text-ink-muted">
          The latest {data.retention} finished exports are kept on the server; older ones are deleted. The format is
          documented in docs/data-export.md.
        </p>
      )}
    </div>
  );
}

function Row({ run: r }: { run: ExportRun }) {
  const when = dateTime.format(new Date(r.createdAt));
  return (
    <tr>
      <Td>{when}</Td>
      <Td>
        <Badge tone={exportStatusTone[r.status]}>{exportStatusLabel[r.status]}</Badge>
        {r.status === 'failed' && r.error && <p className="mt-1 max-w-xs text-[12px] text-danger">{r.error}</p>}
      </Td>
      <Td className="text-[13px] text-ink-muted">{describeContents(r)}</Td>
      <Td className="text-right tabular-nums">{r.status === 'succeeded' ? formatBytes(r.sizeBytes) : '—'}</Td>
      <Td className="text-right">
        {r.status === 'succeeded' && (
          <a
            href={getDownloadExportUrl(r.id)}
            download={r.filename}
            className="inline-flex items-center gap-1 text-[13px] text-accent hover:underline"
            aria-label={`Download export from ${when}`}
          >
            <Download className="size-3.5" aria-hidden /> Download
          </a>
        )}
      </Td>
    </tr>
  );
}
