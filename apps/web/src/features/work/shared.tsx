import {
  type ContractState,
  type EstimateDisplayStatus,
  listProjects,
  type ProjectStatus,
  type WorkAttachment,
} from '@invoice-studio/api-client';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { FileText, ImageIcon, LoaderCircle, Paperclip, X } from 'lucide-react';
import { useRef, useState } from 'react';
import { Button } from '@/components/ui/controls';
import { Badge } from '@/components/ui/page';
import { errorMessage, unwrap } from '@/lib/api';
import { isWorkQuery } from './lib';

/** Refreshes every list and detail that work records appear in. */
export function useInvalidateWork() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ predicate: (q) => isWorkQuery(q.queryKey) });
}

export type ProjectOption = { id: string; name: string; clientId: string; clientName: string; currency: string };

/** Active, paused and done projects for pickers. */
export function useProjectOptions() {
  return useQuery({
    queryKey: ['/api/v1/projects', 'options'],
    queryFn: async ({ signal }): Promise<ProjectOption[]> =>
      unwrap(await listProjects({ limit: 200 }, { signal })).items.map((p) => ({
        id: p.id,
        name: p.name,
        clientId: p.clientId,
        clientName: p.clientName,
        currency: p.currency,
      })),
  });
}

type Tone = 'neutral' | 'accent' | 'warn' | 'danger';

const projectStatuses: Record<ProjectStatus, { label: string; tone: Tone }> = {
  active: { label: 'Active', tone: 'accent' },
  paused: { label: 'Paused', tone: 'warn' },
  done: { label: 'Done', tone: 'neutral' },
  archived: { label: 'Archived', tone: 'neutral' },
};
export const ProjectStatusBadge = ({ status }: { status: ProjectStatus }) => (
  <Badge tone={projectStatuses[status].tone}>{projectStatuses[status].label}</Badge>
);

const estimateStatuses: Record<EstimateDisplayStatus, { label: string; tone: Tone }> = {
  draft: { label: 'Draft', tone: 'neutral' },
  sent: { label: 'Sent', tone: 'warn' },
  accepted: { label: 'Accepted', tone: 'accent' },
  declined: { label: 'Declined', tone: 'danger' },
  expired: { label: 'Expired', tone: 'neutral' },
};
export const EstimateStatusBadge = ({ status }: { status: EstimateDisplayStatus }) => (
  <Badge tone={estimateStatuses[status].tone}>{estimateStatuses[status].label}</Badge>
);

const contractStates: Record<ContractState, { label: string; tone: Tone }> = {
  upcoming: { label: 'Upcoming', tone: 'neutral' },
  active: { label: 'Active', tone: 'accent' },
  expiring: { label: 'Expiring soon', tone: 'warn' },
  ended: { label: 'Ended', tone: 'neutral' },
  archived: { label: 'Archived', tone: 'neutral' },
};
export const ContractStateBadge = ({ state }: { state: ContractState }) => (
  <Badge tone={contractStates[state].tone}>{contractStates[state].label}</Badge>
);

export function Loading({ label }: { label: string }) {
  return (
    <p className="flex items-center gap-2 text-[13px] text-ink-muted">
      <LoaderCircle className="size-4 animate-spin" aria-hidden /> {label}
    </p>
  );
}

const sizeFormat = (n: number) =>
  n < 1024 * 1024 ? `${Math.max(1, Math.round(n / 1024))} KB` : `${(n / 1048576).toFixed(1)} MB`;

/** Stored files with download links and an optional remove button. */
export function AttachmentList({
  files,
  onRemove,
  label,
}: {
  files: WorkAttachment[];
  onRemove?: (id: string) => void;
  label: string;
}) {
  if (!files.length) return null;
  return (
    <ul aria-label={label} className="grid gap-1">
      {files.map((f) => (
        <li key={f.id} className="flex items-center gap-2 text-[13px]">
          {f.contentType === 'application/pdf' ? (
            <FileText className="size-3.5 text-ink-muted" aria-hidden />
          ) : (
            <ImageIcon className="size-3.5 text-ink-muted" aria-hidden />
          )}
          <a href={f.url} target="_blank" rel="noopener" className="truncate text-accent hover:underline">
            {f.filename}
          </a>
          <span className="text-[12px] text-ink-muted">{sizeFormat(f.sizeBytes)}</span>
          {onRemove && (
            <Button variant="ghost" size="icon" aria-label={`Remove ${f.filename}`} onClick={() => onRemove(f.id)}>
              <X className="size-3.5" />
            </Button>
          )}
        </li>
      ))}
    </ul>
  );
}

/** A button that picks a PDF, PNG or JPEG and uploads it. */
export function UploadButton({ label, upload }: { label: string; upload: (file: File) => Promise<unknown> }) {
  const input = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  return (
    <div className="grid justify-items-start gap-1">
      <input
        ref={input}
        type="file"
        className="sr-only"
        aria-label={label}
        accept="application/pdf,image/png,image/jpeg,.pdf,.png,.jpg,.jpeg"
        onChange={async (e) => {
          const file = e.target.files?.[0];
          e.target.value = '';
          if (!file) return;
          setBusy(true);
          setError(undefined);
          try {
            await upload(file);
          } catch (err) {
            setError(errorMessage(err));
          } finally {
            setBusy(false);
          }
        }}
      />
      <Button size="sm" onClick={() => input.current?.click()} disabled={busy}>
        <Paperclip className="size-3.5" aria-hidden /> {busy ? 'Uploading…' : label}
      </Button>
      <span className="text-[12px] text-ink-muted">PDF, PNG or JPEG, up to 10 MB.</span>
      {error && (
        <span role="alert" className="text-[12px] text-danger">
          {error}
        </span>
      )}
    </div>
  );
}
