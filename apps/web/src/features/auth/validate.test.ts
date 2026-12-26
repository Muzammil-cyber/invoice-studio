import { ApiError } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { isSessionExpired } from './session';
import { checkAccount, checkNewPassword } from './validate';

describe('checkAccount', () => {
  it('accepts a complete account', () => {
    expect(checkAccount({ name: 'Ada', email: 'ada@example.com', password: 'long enough!' })).toEqual({});
  });
  it('reports each missing or invalid field', () => {
    expect(Object.keys(checkAccount({ name: ' ', email: 'ada', password: 'short' })).sort()).toEqual([
      'email',
      'name',
      'password',
    ]);
  });
});

describe('checkNewPassword', () => {
  it('needs a long password typed twice', () => {
    expect(checkNewPassword({ newPassword: 'short', confirm: 'short' })).toHaveProperty('newPassword');
    expect(checkNewPassword({ newPassword: 'long enough!', confirm: 'long enough?' })).toHaveProperty('confirm');
    expect(checkNewPassword({ newPassword: 'long enough!', confirm: 'long enough!' })).toEqual({});
  });
});

describe('isSessionExpired', () => {
  it('treats a 401 inside the app as an expired session', () => {
    expect(isSessionExpired(new ApiError(401, undefined), '/invoices')).toBe(true);
  });
  it('ignores wrong passwords on the sign-in page and other errors', () => {
    expect(isSessionExpired(new ApiError(401, undefined), '/login')).toBe(false);
    expect(isSessionExpired(new ApiError(403, undefined), '/invoices')).toBe(false);
    expect(isSessionExpired(new Error('x'), '/invoices')).toBe(false);
  });
});
