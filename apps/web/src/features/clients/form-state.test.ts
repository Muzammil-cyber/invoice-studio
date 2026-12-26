import { ApiError, type Client } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { countryName, countryOptions } from './countries';
import { emptyClient, fromClient, serverFieldErrors, toBody } from './form-state';

describe('toBody', () => {
  it('requires a name', () => {
    const r = toBody({ ...emptyClient, name: '   ' });
    expect(r.ok).toBe(false);
    if (!r.ok) expect(r.errors.name).toBeTruthy();
  });

  it('trims values and leaves empty payment terms out', () => {
    const r = toBody({ ...emptyClient, name: ' Acme ', email: ' a@acme.example ', country: 'DE' });
    expect(r).toEqual({
      ok: true,
      body: expect.objectContaining({ name: 'Acme', email: 'a@acme.example', country: 'DE' }),
    });
    if (r.ok) expect('paymentTerms' in r.body).toBe(false);
  });

  it('accepts whole days from 0 to 365', () => {
    for (const [terms, ok] of [
      ['0', true],
      ['30', true],
      ['365', true],
      ['366', false],
      ['-1', false],
      ['7.5', false],
      ['thirty', false],
    ] as const) {
      const r = toBody({ ...emptyClient, name: 'A', paymentTerms: terms });
      expect(r.ok, terms).toBe(ok);
      if (r.ok) expect(r.body.paymentTerms).toBe(Number(terms));
    }
  });
});

describe('fromClient', () => {
  it('turns null payment terms into an empty field', () => {
    const c = { ...emptyClient, id: '1', paymentTerms: null } as unknown as Client;
    expect(fromClient(c).paymentTerms).toBe('');
    expect(fromClient({ ...c, paymentTerms: 14 }).paymentTerms).toBe('14');
  });
});

describe('serverFieldErrors', () => {
  it('maps body locations to fields and ignores the rest', () => {
    const err = new ApiError(422, {
      detail: 'Check the highlighted fields.',
      errors: [
        { location: 'body.email', message: 'Not an email' },
        { location: 'body.email', message: 'second message is ignored' },
        { location: 'body.unknown', message: 'x' },
        { location: 'query.q', message: 'y' },
        { location: 'body.defaultCurrency', message: 'Unknown currency' },
      ],
    });
    expect(serverFieldErrors(err)).toEqual({ email: 'Not an email', defaultCurrency: 'Unknown currency' });
  });

  it('returns nothing for other errors', () => {
    expect(serverFieldErrors(new ApiError(500, undefined))).toEqual({});
    expect(serverFieldErrors(new Error('offline'))).toEqual({});
  });
});

describe('countries', () => {
  it('names countries and sorts options by name', () => {
    expect(countryName('DE')).toMatch(/Germany|Deutschland/);
    expect(countryName('')).toBe('');
    const labels = countryOptions().map((o) => o.label);
    expect([...labels].sort((a, b) => a.localeCompare(b))).toEqual(labels);
  });
});
