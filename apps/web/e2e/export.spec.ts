import { readFile } from 'node:fs/promises';
import { inflateRawSync } from 'node:zlib';
import { expect, test } from '@playwright/test';

// Settings → Export: a full export runs in the background and downloads as one
// ZIP whose manifest.json describes every table and file.

/** Reads one entry from a ZIP (stored or deflated) using its central directory. */
function zipEntry(zip: Buffer, name: string): Buffer | undefined {
  const eocd = zip.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  if (eocd < 0) throw new Error('not a ZIP file');
  const count = zip.readUInt16LE(eocd + 10);
  let p = zip.readUInt32LE(eocd + 16);
  for (let i = 0; i < count; i++) {
    const method = zip.readUInt16LE(p + 10);
    const size = zip.readUInt32LE(p + 20);
    const nameLen = zip.readUInt16LE(p + 28);
    const extraLen = zip.readUInt16LE(p + 30);
    const commentLen = zip.readUInt16LE(p + 32);
    const local = zip.readUInt32LE(p + 42);
    const entry = zip.toString('utf8', p + 46, p + 46 + nameLen);
    if (entry === name) {
      const start = local + 30 + zip.readUInt16LE(local + 26) + zip.readUInt16LE(local + 28);
      const data = zip.subarray(start, start + size);
      return method === 8 ? inflateRawSync(data) : data;
    }
    p += 46 + nameLen + extraLen + commentLen;
  }
  return undefined;
}

test('export everything → download the ZIP → it has a manifest of every table', async ({ page }) => {
  const client = `=Formula Client ${Date.now()}`;
  expect((await page.request.post('/api/v1/clients', { data: { name: client } })).ok()).toBe(true);

  await page.goto('/settings');
  await page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Export' }).click();
  await expect(page).toHaveURL(/\/settings\/export$/);
  await expect(page.getByRole('heading', { level: 2, name: 'Export your data' })).toBeVisible();

  // Earlier runs may already be listed: follow the export this click starts.
  const started = page.waitForResponse((r) => r.url().endsWith('/api/v1/exports') && r.request().method() === 'POST');
  await page.getByRole('button', { name: 'Export everything' }).click();
  const { id } = await (await started).json();
  const link = page.locator(`a[href$="/api/v1/exports/${id}/download"]`);
  await expect(link).toBeVisible({ timeout: 45_000 });
  const row = page.getByRole('table', { name: 'Data exports' }).locator('tbody tr').filter({ has: link });
  await expect(row.getByText('Ready', { exact: true })).toBeVisible();
  await expect(row).toContainText(/\d+ tables · [\d,]+ rows/);

  const download = page.waitForEvent('download');
  await link.click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/^invoice-studio-export-\d{8}T\d{6}Z\.zip$/);
  const zip = await readFile((await file.path()) as string);

  const manifest = JSON.parse(String(zipEntry(zip, 'manifest.json')));
  expect(manifest.format).toBe('invoice-studio-export');
  const names = manifest.entities.map((e: { name: string }) => e.name);
  for (const table of ['business_profiles', 'clients', 'invoices', 'payments', 'expenses', 'audit_log']) {
    expect(names).toContain(table);
  }
  expect(names).not.toContain('sessions');
  expect(zipEntry(zip, 'README.md')?.toString()).toContain('# Invoice Studio data export');

  // JSON keeps the exact name; CSV defuses the formula.
  const clientsJSON = JSON.parse(String(zipEntry(zip, 'json/clients.json')));
  expect(clientsJSON.map((c: { name: string }) => c.name)).toContain(client);
  expect(String(zipEntry(zip, 'csv/clients.csv'))).toContain(`'${client}`);
  expect(zip.includes(Buffer.from('password_hash'))).toBe(false);
});

test('list pages export the filtered list as CSV', async ({ page }) => {
  await page.goto('/clients?q=Formula');
  const link = page.getByRole('link', { name: 'Export CSV' });
  await expect(link).toHaveAttribute('href', /\/api\/v1\/exports\/clients\.csv\?q=Formula/);
  const res = await page.request.get((await link.getAttribute('href')) as string);
  expect(res.status()).toBe(200);
  expect(res.headers()['content-type']).toContain('text/csv');
  expect((await res.text()).split('\n')[0]).toContain('name');
});
