import type { ExportRun } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { csvHref, describeContents, hasActiveExport } from './format';

const run = (status: ExportRun['status'], extra: Partial<ExportRun> = {}): ExportRun => ({
  id: 'e1',
  status,
  createdAt: '2027-01-01T00:00:00Z',
  ...extra,
});

describe('export format helpers', () => {
  it('knows when an export is still in progress', () => {
    expect(hasActiveExport([run('succeeded'), run('running')])).toBe(true);
    expect(hasActiveExport([run('queued')])).toBe(true);
    expect(hasActiveExport([run('failed'), run('missing')])).toBe(false);
    expect(hasActiveExport(undefined)).toBe(false);
  });

  it('describes what a finished export holds', () => {
    expect(describeContents(run('succeeded', { tableCount: 30, rowCount: 1203, fileCount: 1 }))).toBe(
      '30 tables · 1,203 rows · 1 file',
    );
    expect(describeContents(run('running'))).toBe('—');
  });

  it('builds list CSV links from the current filters only', () => {
    expect(csvHref('/api/v1/exports/invoices.csv', { status: 'all', client: '', q: 'web design', overdue: true })).toBe(
      '/api/v1/exports/invoices.csv?q=web+design&overdue=true',
    );
    expect(csvHref('/api/v1/exports/clients.csv', {})).toBe('/api/v1/exports/clients.csv');
  });
});
