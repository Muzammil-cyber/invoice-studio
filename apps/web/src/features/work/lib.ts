// Pure helpers for the work pages: dates for the weekly time view, problem
// field errors, and the estimate form's request body. No money is calculated
// here; amounts come from the server.
import type { EstimateInput, Problem } from '@invoice-studio/api-client';
import { ApiError } from '@invoice-studio/api-client';
import type { FormState } from '@/features/invoices/form-state';
import { toDraftInput } from '@/features/invoices/form-state';

/** A local calendar date as YYYY-MM-DD. */
export function isoDate(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

/** Parses YYYY-MM-DD as a local date (no timezone shifts). */
export function parseISODate(s: string): Date {
  const [y, m, d] = s.split('-').map(Number);
  return new Date(y ?? 1970, (m ?? 1) - 1, d ?? 1);
}

export const todayISO = () => isoDate(new Date());

export function addDays(iso: string, days: number): string {
  const d = parseISODate(iso);
  d.setDate(d.getDate() + days);
  return isoDate(d);
}

/** The Monday of the week that contains the date. */
export function weekStart(iso: string): string {
  const d = parseISODate(iso);
  const offset = (d.getDay() + 6) % 7; // Monday = 0
  d.setDate(d.getDate() - offset);
  return isoDate(d);
}

/** The seven dates of the week starting on a Monday. */
export function weekDays(monday: string): string[] {
  return Array.from({ length: 7 }, (_, i) => addDays(monday, i));
}

const weekdayFormat = new Intl.DateTimeFormat(undefined, { weekday: 'short', day: 'numeric', month: 'short' });
export const formatDay = (iso: string) => weekdayFormat.format(parseISODate(iso));

/** "1.5" hrs → "1.5 hrs"; a plain display join, no arithmetic. */
export function formatQuantity(quantity: string, unit: string): string {
  return unit ? `${quantity} ${unit}` : quantity;
}

/**
 * Field errors from a 422 problem, keyed by location without "body." or
 * "query." (e.g. "projectId", "lines[0].quantity").
 */
export function problemFields(err: unknown): Record<string, string> {
  const problem: Problem | undefined = err instanceof ApiError ? err.problem : undefined;
  const out: Record<string, string> = {};
  for (const e of problem?.errors ?? []) {
    if (!e.location || !e.message) continue;
    out[e.location.replace(/^(body|query|path)\./, '')] ??= e.message;
  }
  return out;
}

/** The estimate request body for the invoice-style form (dueDate is the valid-until date). */
export function toEstimateInput(f: FormState, projectId: string): { input: EstimateInput; lineKeys: string[] } {
  const { input, lineKeys } = toDraftInput(f);
  const { dueDate, notes, ...rest } = input;
  const out: EstimateInput = { ...rest, lines: input.lines };
  if (dueDate) out.validUntil = dueDate;
  if (notes !== undefined && notes !== null) out.notes = notes;
  if (projectId) out.projectId = projectId;
  return { input: out, lineKeys };
}

/** Which way the work pages' data flows: every list that work changes. */
export const workQueryPrefixes = [
  '/api/v1/projects',
  '/api/v1/work-logs',
  '/api/v1/expenses',
  '/api/v1/estimates',
  '/api/v1/contracts',
  '/api/v1/invoices',
];

export function isWorkQuery(key: readonly unknown[]): boolean {
  const first = String(key[0]);
  return workQueryPrefixes.some((p) => first.startsWith(p));
}
