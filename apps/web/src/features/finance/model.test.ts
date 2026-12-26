import { describe, expect, it } from 'vitest';
import {
  accountKindLabel,
  cleanAmount,
  describeBasis,
  directionFor,
  isNegative,
  isZeroAmount,
  signedAmount,
} from './model';

describe('finance model', () => {
  it('writes the sign the user chose without calculating', () => {
    expect(signedAmount('out', '25.00')).toBe('-25.00');
    expect(signedAmount('out', '-25.00')).toBe('-25.00');
    expect(signedAmount('in', '-25.00')).toBe('25.00');
    expect(signedAmount('in', ' 1,250.50 ')).toBe('1250.50');
    expect(signedAmount('out', '')).toBe('');
  });

  it('cleans typed amounts', () => {
    expect(cleanAmount(' 1 000,000.25')).toBe('1000000.25');
  });

  it('knows the direction of each kind', () => {
    expect(directionFor('deposit')).toBe('in');
    expect(directionFor('fee')).toBe('out');
    expect(directionFor('withdrawal')).toBe('out');
    expect(directionFor('adjustment')).toBeNull();
  });

  it('reads signs and zeros from server strings', () => {
    expect(isNegative('-0.50')).toBe(true);
    expect(isNegative('0.50')).toBe(false);
    expect(isZeroAmount('0.00')).toBe(true);
    expect(isZeroAmount('-0.000')).toBe(true);
    expect(isZeroAmount('0')).toBe(true);
    expect(isZeroAmount('0.01')).toBe(false);
  });

  it('labels kinds and bases', () => {
    expect(accountKindLabel('wallet')).toBe('Wallet');
    expect(describeBasis('none', 'USD', '1 Jan')).toMatch(/never added together/);
    expect(describeBasis('latest', 'USD', '1 Jan 2027')).toBe('Converted to USD at the rates on 1 Jan 2027.');
    expect(describeBasis('transaction_date', 'EUR', '1 Jan 2027')).toMatch(/each amount's own date/);
  });
});
