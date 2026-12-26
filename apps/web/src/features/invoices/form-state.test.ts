import type { Invoice } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import {
  emptyLine,
  fieldErrors,
  fromInvoice,
  type LineState,
  move,
  newForm,
  patch,
  removeLine,
  toDraftInput,
} from './form-state';
import { listItems } from './pickers';

const line = (description: string, quantity = '1', unitPrice = '10'): LineState => ({
  ...emptyLine(),
  description,
  quantity,
  unitPrice,
});

const invoice: Invoice = {
  id: 'inv-1',
  businessProfileId: 'bp-1',
  businessName: 'Northwind Studio',
  clientId: 'cl-1',
  clientName: 'Northwind',
  status: 'draft',
  displayStatus: 'draft',
  number: null,
  title: 'Invoice',
  currency: 'USD',
  issueDate: '2027-01-05',
  dueDate: '2027-01-19',
  reference: 'PO-7',
  notes: 'Thanks',
  footer: '',
  templateId: 'grid',
  taxBase: 'before_discount',
  discount: { kind: 'percent', value: '10' },
  lines: [{ description: 'Dev', details: 'API', quantity: '20', unit: 'hrs', unitPrice: '47.50', amount: '950.00' }],
  taxes: [{ name: 'GST', rate: '17', amount: '161.50' }],
  charges: [{ name: 'Courier', amount: '25.00' }],
  subtotal: '950.00',
  discountTotal: '95.00',
  taxable: '950.00',
  taxTotal: '161.50',
  chargeTotal: '25.00',
  total: '1041.50',
  amountPaid: '0.00',
  balance: '1041.50',
  issuedAt: null,
  voidedAt: null,
  voidReason: '',
  replacesInvoiceId: null,
  createdAt: '2027-01-05T10:00:00Z',
  updatedAt: '2027-01-05T10:00:00Z',
};

describe('form ↔ API mapping', () => {
  it('round-trips a saved draft', () => {
    const { input } = toDraftInput(fromInvoice(invoice));
    expect(input).toEqual({
      businessProfileId: 'bp-1',
      clientId: 'cl-1',
      currency: 'USD',
      issueDate: '2027-01-05',
      dueDate: '2027-01-19',
      title: 'Invoice',
      reference: 'PO-7',
      notes: 'Thanks',
      footer: '',
      templateId: 'grid',
      taxBase: 'before_discount',
      discount: { kind: 'percent', value: '10' },
      lines: [{ description: 'Dev', details: 'API', quantity: '20', unit: 'hrs', unitPrice: '47.50' }],
      taxes: [{ name: 'GST', rate: '17' }],
      charges: [{ name: 'Courier', amount: '25.00' }],
    });
  });

  it('sends line and charge sources back unchanged', () => {
    const billed: Invoice = {
      ...invoice,
      lines: invoice.lines.map((l) => ({ ...l, source: 'work_log:wl-1' })),
      charges: [{ name: 'Courier', amount: '25.00', source: 'expense:ex-1' }],
    };
    const { input } = toDraftInput(fromInvoice(billed));
    expect(input.lines[0]?.source).toBe('work_log:wl-1');
    expect(input.charges?.[0]?.source).toBe('expense:ex-1');
  });

  it('leaves defaults to the server for a new invoice', () => {
    const { input, lineKeys } = toDraftInput(newForm({ clientId: 'cl-1' }));
    expect(input).toEqual({
      clientId: 'cl-1',
      reference: '',
      taxBase: 'after_discount',
      lines: [],
      taxes: [],
      charges: [],
    });
    expect(lineKeys).toEqual([]);
  });

  it('sends no discount when none is chosen and trims values', () => {
    const f = {
      ...fromInvoice(invoice),
      discountKind: 'none' as const,
      title: '  ',
      lines: [line('  Design ', ' 2 ', ' 5 ')],
    };
    const { input } = toDraftInput(f);
    expect(input.discount).toBeUndefined();
    expect(input.title).toBeUndefined();
    expect(input.lines[0]).toMatchObject({ description: 'Design', quantity: '2', unitPrice: '5' });
  });

  it('skips untouched blank rows and keeps the mapping to the rest', () => {
    const a = line('A');
    const blank = emptyLine();
    const c = line('C');
    const { input, lineKeys } = toDraftInput({ ...newForm({ clientId: 'x' }), lines: [a, blank, c] });
    expect(input.lines.map((l) => l.description)).toEqual(['A', 'C']);
    expect(lineKeys).toEqual([a.key, c.key]);
  });
});

describe('fieldErrors', () => {
  it('maps API locations to rows by key, skipping blank rows', () => {
    const a = line('A');
    const blank = emptyLine();
    const c = line('C', '0');
    const f = { ...newForm({ clientId: 'x' }), lines: [a, blank, c], taxes: [{ key: 't1', name: '', rate: '5' }] };
    const { lineKeys } = toDraftInput(f);
    const errors = fieldErrors(
      {
        errors: [
          { location: 'body.lines[1].quantity', message: 'the quantity must be greater than 0' },
          { location: 'body.taxes[0].name', message: 'give the tax a name' },
          { location: 'body.clientId', message: 'no client has this id' },
          { location: 'body.discount.value', message: 'too big' },
          { location: 'body.lines[9].quantity', message: 'unknown row' },
        ],
      },
      f,
      lineKeys,
    );
    expect(errors).toEqual({
      [`lines.${c.key}.quantity`]: 'the quantity must be greater than 0',
      'taxes.t1.name': 'give the tax a name',
      clientId: 'no client has this id',
      'discount.value': 'too big',
    });
  });

  it('handles problems without field errors', () => {
    expect(fieldErrors(undefined, newForm(), [])).toEqual({});
    expect(fieldErrors({ errors: [{ location: 'body.lines', message: 'add a line' }] }, newForm(), [])).toEqual({
      lines: 'add a line',
    });
  });
});

describe('line editing', () => {
  const [a, b, c] = [line('A'), line('B'), line('C')];

  it('moves rows up and down within bounds', () => {
    expect(move([a, b, c], 0, 1).map((l) => l.description)).toEqual(['B', 'A', 'C']);
    expect(move([a, b, c], 2, -1).map((l) => l.description)).toEqual(['A', 'C', 'B']);
    const same = [a, b, c];
    expect(move(same, 0, -1)).toBe(same);
    expect(move(same, 2, 1)).toBe(same);
  });

  it('patches one row by key', () => {
    const next = patch([a, b], b.key, { unitPrice: '99' });
    expect(next[0]).toBe(a);
    expect(next[1]).toMatchObject({ description: 'B', unitPrice: '99' });
  });

  it('always keeps one line', () => {
    expect(removeLine([a, b], a.key)).toEqual([b]);
    const left = removeLine([a], a.key);
    expect(left).toHaveLength(1);
    expect(left[0]?.description).toBe('');
  });
});

describe('picker lists', () => {
  it('accepts { items } and bare arrays, dropping malformed rows', () => {
    expect(listItems({ items: [{ id: '1', name: 'A', isDefault: true }, { id: 2 }] })).toEqual([
      { id: '1', name: 'A', isDefault: true },
    ]);
    expect(listItems([{ id: '1', name: 'A' }])).toEqual([{ id: '1', name: 'A' }]);
    expect(listItems(null)).toEqual([]);
    expect(listItems({ nope: true })).toEqual([]);
  });
});
