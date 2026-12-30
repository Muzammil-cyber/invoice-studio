import { expect, test } from '@playwright/test';

// A monthly schedule made from an invoice: the recurring job makes a draft for
// the current month, which shows under "Drafts ready to review" and is still a
// draft (recurring schedules never issue or send anything).

function firstOfThisMonth(): string {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-01`;
}

test('make an invoice recurring → run the job → the draft waits for review', async ({ page }) => {
  const clientName = `Recurring Client ${Date.now()}`;
  const client = await (await page.request.post('/api/v1/clients', { data: { name: clientName } })).json();
  const created = await page.request.post('/api/v1/invoices', {
    data: {
      clientId: client.id,
      currency: 'USD',
      lines: [{ description: 'Monthly retainer', quantity: '1', unitPrice: '1500.00' }],
    },
  });
  expect(created.status()).toBe(201);
  const invoice = await created.json();
  expect((await page.request.post(`/api/v1/invoices/${invoice.id}/issue`, { data: {} })).ok()).toBe(true);

  await page.goto(`/invoices/${invoice.id}`);
  await page.getByRole('button', { name: 'Make recurring' }).click();
  const dialog = page.getByRole('dialog', { name: 'Make recurring' });
  await dialog.getByRole('textbox', { name: 'Name' }).fill(`Retainer ${clientName}`);
  await dialog.getByRole('combobox', { name: 'Repeats' }).selectOption('monthly');
  await dialog.getByRole('combobox', { name: 'Day of the month' }).selectOption('1');
  await dialog.getByLabel('Starting').fill(firstOfThisMonth());
  // Except on the 1st, that date is in the past, so this month's draft is opt-in.
  if (new Date().getDate() > 1) {
    await dialog.getByRole('checkbox', { name: 'Also create drafts for past months' }).check();
  }
  await dialog.getByRole('button', { name: 'Create schedule' }).click();

  await expect(page).toHaveURL(/\/invoices\/recurring$/);
  const card = page.getByTestId('recurring-schedule').filter({ hasText: `Retainer ${clientName}` });
  await expect(card).toContainText('Monthly on day 1');
  await expect(card).toContainText('1,500.00');

  // Run the daily job now (the same work the scheduler does).
  const run = await page.request.post('/api/v1/recurring-invoices/run');
  expect(run.ok()).toBe(true);

  await page.goto('/invoices');
  const review = page.getByTestId('drafts-to-review');
  await expect(review).toBeVisible();
  const draftLink = review.getByRole('link', { name: new RegExp(clientName) });
  await expect(draftLink).toHaveCount(1);
  await draftLink.click();
  await expect(page.getByRole('heading', { name: 'Draft invoice' })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Description, line 1' })).toHaveValue('Monthly retainer');
  await expect(page.getByRole('textbox', { name: 'Rate, line 1' })).toHaveValue('1500.00');

  // Running again never duplicates the month's draft.
  expect((await page.request.post('/api/v1/recurring-invoices/run')).ok()).toBe(true);
  const drafts: { clientName: string; invoiceId: string }[] = await (
    await page.request.get('/api/v1/recurring-invoices/drafts')
  ).json();
  const mine = drafts.filter((d) => d.clientName === clientName);
  expect(mine).toHaveLength(1);
  const draft = await (await page.request.get(`/api/v1/invoices/${mine[0]?.invoiceId}`)).json();
  expect(draft.status).toBe('draft');
  expect(draft.number).toBeNull();

  // The dashboard card points at the drafts.
  await page.goto('/');
  await expect(page.getByTestId('recurring-dashboard-card')).toContainText('ready to review');
  await expect(page.getByRole('table', { name: 'Expected income' })).toContainText(clientName);

  // Change it to a custom repeat: every 4 weeks.
  await page.goto('/invoices/recurring');
  await card.getByRole('button', { name: /^Edit/ }).click();
  const edit = page.getByRole('dialog');
  await edit.getByRole('combobox', { name: 'Repeats' }).selectOption('custom');
  await edit.getByRole('textbox', { name: 'Repeat every' }).fill('4');
  await edit.getByRole('combobox', { name: 'Unit' }).selectOption('weekly');
  await edit.getByRole('button', { name: /^Save/ }).click();
  await expect(edit).toBeHidden();
  await expect(card).toContainText('Every 4 weeks on');
});
