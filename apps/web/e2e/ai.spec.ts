import { fileURLToPath } from 'node:url';
import { expect, type Page, test } from '@playwright/test';

// AI features, end to end. The e2e server runs with AI_PROVIDER=mock (see
// playwright.config.ts): a test-only provider that answers with canned,
// rule-abiding output and never calls a model or the network.

const contractPDF = fileURLToPath(new URL('../../api/internal/assistant/testdata/contract.pdf', import.meta.url));

test.describe.configure({ mode: 'serial' });

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  await page.goto('/');
  for (const feature of ['design', 'invoice_writing', 'invoice_review', 'finance_qa', 'documents']) {
    const res = await page.request.put(`/api/v1/ai/features/${feature}`, { data: { enabled: true } });
    expect(res.status()).toBe(200);
  }
  await page.close();
});

async function addClient(page: Page, name: string) {
  await page.goto('/clients/new');
  await page.getByRole('textbox', { name: /^Name/ }).fill(name);
  await page.getByRole('button', { name: 'Add client' }).click();
  await expect(page).toHaveURL(/\/clients\/[0-9a-f-]{36}$/);
}

async function draftInvoice(page: Page, client: string, description: string, quantity: string, rate: string) {
  await page.goto('/invoices/new');
  await page.getByRole('combobox', { name: /^Billed to/ }).selectOption({ label: client });
  await page.getByRole('button', { name: 'Create draft' }).click();
  await expect(page.getByRole('heading', { name: 'Draft invoice' })).toBeVisible();
  await page.getByRole('combobox', { name: 'Currency' }).selectOption('USD');
  await page.getByRole('textbox', { name: 'Description, line 1' }).fill(description);
  await page.getByRole('textbox', { name: 'Quantity, line 1' }).fill(quantity);
  await page.getByRole('textbox', { name: 'Rate, line 1' }).fill(rate);
  await expect(page.getByRole('status')).toHaveText('Saved');
}

async function issue(page: Page) {
  await page.getByRole('button', { name: 'Issue invoice' }).click();
  await page
    .getByRole('dialog', { name: 'Issue this invoice?' })
    .getByRole('button', { name: 'Issue invoice' })
    .click();
  await expect(page.getByRole('heading', { level: 1, name: /^INV-/ })).toBeVisible();
}

test('Settings → AI shows the provider, switches and the request log', async ({ page }) => {
  await page.goto('/settings/ai');
  await expect(page.getByText('Test only: canned answers, no model')).toBeVisible();
  await page.getByRole('button', { name: 'Test connection' }).click();
  await expect(page.getByText(/Connected\. The model replied\./)).toBeVisible();

  // Turn follow-up drafts off and on again from the page itself (the database
  // keeps the switch between runs, so start from whatever it is).
  const followUps = page.getByRole('switch', { name: 'Use follow-up drafts' });
  if ((await followUps.getAttribute('aria-checked')) === 'true') {
    await followUps.click();
    await expect(followUps).toHaveAttribute('aria-checked', 'false');
  }
  await followUps.click();
  await expect(followUps).toHaveAttribute('aria-checked', 'true');

  await page.reload();
  await expect(page.getByRole('cell', { name: 'connection test' }).first()).toBeVisible();
});

test('Design Studio: generate designs and load one as unsaved changes', async ({ page }) => {
  await page.goto('/design?template=grid');
  await page.getByRole('button', { name: 'Generate with AI' }).click();
  const dialog = page.getByRole('dialog', { name: 'Design with AI' });
  await dialog.getByRole('textbox', { name: /Describe the design/ }).fill('Calm and minimal with a navy accent');
  await dialog.getByRole('button', { name: 'Generate designs' }).click();
  await expect(dialog.getByRole('article', { name: 'Proposed design' })).toHaveCount(2);
  await expect(dialog.getByRole('img', { name: /Preview of AI design 1/ })).toBeVisible();
  await dialog.getByRole('button', { name: 'Use this design' }).first().click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('heading', { level: 1, name: 'AI design 1' })).toBeVisible();
  await expect(page.getByText('Unsaved changes')).toBeVisible();

  // Change the current design from a prompt; it applies only on approval.
  await page.getByRole('button', { name: 'Generate with AI' }).click();
  await dialog.getByText('Change this design', { exact: true }).click();
  await dialog.getByRole('textbox', { name: /What should change/ }).fill('use navy blue');
  await dialog.getByRole('button', { name: 'Propose changes' }).click();
  await expect(dialog.getByText(/Changed the accent colour to navy/)).toBeVisible();
  await dialog.getByRole('button', { name: 'Apply changes' }).click();
  await expect(dialog).toBeHidden();
  await page.getByRole('button', { name: 'Reset' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Grid' })).toBeVisible();
});

test('Invoice editor: write descriptions from notes and review the draft', async ({ page }) => {
  const client = `AI Writing ${Date.now()}`;
  await addClient(page, client);
  await draftInvoice(page, client, 'web', '12', '95');

  await page.getByRole('button', { name: 'Write descriptions from notes' }).click();
  const write = page.getByRole('dialog', { name: 'Write descriptions from notes' });
  await write
    .getByRole('textbox', { name: /Your notes/ })
    .fill('homepage redesign and new pricing page. two rounds of changes.');
  await write.getByRole('button', { name: 'Write descriptions' }).click();
  await expect(write.getByText('12 × 95 (unchanged)')).toBeVisible();
  await write.getByRole('button', { name: 'Use these descriptions' }).click();
  await expect(page.getByRole('textbox', { name: 'Description, line 1' })).toHaveValue(
    'Homepage redesign and new pricing page',
  );
  await expect(page.getByRole('textbox', { name: 'Rate, line 1' })).toHaveValue('95');
  await expect(page.getByRole('status')).toHaveText('Saved');

  await page.getByRole('button', { name: 'Review draft' }).click();
  const review = page.getByRole('dialog', { name: 'Review this draft' });
  await expect(review.getByRole('list', { name: 'Review findings' })).toContainText('no address');
  await review.getByRole('button', { name: 'Use this wording' }).click();
  await expect(review.getByText('Applied')).toBeVisible();
  await review.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Description, line 1' })).toHaveValue(
    'Design work as agreed, with deliverables listed in the details',
  );
});

