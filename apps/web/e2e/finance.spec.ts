import { expect, test } from '@playwright/test';

// Phase 5 end to end: enter a market rate by hand → add a EUR account → record
// where a USD payment landed, with a fee → see the balance, the fee as its own
// transaction, the FX difference, and the account on the dashboard.

const today = () => {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
};

test('USD payment lands in a EUR account with a fee: balance, FX difference and dashboard', async ({ page }) => {
  const stamp = Date.now();
  const clientName = `Globex ${stamp}`;
  const accountName = `EUR wallet ${stamp}`;

  // A client and a $1,000 payment from them (their own UIs are covered elsewhere).
  const client = await (await page.request.post('/api/v1/clients', { data: { name: clientName } })).json();
  const pay = await page.request.post('/api/v1/payments', {
    data: { clientId: client.id, currency: 'USD', amount: '1000.00', receivedOn: today() },
  });
  expect(pay.status(), await pay.text()).toBe(201);

  // Settings → Finance: no provider in tests, so enter today's USD→EUR rate by hand.
  await page.goto('/settings/finance');
  await expect(page.getByText('None (rates are entered by hand)')).toBeVisible();
  await page.getByLabel('Base currency').selectOption('USD');
  await page.getByLabel('Quote currency').selectOption('EUR');
  await page.getByRole('textbox', { name: /^Rate \(1 USD = \? EUR\)/ }).fill('0.92');
  await page.getByLabel('Rate date').fill(today());
  await page.getByRole('button', { name: 'Save rate' }).click();
  await expect(page.getByText('Rate saved.')).toBeVisible();
  await expect(page.getByRole('table', { name: 'Stored rates' }).getByText('Entered by hand').first()).toBeVisible();

  // Add the account.
  await page.goto('/accounts');
  await page.getByRole('button', { name: 'Add account' }).first().click();
  const add = page.getByRole('dialog', { name: 'Add account' });
  await add.getByRole('textbox', { name: 'Name' }).fill(accountName);
  await add.getByRole('combobox', { name: 'Type' }).selectOption('wallet');
  await add.getByRole('combobox', { name: 'Currency' }).selectOption('EUR');
  await add.getByRole('button', { name: 'Add account' }).click();
  await expect(page.getByRole('heading', { level: 1, name: accountName })).toBeVisible();
  await expect(page.getByTestId('account-balance')).toHaveText('€0.00');

  // Record where the payment landed: €915 credited, €10 fee.
  await page.getByRole('button', { name: 'Record payment deposit' }).click();
  const settle = page.getByRole('dialog', { name: 'Record where a payment landed' });
  const option = settle.locator('option', { hasText: clientName });
  await expect(option).toHaveCount(1);
  await settle.getByRole('combobox', { name: 'Payment' }).selectOption((await option.getAttribute('value')) ?? '');
  await settle.getByRole('textbox', { name: /^Amount credited/ }).fill('915');
  await settle.getByRole('textbox', { name: /^Fee/ }).fill('10');
  // The server works out the figures: gross €925 vs €920 at the market rate.
  const figures = settle.getByRole('status', { name: 'Settlement figures' });
  await expect(figures).toContainText('$1,000.00 landed as €925.00');
  await expect(figures).toContainText('market rate 0.92');
  await expect(figures).toContainText('FX gain of €5.00');
  await settle.getByRole('button', { name: 'Record deposit' }).click();
  await expect(settle).toBeHidden();

  await expect(page.getByTestId('account-balance')).toHaveText('€915.00');
  const rows = page.getByRole('region', { name: 'Transactions' }).getByRole('row');
  await expect(rows.filter({ hasText: 'Fee on payment from' })).toContainText('-€10.00');
  await expect(rows.filter({ hasText: 'Deposit' }).filter({ hasText: clientName })).toContainText('€925.00');

  // The payment shows where it landed, with the FX difference.
  await rows
    .filter({ hasText: 'Deposit' })
    .filter({ hasText: clientName })
    .getByRole('link', { name: 'Open payment' })
    .click();
  const landed = page.getByRole('region', { name: 'Where it landed' });
  await expect(landed).toContainText(accountName);
  await expect(landed).toContainText('€5.00');

  // Dashboard: per currency by default; converted only once a basis is picked.
  await page.goto('/');
  await expect(page.getByTestId('basis-note')).toContainText('never added together');
  const balances = page.getByRole('table', { name: 'Account balances' });
  await expect(balances.getByRole('row', { name: new RegExp(accountName) })).toContainText('€915.00');
  const flows = page.getByRole('table', { name: 'Money in and out' });
  await expect(flows.getByRole('row', { name: /FX gains and losses/ })).toBeVisible();
  await expect(flows.getByRole('row', { name: /On client payments/ })).toBeVisible();
  await expect(flows.getByRole('columnheader', { name: /^Total in/ })).toHaveCount(0);

  await page.getByRole('radio', { name: 'Latest rates' }).check({ force: true });
  await expect(page).toHaveURL(/basis=latest/);
  await expect(page.getByTestId('basis-note')).toContainText('at the rates on');
  await expect(flows.getByRole('columnheader', { name: /^Total in/ })).toBeVisible();
  await page.getByText(/^Rates used/).click();
  await expect(page.getByText(/1 USD = 0\.92 EUR/).first()).toBeVisible();
});
