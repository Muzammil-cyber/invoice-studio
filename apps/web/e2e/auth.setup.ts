import { readFile } from 'node:fs/promises';
import { expect, test as setup } from '@playwright/test';
import { owner, ownerStatePath } from './owner';

// Runs before every other spec. On a fresh database (CI) it goes through the
// real first-run setup wizard; on a database that already has the e2e owner
// (a reused local one) it signs in. Either way the session is saved to
// ownerStatePath and reused by all other specs.
setup('sign in the e2e owner', async ({ page }) => {
  const status = await (await page.request.get('/api/v1/auth/status')).json();

  if (status.setupRequired) {
    await page.goto('/');
    await expect(page).toHaveURL(/\/setup$/);
    await page.getByLabel('Your name').fill(owner.name);
    await page.getByLabel('Email').fill(owner.email);
    await page.getByLabel('Password').fill(owner.password);
    await page.getByRole('button', { name: 'Continue' }).click();
    await page.getByLabel('Business name').fill(owner.business);
    await page.getByLabel('Default currency').selectOption(owner.currency);
    await page.getByRole('button', { name: 'Finish setup' }).click();
    await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible();
    await expect(page.getByRole('link', { name: owner.name })).toBeVisible();
  } else {
    const res = await page.request.post('/api/v1/auth/login', {
      data: { email: owner.email, password: owner.password },
    });
    expect(
      res.status(),
      `Could not sign in as ${owner.email}. This database was set up with another owner: point E2E_DATABASE_URL at an empty database.`,
    ).toBe(200);
  }

  // Give the default business profile a logo, as a real owner would, so the
  // Design Studio previews it.
  const profiles = await (await page.request.get('/api/v1/business-profiles')).json();
  const profile = profiles.find((p: { isDefault: boolean }) => p.isDefault);
  expect(profile, 'setup creates a default business profile').toBeTruthy();
  if (!profile.logoFileId) {
    const logo = await readFile(new URL('../../api/internal/document/samples/logo.png', import.meta.url));
    const res = await page.request.put(`/api/v1/business-profiles/${profile.id}/logo`, {
      multipart: { file: { name: 'logo.png', mimeType: 'image/png', buffer: logo } },
    });
    expect(res.status(), await res.text()).toBe(200);
  }

  await page.context().storageState({ path: ownerStatePath });
});
