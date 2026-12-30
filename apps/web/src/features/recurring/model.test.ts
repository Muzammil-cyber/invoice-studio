import type { RecurringSchedule } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { newRule, nextRunText, ruleFromSchedule, runsText, toRuleInput } from './model';

const schedule = (extra: Partial<RecurringSchedule> = {}): RecurringSchedule => ({
  id: 's1',
  businessProfileId: 'bp1',
  clientId: 'c1',
  clientName: 'Example Client',
  name: 'Retainer',
  status: 'active',
  frequency: 'monthly',
  interval: 1,
  dayOfMonth: 1,
  lastDayOfMonth: false,
  startDate: '2027-01-15',
  endDate: null,
  maxRuns: null,
  runsCreated: 2,
  nextRunDate: '2027-04-01',
  nextPeriodStart: '2027-04-01',
  nextPeriodEnd: '2027-04-30',
  currency: 'USD',
  title: '',
  reference: '',
  notes: '',
  footer: '',
  templateId: 'grid',
  taxBase: 'after_discount',
  paymentTermsDays: 14,
  sourceInvoiceId: null,
  projectId: null,
  projectName: '',
  billTime: false,
  projectEndDate: null,
  lastError: '',
  lines: [],
  taxes: [],
  charges: [],
  total: '100.00',
  nextLinePreview: [],
  description: 'Monthly on day 1',
  runs: [],
  createdAt: '2027-01-15T00:00:00Z',
  updatedAt: '2027-01-15T00:00:00Z',
  ...extra,
});

describe('recurring rule mapping', () => {
  it('sends a monthly rule with its day', () => {
    expect(toRuleInput(newRule('2027-01-15'))).toEqual({
      frequency: 'monthly',
      dayOfMonth: 1,
      startDate: '2027-01-15',
    });
  });

  it('sends the last day, an end date or a count', () => {
    expect(toRuleInput({ ...newRule('2027-01-15'), day: 'last', end: 'date', endDate: '2027-12-31' })).toEqual({
      frequency: 'monthly',
      lastDayOfMonth: true,
      startDate: '2027-01-15',
      endDate: '2027-12-31',
    });
    expect(toRuleInput({ ...newRule(''), end: 'count', maxRuns: ' 12 ' }).maxRuns).toBe(12);
    expect(toRuleInput({ ...newRule(''), end: 'count', maxRuns: 'x' }).maxRuns).toBe(0);
  });

  it('sends no day for weekly schedules', () => {
    expect(toRuleInput({ ...newRule('2027-01-04'), repeats: 'weekly', day: 'last' })).toEqual({
      frequency: 'weekly',
      startDate: '2027-01-04',
    });
  });

  it('sends a custom rule as a unit and an interval', () => {
    const every4Weeks = { ...newRule('2027-01-04'), repeats: 'custom' as const };
    expect(toRuleInput(every4Weeks)).toEqual({ frequency: 'weekly', interval: 4, startDate: '2027-01-04' });
    expect(toRuleInput({ ...every4Weeks, every: '2', unit: 'monthly' })).toMatchObject({
      frequency: 'monthly',
      interval: 2,
      dayOfMonth: 1,
    });
    expect(toRuleInput({ ...every4Weeks, every: '' }).interval).toBe(0);
    expect(ruleFromSchedule(schedule({ frequency: 'weekly', interval: 4, dayOfMonth: null }))).toMatchObject({
      repeats: 'custom',
      every: '4',
      unit: 'weekly',
    });
  });

  it('round-trips a saved schedule', () => {
    expect(ruleFromSchedule(schedule({ lastDayOfMonth: true, dayOfMonth: null, maxRuns: 6 }))).toEqual({
      repeats: 'monthly',
      every: '4',
      unit: 'weekly',
      day: 'last',
      startDate: '2027-01-15',
      end: 'count',
      endDate: '',
      maxRuns: '6',
    });
    expect(ruleFromSchedule(schedule({ dayOfMonth: null })).day).toBe('15');
  });

  it('summarises runs and the next draft', () => {
    expect(runsText(schedule())).toBe('2 drafts made');
    expect(runsText(schedule({ maxRuns: 12 }))).toBe('2 of 12 drafts made');
    expect(nextRunText(schedule(), (d) => d)).toBe('Next draft 2027-04-01');
    expect(nextRunText(schedule({ status: 'paused' }), (d) => d)).toBe('Paused · would run 2027-04-01');
    expect(nextRunText(schedule({ status: 'ended', nextRunDate: null }), (d) => d)).toBeNull();
  });
});
