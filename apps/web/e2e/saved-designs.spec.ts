import { expect, test } from '@playwright/test';

const firstPage = (page: import('@playwright/test').Page) => page.getByRole('img', { name: /^Page 1 of / });

test('edits to a built-in design are saved as your own and survive a reload', async ({ page }) => {
  const name = `E2E no-logo design ${Date.now()}`;
  await page.goto('/design?template=grid');
  await expect(firstPage(page)).toBeVisible();

  // Edit: hide the logo.
  await page.getByRole('button', { name: 'Select Brand' }).click();
  const showLogo = page.getByRole('switch', { name: 'Show logo' });
  await showLogo.click();
  await expect(showLogo).toHaveAttribute('aria-checked', 'false');
  await expect(page.getByText('Unsaved changes')).toBeVisible();

  // Leaving asks first; staying keeps the edit.
  await page.getByRole('link', { name: 'Invoices' }).click();
  const discard = page.getByRole('dialog', { name: 'Discard your changes?' });
  await expect(discard).toBeVisible();
  await discard.getByRole('button', { name: 'Cancel' }).click();
  await expect(page).toHaveURL(/\/design/);

  // Built-ins stay untouched: the edit is saved as a new design.
  await page.getByRole('button', { name: 'Save as new design' }).click();
  const dialog = page.getByRole('dialog', { name: 'Save as a new design' });
  await dialog.getByRole('textbox', { name: 'Name' }).fill(name);
  await dialog.getByRole('button', { name: 'Save design' }).click();
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
  await expect(page.getByText('Your design', { exact: true })).toBeVisible();
  await expect(page.getByText('Unsaved changes')).toBeHidden();

  // Reload, and come back to /design without naming the template: still there, still edited.
  await page.goto('/invoices');
  await page.goto('/design');
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
  await page.getByRole('button', { name: 'Select Brand' }).click();
  await expect(page.getByRole('switch', { name: 'Show logo' })).toHaveAttribute('aria-checked', 'false');

  // Saving again in place, then the design is offered on invoices and profiles.
  await page.getByRole('switch', { name: 'Show logo' }).click();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Saved' })).toBeDisabled();

  // Grid itself is unchanged.
  await page.goto('/design?template=grid');
  await page.getByRole('button', { name: 'Select Brand' }).click();
  await expect(page.getByRole('switch', { name: 'Show logo' })).toHaveAttribute('aria-checked', 'true');

  // Delete the saved design to keep the shared e2e database tidy.
  await page.getByRole('button', { name: /^Change design/ }).click();
  const gallery = page.getByRole('dialog', { name: 'Choose a design' });
  await gallery.getByRole('searchbox', { name: 'Search designs' }).fill(name);
  await gallery
    .getByRole('region', { name: 'Your designs' })
    .getByRole('button', { name: new RegExp(`^${name}`) })
    .click();
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
  await page.getByRole('button', { name: 'More actions' }).click();
  await page.getByRole('menuitem', { name: 'Delete design' }).click();
  await page
    .getByRole('dialog', { name: /^Delete / })
    .getByRole('button', { name: 'Delete design' })
    .click();
  await expect(page.getByRole('button', { name: new RegExp(`^${name}`) })).toHaveCount(0);
});
