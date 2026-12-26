import { readFile } from 'node:fs/promises';
import { expect, type Page, test } from '@playwright/test';

/** Opens the header's "More actions" menu (Import, Export, History, copy and delete). */
const openMore = (page: Page) => page.getByRole('button', { name: 'More actions' }).click();

const firstPage = (page: Page) => page.getByRole('img', { name: /^Page 1 of / });

async function openDesign(page: Page, template: string) {
  await page.goto(`/design?template=${template}`);
  await expect(firstPage(page)).toBeVisible();
}

async function deleteDesign(page: Page, id: string) {
  expect((await page.request.delete(`/api/v1/design/templates/${id}`)).status()).toBe(204);
}

/** Saves the open (edited) built-in as a new design and returns its id. */
async function saveAsNew(page: Page, name: string): Promise<string> {
  await page.getByRole('button', { name: 'Save as new design' }).click();
  const dialog = page.getByRole('dialog', { name: 'Save as a new design' });
  await dialog.getByRole('textbox', { name: 'Name' }).fill(name);
  await dialog.getByRole('button', { name: 'Save design' }).click();
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
  await expect(page).toHaveURL(/template=[0-9a-f-]{36}/);
  return new URL(page.url()).searchParams.get('template') ?? '';
}

test('a layout edit, a style override and a shape survive save and reload', async ({ page }) => {
  const name = `E2E layout ${Date.now()}`;
  await openDesign(page, 'grid');
  await page.getByText('Layout', { exact: true }).click();

  // Move the notes into a new row at the top, then make that cell narrower.
  await page.getByRole('button', { name: 'Select Notes' }).click();
  await page.getByRole('combobox', { name: 'Move to' }).selectOption({ label: 'A new row at the top' });
  const rows = page.getByRole('list', { name: 'Layout rows' });
  await expect(rows.getByRole('button', { name: 'Row 1, Notes, 12 of 12 columns' })).toBeVisible();
  const width = page.getByRole('group', { name: 'Width', exact: true });
  await width.getByRole('button', { name: 'Decrease width' }).click();
  await width.getByRole('button', { name: 'Decrease width' }).click();
  await expect(rows.getByRole('button', { name: 'Row 1, Notes, 10 of 12 columns' })).toBeVisible();

  // A style override on the notes, and a new divider under them.
  await page.getByRole('combobox', { name: 'Background' }).selectOption({ label: 'Tint' });
  const dividers = page.getByRole('button', { name: 'Select Divider' });
  const before = await dividers.count();
  await page.getByRole('combobox', { name: 'Component', exact: true }).selectOption({ label: 'Divider' });
  await page.getByRole('button', { name: 'Add divider below row 1' }).click();
  await expect(rows.getByRole('button', { name: /^Row 2, Divider/ })).toBeVisible();

  // A background shape, kept faint.
  await page.getByText('Shapes', { exact: true }).click();
  await page.getByRole('button', { name: 'Add circle' }).click();
  await expect(page.getByRole('region', { name: 'Shape 1' })).toBeVisible();

  // The preview re-renders with the edits, without errors.
  await expect(dividers).toHaveCount(before + 1);
  const id = await saveAsNew(page, name);

  await page.reload();
  await expect(firstPage(page)).toBeVisible();
  await page.getByText('Layout', { exact: true }).click();
  await expect(rows.getByRole('button', { name: 'Row 1, Notes, 10 of 12 columns' })).toBeVisible();
  await expect(rows.getByRole('button', { name: /^Row 2, Divider/ })).toBeVisible();
  await page.getByRole('button', { name: 'Select Notes' }).click();
  await expect(page.getByRole('combobox', { name: 'Background' })).toHaveValue('surface');
  await page.getByText('Shapes', { exact: true }).click();
  await expect(page.getByRole('region', { name: 'Shape 1' })).toBeVisible();

  // Required parts can't be removed; optional ones can.
  await page.getByRole('button', { name: 'Select Totals' }).click();
  await expect(page.getByRole('button', { name: 'Remove from design' })).toBeDisabled();
  await page.getByText('Layout', { exact: true }).click();
  await rows.getByRole('button', { name: /^Row 2, Divider/ }).click();
  await page.getByRole('button', { name: 'Remove from design' }).click();
  await expect(rows.getByRole('button', { name: /^Row 2, Divider/ })).toHaveCount(0);
  await expect(dividers).toHaveCount(before);

  await deleteDesign(page, id);
});

