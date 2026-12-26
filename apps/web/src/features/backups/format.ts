import type { BackupRun } from '@invoice-studio/api-client';

/** "1.4 MB", "820 KB", "512 B". */
export function formatBytes(bytes: number | null | undefined): string {
  if (bytes == null) return '—';
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value >= 100 ? Math.round(value) : value.toFixed(1)} ${units[unit]}`;
}

/** A plain-language version of BACKUP_SCHEDULE. */
export function describeSchedule(schedule: string): string {
  switch (schedule.toLowerCase()) {
    case '':
    case 'off':
    case 'never':
    case 'none':
      return 'Automatic backups are off.';
    case 'hourly':
      return 'Backs up every hour.';
    case 'daily':
      return 'Backs up every day at 02:00 UTC.';
    case 'weekly':
      return 'Backs up every Sunday at 02:00 UTC.';
    default:
      return `Backs up every ${schedule}.`;
  }
}

export function describeRetention(retention: number): string {
  if (retention <= 0) return 'Every backup is kept.';
  return `The latest ${retention} successful ${retention === 1 ? 'backup is' : 'backups are'} kept; older ones are deleted.`;
}

export const statusLabel: Record<BackupRun['status'], string> = {
  queued: 'Waiting',
  running: 'Running',
  succeeded: 'Done',
  failed: 'Failed',
  missing: 'File deleted',
};

export const statusTone: Record<BackupRun['status'], 'neutral' | 'accent' | 'warn' | 'danger'> = {
  queued: 'neutral',
  running: 'warn',
  succeeded: 'accent',
  failed: 'danger',
  missing: 'neutral',
};

export const triggerLabel: Record<BackupRun['trigger'], string> = {
  scheduled: 'Scheduled',
  manual: 'Back up now',
  cli: 'Command line',
};

/** True while a backup is waiting or running, so the list should keep refreshing. */
export function hasActiveRun(runs: readonly BackupRun[] | undefined): boolean {
  return !!runs?.some((r) => r.status === 'queued' || r.status === 'running');
}
