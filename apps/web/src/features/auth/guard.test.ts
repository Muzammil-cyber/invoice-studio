import { describe, expect, it } from 'vitest';
import { authRedirect, safeRedirect } from './guard';

const fresh = { setupRequired: true, signedIn: false };
const signedOut = { setupRequired: false, signedIn: false };
const signedIn = { setupRequired: false, signedIn: true };

describe('authRedirect', () => {
  it('sends everyone to setup until an owner exists', () => {
    expect(authRedirect(fresh, '/', '/')).toEqual({ to: '/setup' });
    expect(authRedirect(fresh, '/login', '/login')).toEqual({ to: '/setup' });
    expect(authRedirect(fresh, '/setup', '/setup')).toBeNull();
  });

  it('sends signed-out visitors to sign in, remembering where they were going', () => {
    expect(authRedirect(signedOut, '/invoices', '/invoices?status=draft')).toEqual({
      to: '/login',
      search: { redirect: '/invoices?status=draft' },
    });
    expect(authRedirect(signedOut, '/', '/')).toEqual({ to: '/login', search: {} });
    expect(authRedirect(signedOut, '/login', '/login')).toBeNull();
    expect(authRedirect(signedOut, '/setup', '/setup')).toEqual({ to: '/login' });
  });

  it('keeps signed-in owners out of sign-in and setup', () => {
    expect(authRedirect(signedIn, '/login', '/login?redirect=/x')).toEqual({ to: '/' });
    expect(authRedirect(signedIn, '/setup', '/setup')).toEqual({ to: '/' });
    expect(authRedirect(signedIn, '/design', '/design?template=grid')).toBeNull();
  });
});

describe('safeRedirect', () => {
  it('allows in-app paths', () => {
    expect(safeRedirect('/invoices?status=draft')).toBe('/invoices?status=draft');
  });
  it.each([
    undefined,
    '',
    'https://evil.example',
    '//evil.example',
    '/\\evil.example',
    'invoices',
    '/login',
    '/setup?x',
  ])('falls back to the dashboard for %s', (target) => {
    expect(safeRedirect(target)).toBe('/');
  });
});
