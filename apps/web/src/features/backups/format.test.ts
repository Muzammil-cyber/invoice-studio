import type { BackupRun } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { describeRetention, describeSchedule, formatBytes, hasActiveRun } from './format';

const run = (status: BackupRun['status']): BackupRun => ({
  id: '1',
  status,
  trigger: 'manual',
  createdAt: '2026-12-26T10:00:00Z',
});

describe('formatBytes', () => {
  it('scales units', () => {
    expect(formatBytes(null)).toBe('—');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(5 * 1024 * 1024)).toBe('5.0 MB');
    expect(formatBytes(250 * 1024 * 1024)).toBe('250 MB');
  });
});

describe('describeSchedule', () => {
  it('says what the setting means', () => {
    expect(describeSchedule('off')).toBe('Automatic backups are off.');
    expect(describeSchedule('daily')).toBe('Backs up every day at 02:00 UTC.');
    expect(describeSchedule('12h')).toBe('Backs up every 12h.');
  });
});

describe('describeRetention', () => {
  it('handles keep-all and singular', () => {
    expect(describeRetention(0)).toBe('Every backup is kept.');
    expect(describeRetention(1)).toContain('latest 1 successful backup is kept');
    expect(describeRetention(14)).toContain('latest 14 successful backups are kept');
  });
});

describe('hasActiveRun', () => {
  it('is true only while something is waiting or running', () => {
    expect(hasActiveRun(undefined)).toBe(false);
    expect(hasActiveRun([run('succeeded'), run('failed')])).toBe(false);
    expect(hasActiveRun([run('succeeded'), run('queued')])).toBe(true);
    expect(hasActiveRun([run('running')])).toBe(true);
  });
});
