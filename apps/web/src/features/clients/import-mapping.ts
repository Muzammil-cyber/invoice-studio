import type { ClientImportMapping } from '@invoice-studio/api-client';

export type ImportField = keyof ClientImportMapping;

/** Client fields a CSV column can fill, in the order the mapping step lists them. */
export const IMPORT_FIELDS: { field: ImportField; label: string; help?: string }[] = [
  { field: 'name', label: 'Name', help: 'Required. The company or person you bill.' },
  { field: 'contactName', label: 'Contact name' },
  { field: 'email', label: 'Email' },
  { field: 'phone', label: 'Phone' },
  { field: 'address', label: 'Address' },
  { field: 'country', label: 'Country', help: 'Names like “Germany” or codes like “DE”.' },
  { field: 'taxIdLabel', label: 'Tax ID label' },
  { field: 'taxId', label: 'Tax ID' },
  { field: 'defaultCurrency', label: 'Currency', help: 'Three-letter codes like “EUR”.' },
  { field: 'paymentTerms', label: 'Payment terms', help: 'Days, like “30” or “Net 30”.' },
  { field: 'notes', label: 'Private notes' },
];

/**
 * Points a field at a column (or at nothing, with null). A column feeds one field
 * at a time, so any other field using that column is cleared.
 */
export function assignColumn(m: ClientImportMapping, field: ImportField, column: number | null): ClientImportMapping {
  const next: ClientImportMapping = {};
  for (const { field: f } of IMPORT_FIELDS) {
    const col = m[f];
    if (f === field || col == null || col === column) continue;
    next[f] = col;
  }
  if (column != null) next[field] = column;
  return next;
}

/** The field a column feeds, if any. */
export function fieldForColumn(m: ClientImportMapping, column: number): ImportField | undefined {
  return IMPORT_FIELDS.find(({ field }) => m[field] === column)?.field;
}

/** Headers no field uses; they are left out of the import. */
export function unusedColumns(headers: string[], m: ClientImportMapping): string[] {
  return headers.filter((_, i) => fieldForColumn(m, i) === undefined);
}

/** Whether the mapping can be imported: the name column is required. */
export function canImport(m: ClientImportMapping): boolean {
  return m.name != null;
}

/** Whether two mappings send the same columns to the same fields. */
export function sameMapping(a: ClientImportMapping, b: ClientImportMapping): boolean {
  return IMPORT_FIELDS.every(({ field }) => (a[field] ?? null) === (b[field] ?? null));
}
