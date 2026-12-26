// Dashboard periods. Dates only; no money here.

export const periods = [
  { value: 'month', label: 'This month' },
  { value: 'last-month', label: 'Last month' },
  { value: 'year', label: 'This year' },
  { value: '12-months', label: 'Last 12 months' },
] as const;

export type Period = (typeof periods)[number]['value'];

/** Report periods; "custom" uses the dates the owner picks. */
export const reportPeriods = [
  { value: 'month', label: 'This month' },
  { value: 'last-month', label: 'Last month' },
  { value: 'quarter', label: 'This quarter' },
  { value: 'year', label: 'This year' },
  { value: 'custom', label: 'Custom dates' },
] as const;

export type ReportPeriod = (typeof reportPeriods)[number]['value'];

const iso = (y: number, m: number, d: number) => {
  const dt = new Date(Date.UTC(y, m, d));
  return dt.toISOString().slice(0, 10);
};

/** The from/to dates (inclusive, YYYY-MM-DD) of a period around `now`. */
export function periodRange(period: Period | 'quarter', now = new Date()): { from: string; to: string } {
  const y = now.getFullYear();
  const m = now.getMonth();
  switch (period) {
    case 'last-month':
      return { from: iso(y, m - 1, 1), to: iso(y, m, 0) };
    case 'year':
      return { from: iso(y, 0, 1), to: iso(y, 11, 31) };
    case 'quarter': {
      const q = Math.floor(m / 3) * 3;
      return { from: iso(y, q, 1), to: iso(y, q + 3, 0) };
    }
    case '12-months':
      return { from: iso(y, m - 11, 1), to: iso(y, m + 1, 0) };
    default:
      return { from: iso(y, m, 1), to: iso(y, m + 1, 0) };
  }
}
