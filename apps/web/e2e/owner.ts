import { fileURLToPath } from 'node:url';

/** The owner every browser test signs in as. Created by e2e/auth.setup.ts on a fresh database. */
export const owner = {
  name: 'Erin Example',
  email: 'e2e@example.com',
  password: 'e2e password 1234',
  business: 'Example Studio',
  currency: 'EUR',
};

/** Where the signed-in session is saved for the other specs (gitignored). */
export const ownerStatePath = fileURLToPath(new URL('../../../.out/e2e-auth/owner.json', import.meta.url));

/** A browser context with no session, for specs about signing in and out. */
export const signedOut = { cookies: [], origins: [] };
