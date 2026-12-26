import { ApiError } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { emptyLine, newForm } from '@/features/invoices/form-state';
import { addDays, isWorkQuery, problemFields, toEstimateInput, weekDays, weekStart } from './lib';

describe('week helpers', () => {
  it('finds the Monday of a week', () => {
    expect(weekStart('2027-01-06')).toBe('2027-01-04'); // Wednesday
    expect(weekStart('2027-01-04')).toBe('2027-01-04'); // Monday
    expect(weekStart('2027-01-10')).toBe('2027-01-04'); // Sunday
    expect(weekStart('2027-01-01')).toBe('2026-12-28'); // across a year
  });
  it('lists seven days and steps across months', () => {
    expect(weekDays('2027-01-25')).toEqual([
      '2027-01-25',
      '2027-01-26',
      '2027-01-27',
      '2027-01-28',
      '2027-01-29',
      '2027-01-30',
      '2027-01-31',
    ]);
    expect(addDays('2027-02-28', 1)).toBe('2027-03-01');
    expect(addDays('2027-03-01', -7)).toBe('2027-02-22');
  });
});

describe('problemFields', () => {
  it('maps problem locations to field names', () => {
    const err = new ApiError(422, {
      errors: [
        { location: 'body.projectId', message: 'choose a project' },
        { location: 'body.lines[0].quantity', message: 'more than 0' },
        { location: 'body.projectId', message: 'second message is ignored' },
      ],
    });
    expect(problemFields(err)).toEqual({ projectId: 'choose a project', 'lines[0].quantity': 'more than 0' });
    expect(problemFields(new Error('x'))).toEqual({});
  });
});

describe('toEstimateInput', () => {
  it('sends the valid-until date, notes and project, and leaves blank lines out', () => {
    const f = newForm({ clientId: 'c1' });
    f.dueDate = '2027-02-01';
    f.notes = 'Scope';
    f.lines = [{ ...emptyLine(), description: 'Design', quantity: '2', unitPrice: '100' }, emptyLine()];
    const { input, lineKeys } = toEstimateInput(f, 'p1');
    expect(input.validUntil).toBe('2027-02-01');
    expect('dueDate' in input).toBe(false);
    expect(input.notes).toBe('Scope');
    expect(input.projectId).toBe('p1');
    expect(input.lines).toHaveLength(1);
    expect(lineKeys).toHaveLength(1);
  });
});

describe('isWorkQuery', () => {
  it('matches the lists work changes', () => {
    expect(isWorkQuery(['/api/v1/work-logs', { project: 'x' }])).toBe(true);
    expect(isWorkQuery(['/api/v1/invoices/abc'])).toBe(true);
    expect(isWorkQuery(['/api/v1/clients'])).toBe(false);
  });
});
