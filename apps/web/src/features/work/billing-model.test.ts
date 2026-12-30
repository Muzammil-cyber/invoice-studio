import type { RecurringSchedule } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { billingForm, cadence, firstDraftDate, scheduleInput } from './billing-model';

const project = { id: 'p1', clientId: 'c1', name: 'Northwind site' };

describe('project billing', () => {
  it('waits one period before first billing hours, but not a fixed amount', () => {
    const f = { ...billingForm(), every: '4', unit: 'weekly' as const };
    expect(firstDraftDate({ ...f, mode: 'time' }, '2027-01-01')).toBe('2027-01-29');
    expect(firstDraftDate({ ...f, mode: 'fixed' }, '2027-01-01')).toBe('2027-01-01');
    expect(firstDraftDate({ ...f, mode: 'time', unit: 'monthly', every: '1' }, '2027-01-31')).toBe('2027-02-28');
  });

  it('sends no lines for hours, and takes client and project from the project', () => {
    const input = scheduleInput(
      { ...billingForm(), mode: 'time', every: '5', unit: 'daily' },
      project,
      undefined,
      '2027-01-01',
    );
    expect(input).toMatchObject({
      projectId: 'p1',
      clientId: 'c1',
      billTime: true,
      frequency: 'daily',
      interval: 5,
      startDate: '2027-01-06',
      lines: [],
    });
  });

  it('keeps what the form does not show when editing', () => {
    const current = {
      frequency: 'monthly',
      interval: 1,
      billTime: false,
      startDate: '2027-01-01',
      dayOfMonth: 28,
      lastDayOfMonth: false,
      notes: 'Thanks',
      lines: [{ description: 'Retainer', details: 'x', quantity: '2', unit: 'seat', unitPrice: '10' }],
    } as unknown as RecurringSchedule;
    const input = scheduleInput({ ...billingForm(current), amount: '12' }, project, current);
    expect(input.dayOfMonth).toBe(28);
    expect(input.notes).toBe('Thanks');
    expect(input.lines).toEqual([
      { description: 'Retainer', details: 'x', quantity: '2', unit: 'seat', unitPrice: '12' },
    ]);
  });

  it('describes the cadence', () => {
    expect(cadence({ frequency: 'weekly', interval: 4 })).toBe('every 4 weeks');
    expect(cadence({ frequency: 'monthly', interval: 1 })).toBe('every month');
    expect(cadence({ frequency: 'quarterly', interval: 1 })).toBe('every 3 months');
  });
});