test('a design exports to a file and imports back as a new design', async ({ page }) => {
  await openDesign(page, 'folio');
  await openMore(page);
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('menuitem', { name: 'Export' }).click(),
  ]);
  expect(download.suggestedFilename()).toBe('folio.invoice-design.json');
  const file = await readFile((await download.path()) ?? '', 'utf8');
  const spec = JSON.parse(file);
  expect(spec.specVersion).toBe(1);
  expect(spec.name).toBe('Folio');

  // Import it: the name comes from the file and can be changed.
  const name = `E2E imported ${Date.now()}`;
  await openMore(page);
  await page.getByRole('menuitem', { name: 'Import' }).click();
  const dialog = page.getByRole('dialog', { name: 'Import a design' });
  await dialog.getByLabel('Design file').setInputFiles({
    name: 'folio.invoice-design.json',
    mimeType: 'application/json',
    buffer: Buffer.from(file),
  });
  const nameField = dialog.getByRole('textbox', { name: 'Name' });
  await expect(nameField).toHaveValue('Folio');
  await nameField.fill(name);
  await dialog.getByRole('button', { name: 'Import design' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
  await expect(page.getByText('Your design', { exact: true })).toBeVisible();
  await expect(firstPage(page)).toBeVisible();
  const id = new URL(page.url()).searchParams.get('template') ?? '';
  expect(id).toMatch(/^[0-9a-f-]{36}$/);

  // Files that aren't valid designs are refused with a reason.
  await openMore(page);
  await page.getByRole('menuitem', { name: 'Import' }).click();
  const input = dialog.getByLabel('Design file');
  await input.setInputFiles({
    name: 'future.json',
    mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify({ ...spec, specVersion: 2 })),
  });
  await dialog.getByRole('button', { name: 'Import design' }).click();
  await expect(dialog.getByRole('alert')).toContainText('reads version 1');

  await input.setInputFiles({
    name: 'scripted.json',
    mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify({ ...spec, onload: 'alert(1)' })),
  });
  await dialog.getByRole('button', { name: 'Import design' }).click();
  await expect(dialog.getByRole('alert')).toContainText("doesn't match the design format");
  await expect(dialog.getByRole('alert')).toContainText('onload');
  await dialog.getByRole('button', { name: 'Cancel' }).click();

  await deleteDesign(page, id);
});

test('an old version can be previewed and restored', async ({ page }) => {
  const grid = await (await page.request.get('/api/v1/design/templates/grid')).json();
  const name = `E2E history ${Date.now()}`;
  const first = { ...grid, theme: { ...grid.theme, colors: { ...grid.theme.colors, accent: '#1F6F4A' } } };
  const second = { ...grid, theme: { ...grid.theme, colors: { ...grid.theme.colors, accent: '#7A2E8C' } } };
  const created = await page.request.post('/api/v1/design/templates', { data: { name, spec: first } });
  expect(created.status()).toBe(201);
  const { id } = await created.json();
  expect((await page.request.put(`/api/v1/design/templates/${id}`, { data: { name, spec: second } })).status()).toBe(
    200,
  );

  await openDesign(page, id);
  await expect(page.getByLabel('Accent', { exact: true })).toHaveValue('#7a2e8c');
  await openMore(page);
  await page.getByRole('menuitem', { name: 'History' }).click();
  const dialog = page.getByRole('dialog', { name: `Versions of ${name}` });
  const versions = dialog.getByRole('list', { name: 'Versions' });
  await expect(versions.getByRole('button', { name: /^Version 2\s*Current/ })).toBeVisible();
  await versions.getByRole('button', { name: /^Version 1/ }).click();
  await expect(dialog.getByRole('img', { name: 'Version 1, page 1' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Restore version 1' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByLabel('Accent', { exact: true })).toHaveValue('#1f6f4a');

  // History is kept: the restore is a new version.
  await openMore(page);
  await page.getByRole('menuitem', { name: 'History' }).click();
  await expect(versions.getByRole('button', { name: /^Version 3\s*Current/ })).toContainText('Restored from version 1');
  await expect(versions.getByRole('button')).toHaveCount(3);
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();

  await deleteDesign(page, id);
});

test('low contrast is a warning: the preview keeps rendering', async ({ page }) => {
  await openDesign(page, 'grid');
  await page.getByText('Layout', { exact: true }).click();
  await page.getByRole('button', { name: 'Select Notes' }).click();
  // Default text on the accent colour is hard to read, but it's the person's call.
  await page.getByRole('combobox', { name: 'Background' }).selectOption({ label: 'Accent' });
  await expect(
    page.getByRole('listitem').filter({ hasText: /Text colour “Text” on background “Accent” is hard to read/ }),
  ).toBeVisible();
  await expect(firstPage(page)).toBeVisible();
  await expect(page.getByRole('status').filter({ hasText: 'Preview paused' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Download PDF' })).toBeEnabled();
});
