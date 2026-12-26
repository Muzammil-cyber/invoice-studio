import type { BankImportMapping } from '@invoice-studio/api-client';

// Column mapping rules for statement import (the server checks them again).

export type ColumnField = 'date' | 'description' | 'amount' | 'debit' | 'credit' | 'balance' | 'reference';

export const COLUMN_FIELDS: { field: ColumnField; label: string; help: string }[] = [
  { field: 'date', label: 'Date', help: 'Required' },
  { field: 'description', label: 'Description', help: 'Required' },
  { field: 'amount', label: 'Amount', help: 'One signed column: money in positive, money out negative' },
  { field: 'debit', label: 'Money out', help: 'Or two columns: money out…' },
  { field: 'credit', label: 'Money in', help: '…and money in' },
  { field: 'balance', label: 'Balance', help: 'Optional: the running balance' },
  { field: 'reference', label: 'Reference', help: 'Optional: helps find duplicates and matches' },
];

/** Sets one field's column (or clears it). Picking an amount clears debit/credit and the other way round. */
export function setColumn(m: BankImportMapping, field: ColumnField, col: number | undefined): BankImportMapping {
  const next: BankImportMapping = { ...m, [field]: col };
  if (col !== undefined) {
    if (field === 'amount') {
      next.debit = undefined;
      next.credit = undefined;
    }
    if (field === 'debit' || field === 'credit') next.amount = undefined;
  }
  return next;
}

/** What still stops an import, in plain words; empty when the mapping is complete. */
export function mappingProblems(m: BankImportMapping): string[] {
  const out: string[] = [];
  if (m.date === undefined) out.push('Choose the date column.');
  if (m.description === undefined) out.push('Choose the description column.');
  if (m.amount === undefined && m.debit === undefined && m.credit === undefined) {
    out.push('Choose the amount column, or the money out and money in columns.');
  }
  return out;
}
