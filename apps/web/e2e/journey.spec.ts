import { expect, type Page, test } from '@playwright/test';

// The core money flow, end to end through the UI against the real server:
// add a client → draft an invoice → issue it → overpay it → the extra becomes
// client credit → apply that credit to a second invoice.

async function addClient(page: Page, name: string) {
  await page.goto('/clients/new');
  await page.getByRole('textbox', { name: /^Name/ }).fill(name);
  await page.getByRole('button', { name: 'Add client' }).click();
  await expect(page).toHaveURL(/\/clients\/[0-9a-f-]{36}$/);
}

/** Creates and issues a one-line USD invoice; leaves the page on the issued invoice. */
async function issueInvoice(page: Page, client: string, quantity: string, rate: string) {
  await page.goto('/invoices/new');
  await page.getByRole('combobox', { name: /^Billed to/ }).selectOption({ label: client });
  await page.getByRole('button', { name: 'Create draft' }).click();
  await expect(page.getByRole('heading', { name: 'Draft invoice' })).toBeVisible();

  await page.getByRole('combobox', { name: 'Currency' }).selectOption('USD');
  await page.getByRole('textbox', { name: 'Description, line 1' }).fill('Backend development');
  await page.getByRole('textbox', { name: 'Quantity, line 1' }).fill(quantity);
  await page.getByRole('textbox', { name: 'Rate, line 1' }).fill(rate);
  await expect(page.getByRole('status')).toHaveText('Saved');

  await page.getByRole('button', { name: 'Issue invoice' }).click();
  const confirm = page.getByRole('dialog', { name: 'Issue this invoice?' });
  await confirm.getByRole('button', { name: 'Issue invoice' }).click();
  await expect(page.getByRole('heading', { level: 1, name: /^INV-\d{4}-\d{3,}$/ })).toBeVisible();
}

function payments(page: Page) {
  return page.getByRole('region', { name: 'Payments' });
}

async function expectAmounts(page: Page, amounts: { paid: string; balance: string }) {
  const panel = payments(page);
  await expect(
    panel
      .getByRole('term')
      .filter({ hasText: /^Paid$/ })
      .locator('+ dd'),
  ).toHaveText(amounts.paid);
  await expect(
    panel
      .getByRole('term')
      .filter({ hasText: /^Balance due$/ })
      .locator('+ dd'),
  ).toHaveText(amounts.balance);
}

test('client → invoice → issue → overpayment becomes credit → credit pays the next invoice', async ({ page }) => {
  const client = `Northwind ${Date.now()}`;
  await addClient(page, client);

  // $1,000 invoice, paid $1,050: fully paid, $50 left over as credit.
  await issueInvoice(page, client, '20', '50');
  await expect(page.getByText('Unpaid', { exact: true })).toBeVisible();
  await expectAmounts(page, { paid: '$0.00', balance: '$1,000.00' });

  await payments(page).getByRole('button', { name: 'Record payment' }).click();
  const dialog = page.getByRole('dialog', { name: 'Record payment' });
  await dialog.getByRole('textbox', { name: /^Amount received/ }).fill('1050');
  await dialog.getByRole('textbox', { name: /^Reference/ }).fill('WIRE-123');
  // The server, not the browser, works out the split.
  await expect(dialog.getByText(/\$1,000\.00 applied to this invoice/)).toBeVisible();
  await expect(dialog.getByText(/\$50\.00 becomes client credit/)).toBeVisible();
  await dialog.getByRole('button', { name: 'Record payment' }).click();
  await expect(dialog).toBeHidden();

  await expectAmounts(page, { paid: '$1,000.00', balance: '$0.00' });
  await expect(page.getByText('Paid', { exact: true }).first()).toBeVisible();
  const firstNumber = await page.getByRole('heading', { level: 1 }).textContent();

  // A $300 invoice for the same client: the $50 credit is offered and applied.
  await issueInvoice(page, client, '6', '50');
  expect(await page.getByRole('heading', { level: 1 }).textContent()).not.toBe(firstNumber);
  await expectAmounts(page, { paid: '$0.00', balance: '$300.00' });
  await payments(page)
    .getByRole('button', { name: /Apply .*credit/ })
    .click();
  const apply = page.getByRole('dialog');
  if (await apply.isVisible().catch(() => false)) {
    await apply.getByRole('button', { name: /Apply/ }).click();
  }
  await expectAmounts(page, { paid: '$50.00', balance: '$250.00' });
  await expect(page.getByText('Partly paid', { exact: false }).or(page.getByText('Partial')).first()).toBeVisible();

  // The client's page shows what they still owe and no credit left. Search for the
  // client: the e2e database keeps clients from earlier runs, so it may not be on page one.
  await page.goto(`/clients?q=${encodeURIComponent(client)}`);
  await page.getByRole('link', { name: client }).click();
  await expect(page.getByText('$250.00').first()).toBeVisible();
});
