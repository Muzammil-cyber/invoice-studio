import { readFile } from 'node:fs/promises';
import { expect, type Page, test } from '@playwright/test';

// Wave 2 finance end to end: import a CSV bank statement (map → check → import,
// then the same file again is all duplicates), reconcile a payment deposit with
// its statement row, and read the reports with a CSV download.

const iso = (d: Date) =>
  `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
const today = () => iso(new Date());
const daysAgo = (n: number) => {
  const d = new Date();
  d.setDate(d.getDate() - n);
  return iso(d);
};

async function account(page: Page, name: string, currency = 'USD') {
  const res = await page.request.post('/api/v1/accounts', {
    data: { name, kind: 'bank', currency, openingBalance: '100.00', openingDate: daysAgo(30) },
  });
  expect(res.status(), await res.text()).toBe(201);
  return (await res.json()) as { id: string };
}

async function upload(page: Page, csv: string) {
  await page
    .getByLabel('CSV statement')
    .setInputFiles({ name: 'statement.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) });
}

test('import a CSV statement, then the same file again skips every row', async ({ page }) => {
  const stamp = Date.now();
  const a = await account(page, `Main bank ${stamp}`);
  const csv = [
    'Date,Details,Amount,Balance,Reference',
    `${daysAgo(3)},Example Hosting ${stamp},-20.00,80.00,`,
    `${daysAgo(2)},Coffee ${stamp},-4.50,75.50,`,
    `${daysAgo(1)},Client transfer ${stamp},"1,000.00",1075.50,INV-${stamp}`,
    'Totals,,,,',
  ].join('\n');

  await page.goto(`/accounts/${a.id}`);
  await page.getByRole('link', { name: 'Import CSV' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Import a bank statement' })).toBeVisible();
  await upload(page, csv);

  // Columns are matched from their names; the date format from the cells.
  await expect(page.getByRole('combobox', { name: 'Date column' })).toHaveValue('0');
  await expect(page.getByRole('combobox', { name: 'Description column' })).toHaveValue('1');
  await expect(page.getByRole('combobox', { name: 'Amount column' })).toHaveValue('2');
  await expect(page.getByRole('combobox', { name: 'Balance column' })).toHaveValue('3');
  await expect(page.getByRole('combobox', { name: 'Date format' })).toHaveValue('YYYY-MM-DD');
  await expect(page.getByTestId('import-summary')).toHaveText(
    '3 to import · 0 already on the account · 1 with problems',
  );
  await expect(page.getByRole('table', { name: 'Statement rows' })).toContainText('$1,000.00');

  await page.getByRole('button', { name: 'Import 3 transactions' }).click();
  await expect(page.getByTestId('import-result')).toHaveText('Imported 3 transactions.');

  // The same file again: everything is already on the account.
  await page.getByRole('button', { name: 'Import another file' }).click();
  await upload(page, csv);
  await expect(page.getByTestId('import-summary')).toHaveText(
    '0 to import · 3 already on the account · 1 with problems',
  );
  await expect(page.getByRole('button', { name: 'Import 0 transactions' })).toBeDisabled();

  // The account shows the imported rows.
  await page.goto(`/accounts/${a.id}`);
  await expect(page.getByTestId('account-balance')).toHaveText('$1,075.50');
  const rows = page.getByRole('region', { name: 'Transactions' }).getByRole('row');
  await expect(rows.filter({ hasText: `Client transfer ${stamp}` })).toContainText('Imported');
});

test('reconcile a payment deposit with its statement row', async ({ page }) => {
  const stamp = Date.now();
  const a = await account(page, `Reconcile bank ${stamp}`);
  const client = await (await page.request.post('/api/v1/clients', { data: { name: `Initech ${stamp}` } })).json();
  const pay = await page.request.post('/api/v1/payments', {
    data: { clientId: client.id, currency: 'USD', amount: '500.00', receivedOn: daysAgo(2) },
  });
  expect(pay.status(), await pay.text()).toBe(201);
  const payment = await pay.json();
  const st = await page.request.post(`/api/v1/payments/${payment.id}/settlements`, {
    data: { accountId: a.id, settledOn: daysAgo(2), amountCredited: '500.00' },
  });
  expect(st.status(), await st.text()).toBe(201);

  // The bank shows the deposit a day later.
  await page.goto(`/accounts/${a.id}/import`);
  await upload(page, `Date,Description,Amount,Balance\n${daysAgo(1)},INITECH PAYMENT ${stamp},500.00,600.00\n`);
  await page.getByRole('button', { name: 'Import 1 transaction' }).click();
  await expect(page.getByTestId('import-result')).toHaveText('Imported 1 transaction.');
  await page.getByRole('link', { name: 'Reconcile' }).click();

  // Until it is matched the money counts twice.
  await expect(page.getByTestId('statement-balance')).toHaveText('$600.00');
  await expect(page.getByTestId('book-balance')).toHaveText('$1,100.00');
  const row = page.getByRole('table', { name: 'Transactions not reconciled' }).getByRole('row', {
    name: new RegExp(`INITECH PAYMENT ${stamp}`),
  });
  await expect(row).toContainText('Payment deposit');
  await expect(row).toContainText('1 day apart');
  await row
    .getByRole('button', { name: /^Match with/ })
    .first()
    .click();

  await expect(page.getByTestId('book-balance')).toHaveText('$600.00');
  await expect(page.getByTestId('recon-difference')).toHaveText('$0.00');
  await expect(page.getByText('The statement and your books agree.')).toBeVisible();

  // The deposit is reconciled; the statement row is kept, marked as matched.
  await page.goto(`/accounts/${a.id}`);
  await expect(page.getByTestId('account-balance')).toHaveText('$600.00');
  const rows = page.getByRole('region', { name: 'Transactions' }).getByRole('row');
  await expect(rows.filter({ hasText: new RegExp(`Initech ${stamp}`) }).first()).toContainText('Reconciled');
});

test('reports show figures per currency and download as CSV', async ({ page }) => {
  const stamp = Date.now();
  const client = await (await page.request.post('/api/v1/clients', { data: { name: `Umbrella ${stamp}` } })).json();
  for (const [currency, amount] of [
    ['USD', '120.00'],
    ['EUR', '80.00'],
  ]) {
    const res = await page.request.post('/api/v1/payments', {
      data: { clientId: client.id, currency, amount, receivedOn: today() },
    });
    expect(res.status(), await res.text()).toBe(201);
  }
  const exp = await page.request.post('/api/v1/expenses', {
    data: { date: today(), amount: '15.00', currency: 'EUR', vendor: `Example Books ${stamp}` },
  });
  expect(exp.status(), await exp.text()).toBe(201);

  await page.goto('/');
  await page.getByRole('link', { name: 'Reports', exact: true }).first().click();
  await expect(page.getByRole('heading', { level: 1, name: 'Reports' })).toBeVisible();
  await expect(page.getByTestId('basis-note')).toContainText('never added together');

  // Per currency: a column for each, and no converted total.
  const summary = page.getByRole('table', { name: 'Income and expenses' });
  await expect(summary.getByRole('columnheader', { name: 'EUR' })).toBeVisible();
  await expect(summary.getByRole('columnheader', { name: 'USD' })).toBeVisible();
  await expect(summary.getByRole('columnheader', { name: /^Total in/ })).toHaveCount(0);
  const clients = page.getByRole('table', { name: 'By client' });
  const umbrella = clients.getByRole('row', { name: new RegExp(`Umbrella ${stamp}`) });
  await expect(umbrella).toContainText('$120.00');
  await expect(umbrella).toContainText('€80.00');

  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('region', { name: 'By client' }).getByRole('link', { name: 'Download CSV' }).click(),
  ]);
  expect(download.suggestedFilename()).toMatch(/^report-clients-\d{4}-\d{2}-\d{2}-to-\d{4}-\d{2}-\d{2}\.csv$/);
  const file = (await readFile((await download.path()) ?? '', 'utf8')).replace(/^\uFEFF/, '');
  expect(file.split('\n')[0]).toBe('Client,Currency,Income,Expenses,Operating surplus,Note');
  expect(file).toContain(`Umbrella ${stamp},EUR,80.00,0.00,80.00,`);
  expect(file).toContain(`Umbrella ${stamp},USD,120.00,0.00,120.00,`);
  expect(file).not.toContain('Rates used');
});
