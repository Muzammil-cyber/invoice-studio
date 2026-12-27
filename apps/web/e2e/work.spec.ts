import { expect, type Page, test } from '@playwright/test';

// Freelancer work, end to end through the UI against the real server:
// time on a project becomes invoice lines, an accepted estimate becomes an
// invoice, and a billable expense with a receipt goes onto an invoice.

async function addClient(page: Page, name: string) {
  await page.goto('/clients/new');
  await page.getByRole('textbox', { name: /^Name/ }).fill(name);
  await page.getByRole('button', { name: 'Add client' }).click();
  await expect(page).toHaveURL(/\/clients\/[0-9a-f-]{36}$/);
}

const invoiceURL = /\/invoices\/[0-9a-f-]{36}$/;

test('project → log time → bill it → the invoice draft has the lines', async ({ page }) => {
  const client = `Contoso ${Date.now()}`;
  const project = `Website ${Date.now()}`;
  await addClient(page, client);

  await page.goto('/projects');
  await page.getByRole('button', { name: 'New project' }).first().click();
  const dialog = page.getByRole('dialog', { name: 'New project' });
  await dialog.getByRole('combobox', { name: 'Client' }).selectOption({ label: client });
  await dialog.getByRole('textbox', { name: 'Project name' }).fill(project);
  await dialog.getByRole('textbox', { name: /^Hourly rate/ }).fill('80');
  await dialog.getByRole('button', { name: 'Create project' }).click();
  await expect(page).toHaveURL(/\/projects\/[0-9a-f-]{36}$/);
  await expect(page.getByRole('heading', { level: 1, name: new RegExp(project) })).toBeVisible();

  // Two entries: 2:30 and 1.5 hours at the project's rate of 80.
  const entry = page.getByRole('form', { name: 'Log time' });
  await entry.getByRole('textbox', { name: 'Hours' }).fill('2:30');
  await entry.getByRole('textbox', { name: 'What you did' }).fill('Wireframes');
  await entry.getByRole('button', { name: 'Log time' }).click();
  const entries = page.getByRole('table', { name: 'Time entries' });
  await expect(entries.getByRole('row', { name: /Wireframes/ })).toContainText('2.5 hrs');
  await expect(entries.getByRole('row', { name: /Wireframes/ })).toContainText('200.00');

  await entry.getByRole('textbox', { name: 'Hours' }).fill('1.5');
  await entry.getByRole('textbox', { name: 'What you did' }).fill('Review call');
  await entry.getByRole('button', { name: 'Log time' }).click();
  await expect(entries.getByRole('row', { name: /Review call/ })).toContainText('120.00');
  await expect(page.getByText(/320\.00/).first()).toBeVisible(); // unbilled work

  await page.getByRole('button', { name: 'Bill unbilled work' }).click();
  await page
    .getByRole('dialog', { name: /^Bill unbilled work/ })
    .getByRole('button', { name: 'Create invoice draft' })
    .click();
  await expect(page).toHaveURL(invoiceURL);
  await expect(page.getByRole('heading', { name: 'Draft invoice' })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Description, line 1' })).toHaveValue(project);
  await expect(page.getByRole('textbox', { name: 'Quantity, line 1' })).toHaveValue('4');
  await expect(page.getByRole('textbox', { name: 'Rate, line 1' })).toHaveValue('80.00');
  await expect(page.getByRole('region', { name: 'Billed from' })).toContainText('Bills 2 time entries');

  // Back on the project, the work is billed and nothing is left to bill.
  await page.getByRole('region', { name: 'Billed from' }).getByRole('link', { name: project }).click();
  await expect(entries.getByRole('row', { name: /Wireframes/ })).toContainText('Billed');
  await expect(page.getByRole('button', { name: 'Bill unbilled work' })).toBeDisabled();
});

test('a draft estimate that was never sent can be deleted', async ({ page }) => {
  const client = `Contoso ${Date.now()}`;
  await addClient(page, client);
  await page.goto('/estimates/new');
  await page.getByRole('combobox', { name: 'Prepared for' }).selectOption({ label: client });
  await page.getByRole('button', { name: 'Create estimate' }).click();
  await expect(page).toHaveURL(/\/estimates\/[0-9a-f-]{36}$/);
  const number = (await page.getByRole('heading', { level: 1, name: /^EST-/ }).textContent()) ?? '';

  await page.getByRole('button', { name: 'Delete draft' }).click();
  await page.getByRole('dialog', { name: 'Delete this draft?' }).getByRole('button', { name: 'Delete draft' }).click();
  await expect(page).toHaveURL(/\/estimates$/);
  await expect(page.getByText(number, { exact: true })).toHaveCount(0);
});

test('estimate → accept → convert to invoice', async ({ page }) => {
  const client = `Fabrikam ${Date.now()}`;
  await addClient(page, client);

  await page.goto('/estimates/new');
  await page.getByRole('combobox', { name: 'Prepared for' }).selectOption({ label: client });
  await page.getByRole('button', { name: 'Create estimate' }).click();
  await expect(page).toHaveURL(/\/estimates\/[0-9a-f-]{36}$/);
  const number = page.getByRole('heading', { level: 1, name: /^EST-\d{4}-\d{3,}$/ });
  await expect(number).toBeVisible();
  const estimateNumber = (await number.textContent()) ?? '';

  await page.getByRole('textbox', { name: 'Description, line 1' }).fill('Brand identity');
  await page.getByRole('textbox', { name: 'Quantity, line 1' }).fill('1');
  await page.getByRole('textbox', { name: 'Rate, line 1' }).fill('2400');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('status')).toHaveText('Saved');
  await expect(page.getByLabel('Estimate totals')).toContainText('€2,400.00');

  await page.getByRole('button', { name: 'Mark as sent' }).click();
  await expect(page.getByText('Sent', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Mark accepted' }).click();
  await expect(page.getByText('Accepted', { exact: true })).toBeVisible();

  await page.getByRole('button', { name: 'Convert to invoice' }).click();
  await expect(page).toHaveURL(invoiceURL);
  await expect(page.getByRole('heading', { name: 'Draft invoice' })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Description, line 1' })).toHaveValue('Brand identity');
  const sources = page.getByRole('region', { name: 'Billed from' });
  await expect(sources).toContainText(`Created from estimate ${estimateNumber}`);

  // The estimate links back to the invoice and can't be converted twice.
  await sources.getByRole('link', { name: estimateNumber }).click();
  await expect(page.getByText(/Converted to/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Convert to invoice' })).toHaveCount(0);
});

// A 1×1 PNG.
const png = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

test('expense with a receipt → add to invoice', async ({ page }) => {
  const client = `Tailspin ${Date.now()}`;
  const vendor = `Rail Co ${Date.now()}`;
  await addClient(page, client);

  await page.goto('/expenses');
  await page.getByRole('button', { name: 'Add expense' }).first().click();
  const dialog = page.getByRole('dialog', { name: 'Add expense' });
  await dialog.getByRole('textbox', { name: 'Amount' }).fill('42.50');
  await dialog.getByRole('textbox', { name: 'Paid to' }).fill(vendor);
  await dialog.getByRole('textbox', { name: 'Category' }).fill('Travel');
  await dialog.getByRole('combobox', { name: /^Client/ }).selectOption({ label: client });
  await dialog.getByRole('switch', { name: /^Billable/ }).click();
  await dialog.getByLabel(/^Receipt/).setInputFiles({ name: 'ticket.png', mimeType: 'image/png', buffer: png });
  await dialog.getByRole('button', { name: 'Add expense' }).click();
  await expect(dialog).toBeHidden();

  const row = page.getByRole('table', { name: 'Expenses' }).getByRole('row', { name: new RegExp(vendor) });
  await expect(row).toContainText('€42.50');
  await expect(row).toContainText('Unbilled');

  // The receipt is stored and downloadable.
  await row.getByRole('button', { name: vendor }).click();
  const details = page.getByRole('dialog', { name: vendor });
  await expect(details.getByRole('list', { name: 'Receipts' }).getByRole('link', { name: 'ticket.png' })).toBeVisible();
  // Edit it; the details show the change.
  await details.getByRole('button', { name: 'Edit' }).click();
  const form = page.getByRole('dialog', { name: 'Edit expense' });
  await expect(form.getByRole('textbox', { name: 'Amount' })).toHaveValue('42.50');
  await form.getByRole('textbox', { name: 'Category' }).fill('Transport');
  await form.getByRole('button', { name: 'Save changes' }).click();
  await expect(details).toContainText('Transport');
  await expect(details.getByRole('link', { name: 'ticket.png' })).toBeVisible();
  await details.getByRole('button', { name: 'Close', exact: true }).click();

  await row.getByRole('checkbox', { name: `Choose ${vendor}` }).check();
  await page.getByRole('button', { name: /^Add to invoice/ }).click();
  await page
    .getByRole('dialog', { name: 'Add to invoice' })
    .getByRole('button', { name: 'Create invoice draft' })
    .click();
  await expect(page).toHaveURL(invoiceURL);
  await expect(page.getByRole('textbox', { name: 'Description, line 1' })).toHaveValue(vendor);
  await expect(page.getByRole('textbox', { name: 'Rate, line 1' })).toHaveValue('42.50');
  await expect(page.getByRole('region', { name: 'Billed from' })).toContainText(`Bills 1 expense: ${vendor}`);

  await page.goto('/expenses');
  await expect(row).toContainText('Billed');
});

test('contract with a signed copy, flagged when it ends soon; the time page shows the week', async ({ page }) => {
  const client = `Litware ${Date.now()}`;
  const title = `Retainer ${Date.now()}`;
  await addClient(page, client);

  await page.goto('/contracts');
  await page.getByRole('button', { name: 'New contract' }).first().click();
  const dialog = page.getByRole('dialog', { name: 'New contract' });
  await dialog.getByRole('textbox', { name: 'Title' }).fill(title);
  await dialog.getByRole('combobox', { name: /^Client/ }).selectOption({ label: client });
  const soon = new Date(Date.now() + 10 * 86_400_000);
  const iso = `${soon.getFullYear()}-${String(soon.getMonth() + 1).padStart(2, '0')}-${String(soon.getDate()).padStart(2, '0')}`;
  await dialog.getByLabel(/^Ends/).fill(iso);
  await dialog.getByRole('button', { name: 'Create contract' }).click();

  const edit = page.getByRole('dialog', { name: title });
  await edit.getByLabel('Attach file').setInputFiles({ name: 'signed.png', mimeType: 'image/png', buffer: png });
  await expect(
    edit.getByRole('list', { name: 'Contract files' }).getByRole('link', { name: 'signed.png' }),
  ).toBeVisible();
  await edit.getByRole('button', { name: 'Cancel' }).click();

  const row = page.getByRole('table', { name: 'Contracts' }).getByRole('row', { name: new RegExp(title) });
  await expect(row).toContainText('Expiring soon');
  await expect(row).toContainText(/\d+ days left/);

  await page.goto('/time');
  await expect(page.getByRole('form', { name: 'Log time' })).toBeVisible();
  await page.getByRole('button', { name: 'Previous week' }).click();
  await expect(page).toHaveURL(/week=\d{4}-\d{2}-\d{2}/);
});
