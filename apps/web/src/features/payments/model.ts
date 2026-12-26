// Form state and request building for payments. No money is calculated here:
// amounts are passed to the server as typed, and every total, balance and
// credit shown comes from the server (a dry run for previews).
import { ApiError, type PaymentDetail, type PaymentInput } from '@invoice-studio/api-client';
import { formatMoney } from '@/lib/format';

export const paymentMethods = ['Bank transfer', 'Wise', 'PayPal', 'Payoneer', 'Card', 'Cash', 'Cheque'];

export type PaymentForm = {
  clientId: string;
  currency: string;
  amount: string;
  receivedOn: string;
  method: string;
  reference: string;
  notes: string;
  /** Apply as much as this invoice's balance allows (the invoice page's shortcut). */
  invoiceId?: string;
  /** Explicit amounts per invoice; blank amounts are skipped. */
  allocations: { invoiceId: string; amount: string }[];
};

/** Today's date in the browser's time zone, as YYYY-MM-DD. */
export function todayISO(now = new Date()): string {
  const y = now.getFullYear();
  const m = String(now.getMonth() + 1).padStart(2, '0');
  const d = String(now.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

const amountPattern = /^\d+(\.\d+)?$/;

/** Turns "1,000.50 " into "1000.50". Leaves anything else for the server to reject. */
export function normalizeAmount(s: string): string {
  return s.trim().replace(/[,\s]/g, '');
}

/** True when a server decimal string is zero ("0", "0.00"). */
export function isZero(amount: string): boolean {
  return /^-?0*(\.0*)?$/.test(amount.trim());
}

/** Problems the form can spot before asking the server. */
export function formProblems(f: PaymentForm): Partial<Record<'clientId' | 'amount' | 'receivedOn', string>> {
  const out: Partial<Record<'clientId' | 'amount' | 'receivedOn', string>> = {};
  if (!f.clientId) out.clientId = 'Choose who paid.';
  const amount = normalizeAmount(f.amount);
  if (!amount) out.amount = 'Enter the amount received.';
  else if (!amountPattern.test(amount)) out.amount = 'Enter the amount as a number, for example 950.00.';
  if (!/^\d{4}-\d{2}-\d{2}$/.test(f.receivedOn)) out.receivedOn = 'Enter the date the money arrived.';
  return out;
}

/** The request body for POST /payments. */
export function buildPaymentInput(f: PaymentForm, opts: { dryRun?: boolean } = {}): PaymentInput {
  const input: PaymentInput = {
    clientId: f.clientId,
    currency: f.currency,
    amount: normalizeAmount(f.amount),
    receivedOn: f.receivedOn,
  };
  const method = f.method.trim();
  const reference = f.reference.trim();
  const notes = f.notes.trim();
  if (method) input.method = method;
  if (reference) input.reference = reference;
  if (notes) input.notes = notes;
  const allocations = f.allocations
    .map((a) => ({ invoiceId: a.invoiceId, amount: normalizeAmount(a.amount) }))
    .filter((a) => a.amount !== '');
  if (allocations.length > 0) input.allocations = allocations;
  else if (f.invoiceId) input.invoiceId = f.invoiceId;
  if (opts.dryRun) input.dryRun = true;
  return input;
}

export type PaymentPreview = {
  /** One line per invoice the payment would be applied to. */
  applied: { invoice: string; amount: string }[];
  /** e.g. "$50.00 becomes client credit", or null when nothing is left over. */
  credit: string | null;
};

/** Describes a dry-run result using only the server's numbers. */
export function describePreview(p: PaymentDetail): PaymentPreview {
  return {
    applied: p.allocations.map((a) => ({
      invoice: a.invoiceNumber || 'Invoice',
      amount: formatMoney(a.amount, a.currency),
    })),
    credit: isZero(p.unallocated) ? null : `${formatMoney(p.unallocated, p.currency)} becomes client credit`,
  };
}

/**
 * Maps a server validation error to form fields. Locations look like
 * "body.amount" or "body.allocations[1].amount".
 */
export function fieldErrors(err: unknown): { fields: Record<string, string>; message: string | null } {
  const fields: Record<string, string> = {};
  if (!(err instanceof ApiError)) {
    return { fields, message: err instanceof Error ? err.message : err ? 'Something went wrong' : null };
  }
  for (const e of err.problem?.errors ?? []) {
    const loc = e.location?.replace(/^body\./, '');
    if (loc && e.message && !fields[loc]) fields[loc] = e.message;
  }
  return { fields, message: err.message };
}

/** A new idempotency key, so a retried submit can't record the payment twice. */
export function newIdempotencyKey(): string {
  return globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

export const statusLabels: Record<string, { label: string; tone: 'neutral' | 'accent' | 'warn' | 'danger' }> = {
  allocated: { label: 'Applied', tone: 'accent' },
  partial: { label: 'Part credit', tone: 'warn' },
  unallocated: { label: 'Credit', tone: 'warn' },
  voided: { label: 'Voided', tone: 'danger' },
};
