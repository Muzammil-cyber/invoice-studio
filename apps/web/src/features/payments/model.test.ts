import { ApiError, type PaymentDetail } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import {
  buildPaymentInput,
  describePreview,
  fieldErrors,
  formProblems,
  isZero,
  normalizeAmount,
  type PaymentForm,
  todayISO,
} from './model';

const form = (over: Partial<PaymentForm> = {}): PaymentForm => ({
  clientId: 'c1',
  currency: 'USD',
  amount: '1,000.00',
  receivedOn: '2027-01-15',
  method: ' Wise ',
  reference: '',
  notes: '',
  allocations: [],
  ...over,
});

const detail = (over: Partial<PaymentDetail>): PaymentDetail => ({
  id: 'p1',
  clientId: 'c1',
  clientName: 'Acme',
  currency: 'USD',
  amount: '1000.00',
  allocated: '950.00',
  unallocated: '50.00',
  receivedOn: '2027-01-15',
  method: '',
  reference: '',
  notes: '',
  status: 'partial',
  voidReason: '',
  createdAt: '2027-01-15T00:00:00Z',
  updatedAt: '2027-01-15T00:00:00Z',
  allocations: [
    {
      id: 'a1',
      paymentId: 'p1',
      invoiceId: 'i1',
      invoiceNumber: 'INV-001',
      invoiceStatus: 'issued',
      currency: 'USD',
      amount: '950.00',
      released: false,
      createdAt: '2027-01-15T00:00:00Z',
    },
  ],
  ...over,
});

describe('buildPaymentInput', () => {
  it('sends amounts as typed decimal strings, without separators', () => {
    expect(buildPaymentInput(form({ invoiceId: 'i1' }))).toEqual({
      clientId: 'c1',
      currency: 'USD',
      amount: '1000.00',
      receivedOn: '2027-01-15',
      method: 'Wise',
      invoiceId: 'i1',
    });
  });

  it('uses explicit allocations instead of the invoice shortcut and skips blank ones', () => {
    const input = buildPaymentInput(
      form({
        invoiceId: 'i1',
        allocations: [
          { invoiceId: 'i1', amount: ' 600 ' },
          { invoiceId: 'i2', amount: '' },
        ],
      }),
      { dryRun: true },
    );
    expect(input.allocations).toEqual([{ invoiceId: 'i1', amount: '600' }]);
    expect(input.invoiceId).toBeUndefined();
    expect(input.dryRun).toBe(true);
  });
});

describe('formProblems', () => {
  it('asks for the basics before calling the server', () => {
    expect(formProblems(form({ clientId: '', amount: '', receivedOn: '' }))).toEqual({
      clientId: 'Choose who paid.',
      amount: 'Enter the amount received.',
      receivedOn: 'Enter the date the money arrived.',
    });
    expect(formProblems(form({ amount: 'ten' })).amount).toMatch(/as a number/);
    expect(formProblems(form())).toEqual({});
  });
});

describe('describePreview', () => {
  it("says how much becomes credit using the server's numbers", () => {
    const p = describePreview(detail({}));
    expect(p.applied).toEqual([{ invoice: 'INV-001', amount: '$950.00' }]);
    expect(p.credit).toBe('$50.00 becomes client credit');
  });

  it('has no credit line when everything is applied', () => {
    expect(describePreview(detail({ unallocated: '0.00' })).credit).toBeNull();
  });
});

describe('helpers', () => {
  it('recognises zero amounts from the server', () => {
    expect(isZero('0')).toBe(true);
    expect(isZero('0.00')).toBe(true);
    expect(isZero('0.01')).toBe(false);
    expect(isZero('10.00')).toBe(false);
  });

  it('normalizes typed amounts', () => {
    expect(normalizeAmount(' 1 234,5 ')).toBe('12345');
    expect(normalizeAmount('1,234.50')).toBe('1234.50');
  });

  it('formats today as YYYY-MM-DD in local time', () => {
    expect(todayISO(new Date(2027, 0, 5, 23, 30))).toBe('2027-01-05');
  });

  it('maps server error locations to fields', () => {
    const err = new ApiError(422, {
      detail: 'INV-001 has $100.00 left to pay.',
      errors: [{ location: 'body.allocations[0].amount', message: 'INV-001 has $100.00 left to pay.' }],
    });
    expect(fieldErrors(err)).toEqual({
      fields: { 'allocations[0].amount': 'INV-001 has $100.00 left to pay.' },
      message: 'INV-001 has $100.00 left to pay.',
    });
    expect(fieldErrors(null)).toEqual({ fields: {}, message: null });
  });
});
