import { describe, expect, it } from 'vitest';
import { periodRange } from './period';

describe('periodRange', () => {
  const now = new Date(2027, 0, 15);
  it('covers whole months', () => {
    expect(periodRange('month', now)).toEqual({ from: '2027-01-01', to: '2027-01-31' });
    expect(periodRange('last-month', now)).toEqual({ from: '2026-12-01', to: '2026-12-31' });
    expect(periodRange('year', now)).toEqual({ from: '2027-01-01', to: '2027-12-31' });
    expect(periodRange('12-months', now)).toEqual({ from: '2026-02-01', to: '2027-01-31' });
  });
  it('covers calendar quarters', () => {
    expect(periodRange('quarter', now)).toEqual({ from: '2027-01-01', to: '2027-03-31' });
    expect(periodRange('quarter', new Date(2027, 10, 30))).toEqual({ from: '2027-10-01', to: '2027-12-31' });
  });
  it('handles February in a leap year', () => {
    expect(periodRange('month', new Date(2028, 1, 10))).toEqual({ from: '2028-02-01', to: '2028-02-29' });
  });
});
