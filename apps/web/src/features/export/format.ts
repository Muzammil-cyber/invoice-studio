import type { ExportRun } from '@invoice-studio/api-client';

export const exportStatusLabel: Record<ExportRun['status'], string> = {
  queued: 'Waiting',
  running: 'Exporting',
  succeeded: 'Ready',
  failed: 'Failed',
  missing: 'File deleted',
};

export const exportStatusTone: Record<ExportRun['status'], 'neutral' | 'accent' | 'warn' | 'danger'> = {
  queued: 'neutral',
  running: 'warn',
  succeeded: 'accent',
  failed: 'danger',
  missing: 'neutral',
};

/** True while an export is waiting or running, so the list should keep refreshing. */
export function hasActiveExport(runs: readonly ExportRun[] | undefined): boolean {
  return !!runs?.some((r) => r.status === 'queued' || r.status === 'running');
}

/** "14 tables · 1,203 rows · 6 files". */
export function describeContents(r: ExportRun): string {
  if (r.status !== 'succeeded') return '—';
  const n = new Intl.NumberFormat();
  const parts = [
    `${n.format(r.tableCount ?? 0)} tables`,
    `${n.format(r.rowCount ?? 0)} rows`,
    `${n.format(r.fileCount ?? 0)} ${r.fileCount === 1 ? 'file' : 'files'}`,
  ];
  return parts.join(' · ');
}

/**
 * Builds a list-export URL from the list page's filters, leaving out empty
 * values so the CSV matches exactly what the list shows.
 */
export function csvHref(path: string, filters: Record<string, string | number | boolean | null | undefined>): string {
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(filters)) {
    if (v === undefined || v === null || v === '' || v === 'all') continue;
    params.append(k, String(v));
  }
  const q = params.toString();
  return q ? `${path}?${q}` : path;
}
