import {
  type BackupRun,
  getDownloadBackupUrl,
  getListBackupsQueryKey,
  useCreateBackup,
  useListBackups,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { Download, LoaderCircle } from 'lucide-react';
import { Button } from '@/components/ui/controls';
import { Badge, EmptyState } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { errorMessage, unwrap } from '@/lib/api';
import {
  describeRetention,
  describeSchedule,
  formatBytes,
  hasActiveRun,
  statusLabel,
  statusTone,
  triggerLabel,
} from './format';

const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

/** Settings → Backups: run history, "Back up now" and archive downloads. */
export function BackupsPage() {
  const qc = useQueryClient();
  const list = useListBackups({
    query: {
      // Keep checking while a backup is waiting or running.
      refetchInterval: (query) => {
        const data = query.state.data;
        return data && hasActiveRun(unwrap(data).items) ? 2000 : false;
      },
    },
  });
  const create = useCreateBackup({
    mutation: { onSettled: () => qc.invalidateQueries({ queryKey: getListBackupsQueryKey() }) },
  });
  const data = list.data ? unwrap(list.data) : undefined;
  const busy = create.isPending || hasActiveRun(data?.items);

  return (
    <div className="grid max-w-4xl gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-[16px] font-semibold">Backups</h2>
          <p className="mt-1 max-w-prose text-[13px] text-ink-muted">
            Each backup is one file with your database and uploaded files. Download one and keep it somewhere safe: it
            contains all of your business data.
          </p>
        </div>
        <Button variant="primary" onClick={() => create.mutate()} disabled={busy}>
          {busy ? <LoaderCircle className="size-3.5 animate-spin" aria-hidden /> : null}
          {busy ? 'Backing up…' : 'Back up now'}
        </Button>
      </div>

      {create.isError && (
        <p role="alert" className="text-[13px] text-danger">
          {errorMessage(create.error)}
        </p>
      )}

      {data && (
        <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1 text-[13px]">
          <dt className="text-ink-muted">Schedule</dt>
          <dd>{describeSchedule(data.schedule)}</dd>
          <dt className="text-ink-muted">Retention</dt>
          <dd>{describeRetention(data.retention)}</dd>
          <dt className="text-ink-muted">Saved on the server in</dt>
          <dd className="font-mono text-[12px]">{data.directory}</dd>
        </dl>
      )}

      {list.isPending ? (
        <LoaderCircle className="size-5 animate-spin text-ink-muted" aria-label="Loading" />
      ) : list.isError ? (
        <p role="alert" className="text-[13px] text-danger">
          Couldn’t load backups: {errorMessage(list.error)}
        </p>
      ) : data && data.items.length === 0 ? (
        <EmptyState title="No backups yet">
          Choose “Back up now” to make the first one. Scheduled backups appear here too.
        </EmptyState>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-line bg-panel">
          <Table>
            <thead>
              <tr>
                <Th>Started</Th>
                <Th>Status</Th>
                <Th>Source</Th>
                <Th className="text-right">Size</Th>
                <Th className="text-right">Files</Th>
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

      <p className="text-[12px] text-ink-muted">
        Restoring replaces everything, so it is done on the server with <code>invoice-studio restore</code>, not here.
        See the backup and restore guide in the docs.
      </p>
    </div>
  );
}

function Row({ run: r }: { run: BackupRun }) {
  return (
    <tr>
      <Td>{dateTime.format(new Date(r.startedAt ?? r.createdAt))}</Td>
      <Td>
        <div className="flex items-center gap-2">
          <Badge tone={statusTone[r.status]}>{statusLabel[r.status]}</Badge>
        </div>
        {r.status === 'failed' && r.error && <p className="mt-1 max-w-xs text-[12px] text-danger">{r.error}</p>}
      </Td>
      <Td>{triggerLabel[r.trigger]}</Td>
      <Td className="text-right tabular-nums">{r.status === 'succeeded' ? formatBytes(r.sizeBytes) : '—'}</Td>
      <Td className="text-right tabular-nums">{r.fileCount ?? '—'}</Td>
      <Td className="text-right">
        {r.status === 'succeeded' && (
          <a
            href={getDownloadBackupUrl(r.id)}
            download={r.filename}
            className="inline-flex items-center gap-1 text-[13px] text-accent hover:underline"
            aria-label={`Download backup from ${dateTime.format(new Date(r.startedAt ?? r.createdAt))}`}
          >
            <Download className="size-3.5" aria-hidden /> Download
          </a>
        )}
      </Td>
    </tr>
  );
}
