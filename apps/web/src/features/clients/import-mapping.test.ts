import { describe, expect, it } from 'vitest';
import { assignColumn, canImport, fieldForColumn, IMPORT_FIELDS, sameMapping, unusedColumns } from './import-mapping';

describe('assignColumn', () => {
  it('points a field at a column', () => {
    expect(assignColumn({}, 'name', 2)).toEqual({ name: 2 });
  });

  it('moves a column from the field that had it', () => {
    const m = assignColumn({ name: 0, email: 1 }, 'contactName', 0);
    expect(m).toEqual({ email: 1, contactName: 0 });
    expect(canImport(m)).toBe(false);
  });

  it('replaces the column a field had', () => {
    expect(assignColumn({ name: 0, email: 1 }, 'email', 3)).toEqual({ name: 0, email: 3 });
  });

  it('clears a field with null', () => {
    expect(assignColumn({ name: 0, email: 1 }, 'email', null)).toEqual({ name: 0 });
  });

  it('keeps column 0 (not treated as empty)', () => {
    const m = assignColumn({ email: 0 }, 'name', 1);
    expect(m).toEqual({ email: 0, name: 1 });
  });

  it('does not change the mapping it was given', () => {
    const m = { name: 0 };
    assignColumn(m, 'email', 0);
    expect(m).toEqual({ name: 0 });
  });
});

describe('mapping helpers', () => {
  const headers = ['Company', 'E-mail', 'Owner', 'VAT'];

  it('finds the field for a column', () => {
    expect(fieldForColumn({ name: 0, taxId: 3 }, 3)).toBe('taxId');
    expect(fieldForColumn({ name: 0 }, 2)).toBeUndefined();
  });

  it('lists columns no field uses', () => {
    expect(unusedColumns(headers, { name: 0, email: 1 })).toEqual(['Owner', 'VAT']);
    expect(unusedColumns(headers, {})).toEqual(headers);
  });

  it('needs a name column to import', () => {
    expect(canImport({ email: 1 })).toBe(false);
    expect(canImport({ name: 0 })).toBe(true);
  });

  it('compares mappings field by field', () => {
    expect(sameMapping({ name: 0 }, { name: 0 })).toBe(true);
    expect(sameMapping({ name: 0 }, { name: 0, email: 1 })).toBe(false);
  });

  it('offers every server field once, with name first', () => {
    const fields = IMPORT_FIELDS.map((f) => f.field);
    expect(fields[0]).toBe('name');
    expect(new Set(fields).size).toBe(fields.length);
    expect(fields).toHaveLength(11);
  });
});
