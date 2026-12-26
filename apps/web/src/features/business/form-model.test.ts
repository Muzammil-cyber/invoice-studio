import { ApiError, type BusinessProfile } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { emptyForm, fieldErrors, newRow, toForm, toInput, unmappedErrors } from './form-model';

const profile: BusinessProfile = {
  id: 'p1',
  name: 'Loya Studio',
  tagline: 'Software engineering',
  address: '12 Canal View\nLahore',
  country: 'PK',
  defaultCurrency: 'PKR',
  defaultPaymentTerms: 30,
  defaultTemplateId: 'margin',
  paymentDetails: [
    { label: 'Bank', value: 'Meezan' },
    { label: 'IBAN', value: 'PK00' },
  ],
  invoicePrefix: 'LS',
  invoiceNumberFormat: '{prefix}{seq:4}',
  isDefault: true,
  numberExample: 'LS0001',
  createdAt: '2027-01-01T00:00:00Z',
  updatedAt: '2027-01-01T00:00:00Z',
};

describe('form mapping', () => {
  it('round-trips a saved profile', () => {
    const { input } = toInput(toForm(profile));
    expect(input).toMatchObject({
      name: 'Loya Studio',
      tagline: 'Software engineering',
      legalName: '',
      country: 'PK',
      defaultCurrency: 'PKR',
      defaultPaymentTerms: 30,
      defaultTemplateId: 'margin',
      paymentDetails: profile.paymentDetails,
      invoicePrefix: 'LS',
      invoiceNumberFormat: '{prefix}{seq:4}',
    });
  });

  it('starts new profiles with sensible defaults', () => {
    const { input } = toInput(emptyForm());
    expect(input).toMatchObject({
      defaultCurrency: 'USD',
      defaultPaymentTerms: 14,
      defaultTemplateId: 'grid',
      invoiceNumberFormat: '{prefix}-{year}-{seq:3}',
      paymentDetails: [],
    });
  });

  it('trims text, drops empty payment rows and remembers which rows were sent', () => {
    const f = emptyForm();
    const a = newRow('  Bank ', ' Meezan ');
    const blank = newRow(' ', '');
    const b = newRow('', 'only a value');
    f.name = '  Loya  ';
    f.paymentDetails = [a, blank, b];
    const { input, rowKeys } = toInput(f);
    expect(input.name).toBe('Loya');
    expect(input.paymentDetails).toEqual([
      { label: 'Bank', value: 'Meezan' },
      { label: '', value: 'only a value' },
    ]);
    expect(rowKeys).toEqual([a.key, b.key]);
  });

  it('sends an out-of-range value for terms that are not a whole number', () => {
    const f = emptyForm();
    f.defaultPaymentTerms = '1.5';
    expect(toInput(f).input.defaultPaymentTerms).toBe(-1);
    f.defaultPaymentTerms = ' 7 ';
    expect(toInput(f).input.defaultPaymentTerms).toBe(7);
  });
});

describe('fieldErrors', () => {
  const err = new ApiError(422, {
    detail: 'Some details need fixing.',
    errors: [
      { location: 'body.email', message: 'Enter an email address like name@example.com.' },
      { location: 'body.paymentDetails[1].label', message: 'Enter a label.' },
      { location: 'body.defaultPaymentTerms', message: 'expected number <= 365' },
      { location: 'body.tagline', message: 'expected length <= 200' },
      { location: 'body.paymentDetails', message: 'expected array length <= 12' },
      { location: 'body.somethingNew', message: 'A rule the form does not know.' },
    ],
  });

  it('maps API locations to fields and rows, in plain words', () => {
    const fe = fieldErrors(err, ['row-a', 'row-b']);
    expect(fe.email).toBe('Enter an email address like name@example.com.');
    expect(fe['paymentDetails.row-b.label']).toBe('Enter a label.');
    expect(fe.defaultPaymentTerms).toBe('Enter a number of days from 0 to 365.');
    expect(fe.tagline).toBe('Use at most 200 characters.');
    expect(fe.paymentDetails).toBe('Use at most 12 payment detail rows.');
    expect(unmappedErrors(fe, ['email', 'tagline', 'defaultPaymentTerms', 'paymentDetails'])).toEqual([
      'A rule the form does not know.',
    ]);
  });

  it('ignores errors that are not API problems', () => {
    expect(fieldErrors(new Error('offline'), [])).toEqual({});
  });
});
