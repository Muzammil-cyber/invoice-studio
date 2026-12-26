import { fileURLToPath } from 'node:url';
import { expect, type Page, test } from '@playwright/test';

// AI over work data, end to end, with the test-only mock provider (see
// playwright.config.ts): categorize expenses, and read a contract's terms and
// apply them to a project. Nothing is saved until the owner confirms.

const contractPDF = fileURLToPath(new URL('../../api/internal/assistant/testdata/contract.pdf', import.meta.url));

test.describe.configure({ mode: 'serial' });

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  await page.goto('/');
  for (const feature of ['expense_categorization', 'documents']) {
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

async function addExpense(page: Page, vendor: string, amount: string, category = '') {
  await page.getByRole('button', { name: 'Add expense' }).first().click();
  const dialog = page.getByRole('dialog', { name: 'Add expense' });
  await dialog.getByRole('textbox', { name: 'Amount' }).fill(amount);
  await dialog.getByRole('textbox', { name: 'Paid to' }).fill(vendor);
  if (category) await dialog.getByRole('textbox', { name: 'Category' }).fill(category);
  await dialog.getByRole('button', { name: 'Add expense' }).click();
  await expect(dialog).toBeHidden();
}

test('categorize expenses → review → apply selected', async ({ page }) => {
  const n = Date.now();
  const hosting = `Example Hosting ${n}`;
  const github = `GitHub subscription ${n}`;
  const figma = `Figma license ${n}`;
  const course = `Online course ${n}`;
  const mystery = `Zq ${n}`;
  await page.goto('/expenses');
  await addExpense(page, hosting, '15.00', 'Software');
  await addExpense(page, github, '21.00');
  await addExpense(page, figma, '64.50');
  await addExpense(page, course, '120.00');
  await addExpense(page, mystery, '9.99');

  await page.getByRole('button', { name: 'Categorize with AI' }).click();
  const dialog = page.getByRole('dialog', { name: 'Categorize expenses' });
  const table = dialog.getByRole('table', { name: 'Suggested categories' });
  const row = (vendor: string) => table.getByRole('row', { name: new RegExp(vendor) });
  const category = (vendor: string) => row(vendor).getByRole('combobox', { name: `Category for ${vendor}` });

  // Existing categories are pre-selected; a new one is marked and left for the owner to tick.
  await expect(category(github)).toHaveValue('Software');
  await expect(row(github).getByRole('checkbox')).toBeChecked();
  await expect(category(figma)).toHaveValue('Software');
  await expect(row(figma)).toContainText('64.50');
  await expect(category(course)).toHaveValue('Training');
  await expect(row(course).getByText('New category')).toBeVisible();
  await expect(row(course).getByRole('checkbox')).not.toBeChecked();
  await expect(row(mystery).getByRole('checkbox')).toBeDisabled();

  // Apply selected: only the ticked rows. Untick suggestions for expenses left
  // uncategorized by earlier runs against the same database.
  for (const box of await table.getByRole('checkbox').all()) {
    const name = (await box.getAttribute('aria-label')) ?? '';
    if (!name.includes(github) && !name.includes(figma) && (await box.isChecked())) await box.uncheck();
  }
  await dialog.getByRole('button', { name: 'Apply selected (2)' }).click();
  await expect(row(github)).toContainText('Applied');
  await expect(row(figma)).toContainText('Applied');
  await expect(row(course).getByRole('button', { name: `Apply Training to ${course}` })).toBeEnabled();

  // One row on its own, after choosing an existing category instead of the new one.
  await category(course).selectOption('Software');
  await expect(row(course).getByText('New category')).toBeHidden();
  await row(course)
    .getByRole('button', { name: `Apply Software to ${course}` })
    .click();
  await expect(row(course)).toContainText('Applied');
  await expect(row(mystery).getByRole('button', { name: /^Apply/ })).toBeDisabled();
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();

  // Only the category changed; amounts are as entered.
  const expenses = page.getByRole('table', { name: 'Expenses' });
  const listed = (vendor: string) => expenses.getByRole('row', { name: new RegExp(vendor) });
  await expect(listed(github)).toContainText('Software');
  await expect(listed(figma)).toContainText('Software');
  await expect(listed(figma)).toContainText('64.50');
  await expect(listed(course)).toContainText('Software');
  await expect(listed(course)).toContainText('120.00');
  await expect(listed(mystery)).not.toContainText('Software');
});

test('read contract terms → apply rate and payment terms to a project', async ({ page }) => {
  const n = Date.now();
  const client = `Wingtip ${n}`;
  const project = `Consulting ${n}`;
  const title = `Agreement ${n}`;
  await addClient(page, client);

  await page.goto('/projects');
  await page.getByRole('button', { name: 'New project' }).first().click();
  const pd = page.getByRole('dialog', { name: 'New project' });
  await pd.getByRole('combobox', { name: 'Client' }).selectOption({ label: client });
  await pd.getByRole('textbox', { name: 'Project name' }).fill(project);
  await pd.getByRole('button', { name: 'Create project' }).click();
  await expect(page).toHaveURL(/\/projects\/[0-9a-f-]{36}$/);
  const projectURL = page.url();

  await page.goto('/contracts');
  await page.getByRole('button', { name: 'New contract' }).first().click();
  const nd = page.getByRole('dialog', { name: 'New contract' });
  await nd.getByRole('textbox', { name: 'Title' }).fill(title);
  await nd.getByRole('combobox', { name: /^Client/ }).selectOption({ label: client });
  await nd.getByRole('button', { name: 'Create contract' }).click();

  const edit = page.getByRole('dialog', { name: title });
  await edit.getByLabel('Attach file').setInputFiles(contractPDF);
  await expect(
    edit.getByRole('list', { name: 'Contract files' }).getByRole('link', { name: 'contract.pdf' }),
  ).toBeVisible();

  await edit.getByRole('button', { name: 'Read terms with AI' }).click();
  const terms = page.getByRole('dialog', { name: 'Read contract terms' });
  await terms.getByRole('button', { name: 'Read terms' }).click();
  const table = terms.getByRole('table', { name: 'Terms to apply' });
  await expect(table.getByRole('row', { name: /^Rate 95\.00/ })).toContainText('USD 95.00 per hour');
  await expect(table.getByRole('row', { name: /^Payment terms/ })).toContainText('30 days');

  // Choose the project and only the rate and payment terms for it; nothing on the contract.
  await terms.getByRole('combobox', { name: 'Project to update' }).selectOption({ label: project });
  for (const box of await table.getByRole('checkbox', { name: /to the contract$/ }).all()) await box.uncheck();
  await table.getByRole('checkbox', { name: 'Apply Rate to the project' }).check();
  await table.getByRole('checkbox', { name: 'Apply Payment terms to the project' }).check();
  await terms.getByRole('button', { name: 'Apply 2 selected' }).click();
  await expect(terms.getByRole('status')).toContainText(
    new RegExp(`Applied \\d changes to the contract and ${project}`),
  );
  await terms.getByRole('button', { name: 'Close', exact: true }).click();
  await edit.getByRole('button', { name: 'Cancel' }).click();

  await page.goto(projectURL);
  await expect(page.getByText(/30 days to pay/)).toBeVisible();
  await page.getByRole('button', { name: 'Edit project' }).click();
  const ed = page.getByRole('dialog', { name: 'Edit project' });
  await expect(ed.getByRole('textbox', { name: /^Hourly rate/ })).toHaveValue('95.00');
  await expect(ed.getByRole('textbox', { name: 'Payment terms (days)' })).toHaveValue('30');
});
