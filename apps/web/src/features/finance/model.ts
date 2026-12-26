// Display helpers for accounts and money moves. Amounts are calculated by the
// server (internal/money); nothing here does arithmetic on money.

export const accountKinds = [
  { value: 'bank', label: 'Bank account' },
  { value: 'wallet', label: 'Wallet' },
  { value: 'cash', label: 'Cash' },
  { value: 'card', label: 'Card' },
] as const;

export type AccountKind = (typeof accountKinds)[number]['value'];

export function accountKindLabel(kind: string): string {
  return accountKinds.find((k) => k.value === kind)?.label ?? kind;
}

export const transactionKindLabels: Record<string, string> = {
  deposit: 'Deposit',
  withdrawal: 'Withdrawal',
  fee: 'Fee',
  adjustment: 'Adjustment',
  transfer: 'Transfer',
  conversion: 'Conversion',
};

export type ManualKind = 'deposit' | 'withdrawal' | 'fee' | 'adjustment';

/** Trims an amount typed by the user and drops thousands separators. */
export function cleanAmount(s: string): string {
  return s.trim().replace(/[,\s]/g, '');
}

/**
 * The signed amount sent for a transaction: money out gets a leading minus.
 * This only writes the sign the user chose; it never calculates.
 */
export function signedAmount(direction: 'in' | 'out', amount: string): string {
  const a = cleanAmount(amount).replace(/^[-+]/, '');
  if (a === '') return '';
  return direction === 'out' ? `-${a}` : a;
}

/** The direction a kind implies (adjustments can go either way). */
export function directionFor(kind: ManualKind): 'in' | 'out' | null {
  if (kind === 'deposit') return 'in';
  if (kind === 'withdrawal' || kind === 'fee') return 'out';
  return null;
}

/** Whether a server amount string is negative (display only). */
export function isNegative(amount: string): boolean {
  return amount.trim().startsWith('-');
}

/** Whether a server amount string is zero, e.g. "0.00" (display only). */
export function isZeroAmount(amount: string): boolean {
  return /^-?0*(\.0*)?$/.test(amount.trim());
}

export const basisOptions = [
  { value: 'none', label: 'Each currency' },
  { value: 'latest', label: 'Latest rates' },
  { value: 'transaction_date', label: 'Rates on each date' },
] as const;

export type Basis = (typeof basisOptions)[number]['value'];

/** Describes the conversion basis in a sentence for the dashboard. */
export function describeBasis(basis: Basis, reporting: string, asOf: string): string {
  switch (basis) {
    case 'latest':
      return `Converted to ${reporting} at the rates on ${asOf}.`;
    case 'transaction_date':
      return `Converted to ${reporting} at the rate on each amount's own date. Balances use the rates on ${asOf}.`;
    default:
      return 'Each currency is shown on its own; amounts in different currencies are never added together.';
  }
}
