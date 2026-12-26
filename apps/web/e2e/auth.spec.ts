import { expect, type Page, test } from '@playwright/test';
import { owner, signedOut } from './owner';

async function signIn(page: Page) {
  await page.getByLabel('Email').fill(owner.email);
  await page.getByLabel('Password').fill(owner.password);
  await page.getByRole('button', { name: 'Sign in' }).click();
}

test.describe('signed out', () => {
  // Each test gets its own session, so signing out never ends the shared one.
  test.use({ storageState: signedOut });

  test('opening a page asks you to sign in, then takes you there', async ({ page }) => {
    await page.goto('/clients');
    await expect(page).toHaveURL(/\/login\?redirect=%2Fclients$/);
    await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
    await expect(page.locator('body aside'), 'no sidebar on the sign-in page').toHaveCount(0);
    await signIn(page);
    await expect(page).toHaveURL(/\/clients$/);
    await expect(page.getByRole('link', { name: owner.name })).toBeVisible();
  });

  test('a wrong password says so and keeps you on the sign-in page', async ({ page }) => {
    await page.goto('/login');
    await page.getByLabel('Email').fill(owner.email);
    await page.getByLabel('Password').fill('not the right password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.getByRole('alert')).toContainText("That email and password don't match");
    await expect(page).toHaveURL(/\/login$/);
    // Signing in correctly afterwards works (and clears the failed attempt).
    await page.getByLabel('Password').fill(owner.password);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible();
  });

  test('signing out ends the session', async ({ page }) => {
    await page.goto('/login');
    await signIn(page);
    await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible();
    await page.getByRole('button', { name: 'Sign out' }).click();
    await expect(page).toHaveURL(/\/login$/);
    // The old session no longer opens the app.
    await page.goto('/design');
    await expect(page).toHaveURL(/\/login\?redirect=%2Fdesign$/);
    expect((await page.request.get('/api/v1/auth/me')).status()).toBe(401);
  });

  test('a session that ends elsewhere sends you to sign in on the next request', async ({ page }) => {
    await page.goto('/login');
    await signIn(page);
    await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible();
    // End the session behind the app's back, as signing out on another device
    // or the session expiring would.
    expect((await page.request.post('/api/v1/auth/logout')).status()).toBe(204);
    await page.getByRole('link', { name: 'Design Studio', exact: true }).click();
    await expect(page).toHaveURL(/\/login\?redirect=%2Fdesign/);
  });

  test('sign-in and setup pages are not reachable once signed in', async ({ page }) => {
    await page.goto('/login');
    await signIn(page);
    await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible();
    await page.goto('/setup');
    await expect(page).toHaveURL(/\/$/);
    await page.goto('/login');
    await expect(page).toHaveURL(/\/$/);
  });
});

// The real wizard runs against the server in auth.setup.ts whenever the e2e
// database is fresh (always in CI). This spec covers the wizard's steps and
// validation on every run, with the API answered as on a fresh install so the
// shared database is never touched.
test.describe('first-run setup', () => {
  test.use({ storageState: signedOut });

  test('walks through account and business, then lands on the dashboard', async ({ page }) => {
    let setupBody: Record<string, string> | undefined;
    await page.route('**/api/v1/auth/status', (route) =>
      route.fulfill({ json: { setupRequired: true, signedIn: false } }),
    );
    await page.route('**/api/v1/auth/setup', async (route) => {
      setupBody = route.request().postDataJSON();
      if (setupBody?.businessName === 'Taken') {
        return route.fulfill({
          status: 422,
          contentType: 'application/problem+json',
          json: {
            detail: 'Some details need fixing.',
            errors: [{ location: 'body.email', message: 'Use another email.' }],
          },
        });
      }
      return route.fulfill({ status: 201, json: { name: 'Sam Setup', email: 'sam@example.com' } });
    });
    // No real session exists, so the dashboard's data is answered as for a new install.
    await page.route('**/api/v1/invoices/summary', (route) =>
      route.fulfill({ json: { currencies: [], draftCount: 0, month: '2027-01' } }),
    );
    await page.route('**/api/v1/invoices?*', (route) => route.fulfill({ json: { items: [], totals: [] } }));
    await page.route('**/api/v1/finance/settings', (route) =>
      route.fulfill({
        json: {
          reportingCurrency: 'GBP',
          reportingCurrencyIsDefault: true,
          defaultBasis: 'none',
          provider: { id: 'none', name: 'None', configured: false },
        },
      }),
    );
    await page.route('**/api/v1/recurring-invoices**', (route) => route.fulfill({ json: [] }));
    await page.route('**/api/v1/finance/overview*', (route) => {
      const empty = { byCurrency: [] };
      return route.fulfill({
        json: {
          reportingCurrency: 'GBP',
          basis: 'none',
          from: '2027-01-01',
          to: '2027-01-31',
          asOf: '2027-01-15',
          accounts: [],
          balances: empty,
          invoiced: empty,
          invoicedCount: 0,
          collected: empty,
          expenses: empty,
          expenseCount: 0,
          operatingSurplus: empty,
          revenueByProject: [],
          outstanding: empty,
          outstandingCount: 0,
          overdue: empty,
          overdueCount: 0,
          moneyIn: empty,
          moneyOut: empty,
          fees: empty,
          feesBySource: [],
          fxGainLoss: empty,
          revenueByClient: [],
          monthlyIncome: [],
          ratesUsed: [],
        },
      });
    });
    // The sidebar asks whether AI is set up (it hides the Ask AI link when not).
    await page.route('**/api/v1/ai/status', (route) =>
      route.fulfill({
        json: {
          configured: false,
          provider: '',
          model: '',
          baseUrlHost: '',
          timeoutSeconds: 0,
          maxTokens: 0,
          features: [],
          rules: [],
        },
      }),
    );

    await page.goto('/invoices');
    await expect(page).toHaveURL(/\/setup$/);
    await expect(page.getByText('Step 1 of 2')).toBeVisible();

    // Mistakes are caught before moving on.
    await page.getByRole('button', { name: 'Continue' }).click();
    await expect(page.getByText('Enter your name.')).toBeVisible();
    await page.getByLabel('Your name').fill('Sam Setup');
    await page.getByLabel('Email').fill('sam@example.com');
    await page.getByLabel('Password').fill('short');
    await page.getByRole('button', { name: 'Continue' }).click();
    await expect(page.getByText('Use at least 10 characters.')).toBeVisible();
    await page.getByLabel('Password').fill('a long enough password');
    await page.getByRole('button', { name: 'Continue' }).click();

    await expect(page.getByText('Step 2 of 2')).toBeVisible();
    await page.getByLabel('Default currency').selectOption('GBP');

    // A server problem with the account sends you back to fix it.
    await page.getByLabel('Business name').fill('Taken');
    await page.getByRole('button', { name: 'Finish setup' }).click();
    await expect(page.getByText('Step 1 of 2')).toBeVisible();
    await expect(page.getByText('Use another email.')).toBeVisible();
    await page.getByRole('button', { name: 'Continue' }).click();

    await page.getByLabel('Business name').fill('Sam Studio');
    await page.getByRole('button', { name: 'Finish setup' }).click();
    await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Sam Setup' })).toBeVisible();
    expect(setupBody).toEqual({
      name: 'Sam Setup',
      email: 'sam@example.com',
      password: 'a long enough password',
      businessName: 'Sam Studio',
      defaultCurrency: 'GBP',
    });
  });
});

test('account settings show who is signed in', async ({ page }) => {
  await page.goto('/settings/account');
  await expect(page.getByText(owner.email)).toBeVisible();
  // A mistyped confirmation is caught before anything is sent. (Wrong current
  // passwords and real changes are covered by the API tests: changing it here
  // would end the session the other specs share.)
  await page.getByLabel('Current password').fill(owner.password);
  await page.locator('input[name="newPassword"]').fill('another long password');
  await page.locator('input[name="confirm"]').fill('another long passwort');
  await page.getByRole('button', { name: 'Change password' }).click();
  await expect(page.getByText("This doesn't match the new password.")).toBeVisible();
});