test('Invoice view: draft a follow-up to copy', async ({ page }) => {
  const client = `AI Follow-up ${Date.now()}`;
  await addClient(page, client);
  await draftInvoice(page, client, 'Consulting', '2', '150');
  await issue(page);
  const number = (await page.getByRole('heading', { level: 1 }).textContent()) ?? '';

  await page.getByRole('button', { name: 'Draft a follow-up' }).click();
  const dialog = page.getByRole('dialog', { name: 'Draft a follow-up' });
  await dialog.getByRole('button', { name: 'Draft message' }).click();
  await expect(dialog.getByRole('textbox', { name: 'Subject' })).toHaveValue(`Reminder: invoice ${number}`);
  await expect(dialog.getByRole('textbox', { name: 'Message' })).toHaveValue(/USD 300\.00/);
});

test('Client page: prepare the usual invoice and create the draft after review', async ({ page }) => {
  const client = `AI Usual ${Date.now()}`;
  await addClient(page, client);
  const clientURL = page.url();
  await draftInvoice(page, client, 'Retainer for November 2026', '1', '1500');
  await issue(page);

  await page.goto(clientURL);
  await page.getByRole('button', { name: 'Prepare usual invoice' }).click();
  const dialog = page.getByRole('dialog', { name: 'Prepare usual invoice' });
  await expect(dialog.getByRole('cell', { name: 'Retainer for December 2026' })).toBeVisible();
  await expect(dialog.getByText('November 2026 → December 2026')).toBeVisible();
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  await expect(page.getByRole('heading', { name: 'Draft invoice' })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Description, line 1' })).toHaveValue('Retainer for December 2026');
  await expect(page.getByRole('textbox', { name: 'Rate, line 1' })).toHaveValue('1500.00');
});

test('Ask AI: a finance answer with checked figures, and contract terms from text and PDF', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('link', { name: 'Ask AI' }).click();
  await expect(page).toHaveURL(/\/ask/);
  await page.getByRole('textbox', { name: 'Your question' }).fill('How much is outstanding?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  const answer = page.getByRole('article');
  await expect(answer).toContainText('is outstanding across your issued invoices');
  await expect(answer.getByText('Checked')).toBeVisible();
  await expect(answer).toContainText('outstanding_balances');

  await page.getByText('A contract', { exact: true }).click();
  await page
    .getByRole('textbox', { name: 'Document text' })
    .fill(
      'This agreement is between Example Studio LLC and Sample Corp. The consultant will be paid EUR 80.00 per hour. Invoices are payable within 14 days of receipt. Billing is monthly.',
    );
  await page.getByRole('button', { name: 'Read terms' }).click();
  const terms = page.getByRole('region', { name: 'Proposed terms' });
  await expect(terms.getByText('EUR 80.00 per hour').first()).toBeVisible();
  await expect(terms.getByText('within 14 days')).toBeVisible();

  await page.getByText('Upload PDF', { exact: true }).click();
  await page.getByLabel(/PDF file/).setInputFiles(contractPDF);
  await page.getByRole('button', { name: 'Read terms' }).click();
  await expect(terms.getByText('USD 95.00 per hour').first()).toBeVisible();
  await expect(terms.getByText('2027-02-01')).toBeVisible();
});
