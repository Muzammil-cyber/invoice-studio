import { expect, test } from '@playwright/test';

// The backup itself needs the PostgreSQL client tools on the server. CI installs
// them; on a machine without them the run is recorded as failed with a message
// that says so, which this test accepts too: either way the page must show it.
test('backups page shows the settings, runs a backup and offers the download', async ({ page }) => {
  await page.goto('/settings');
  await page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Backups' }).click();
  await expect(page).toHaveURL(/\/settings\/backups$/);
  await expect(page.getByRole('heading', { level: 2, name: 'Backups', exact: true })).toBeVisible();
  await expect(page.getByText('Backs up every day at 02:00 UTC.')).toBeVisible();
  await expect(page.getByText(/successful backups are kept/)).toBeVisible();
  await expect(page.getByText(/invoice-studio restore/)).toBeVisible();

  await page.getByRole('button', { name: 'Back up now' }).click();
  const table = page.getByRole('table');
  const newest = table.locator('tbody tr').first();
  await expect(newest.getByText(/^(Done|Failed)$/)).toBeVisible({ timeout: 45_000 });
  await expect(newest.getByText('Back up now')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Back up now' })).toBeEnabled();

  if (await newest.getByText('Done', { exact: true }).isVisible()) {
    const download = page.waitForEvent('download');
    await newest.getByRole('link', { name: /^Download backup/ }).click();
    expect((await download).suggestedFilename()).toMatch(/^invoice-studio-\d{8}T\d{6}Z\.tar$/);
  } else {
    await expect(newest.getByText(/pg_dump/)).toBeVisible();
  }
});

test('the backup API needs a session', async ({ playwright, baseURL }) => {
  const anon = await playwright.request.newContext({ baseURL, storageState: { cookies: [], origins: [] } });
  expect((await anon.get('/api/v1/backups')).status()).toBe(401);
  await anon.dispose();
});
