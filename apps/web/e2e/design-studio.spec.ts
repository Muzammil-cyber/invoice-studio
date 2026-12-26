import { readFile } from 'node:fs/promises';
import { expect, type Page, test } from '@playwright/test';

const firstPage = (page: Page) => page.getByRole('img', { name: /^Page 1 of / });

test.beforeEach(async ({ page }) => {
  await page.goto('/design?template=spec');
  await expect(firstPage(page)).toBeVisible();
});

test('shows a live preview of the chosen template', async ({ page }) => {
  await expect(page.getByRole('button', { name: 'Change design (current: Spec)' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Select Masthead' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Select Line items' })).toBeVisible();
});

test('switching template updates the URL and the preview', async ({ page }) => {
  const before = await firstPage(page).getAttribute('src');
  await page.getByRole('button', { name: /^Change design/ }).click();
  const gallery = page.getByRole('dialog', { name: 'Choose a design' });
  await expect(gallery.getByRole('button', { name: /^Spec/, pressed: true })).toBeVisible();
  await gallery.getByRole('searchbox', { name: 'Search designs' }).fill('swiss');
  await gallery.getByRole('button', { name: /^Grid/ }).click();
  await expect(gallery).toBeHidden();
  await expect(page).toHaveURL(/template=grid/);
  await expect(page.getByRole('button', { name: 'Change design (current: Grid)' })).toBeVisible();
  await expect(firstPage(page)).not.toHaveAttribute('src', before ?? '');
});

test('a long invoice flows onto a second page', async ({ page }) => {
  await page.getByRole('button', { name: 'View options' }).click();
  await page.getByText('30 lines', { exact: true }).click();
  await expect(page.getByRole('img', { name: 'Page 2 of 2' })).toBeVisible();
});

test('option toggles keep their shape, even with long labels', async ({ page }) => {
  await page.getByRole('button', { name: 'Select Masthead' }).click();
  const switches = page.getByRole('switch');
  await expect(switches.first()).toBeVisible();
  // Make every label long enough to wrap, as a long translation or prop description would.
  await page.evaluate(() => {
    for (const sw of document.querySelectorAll('[role="switch"]')) {
      const label = sw.previousElementSibling;
      if (label) label.textContent = 'A much longer option label that has to wrap onto two or three lines';
    }
  });
  for (const sw of await switches.all()) {
    const track = await sw.boundingBox();
    const knob = await sw.locator('span').boundingBox();
    expect(track, 'switch is rendered').not.toBeNull();
    expect(knob, 'switch knob is rendered').not.toBeNull();
    if (!track || !knob) continue;
    expect(track.width).toBeCloseTo(36, 0);
    expect(track.height).toBeCloseTo(20, 0);
    expect(knob.x).toBeGreaterThanOrEqual(track.x);
    expect(knob.x + knob.width).toBeLessThanOrEqual(track.x + track.width + 0.5);
  }
});

test('turning the logo off re-renders the preview', async ({ page }) => {
  await page.getByRole('button', { name: 'Select Masthead' }).click();
  const showLogo = page.getByRole('switch', { name: 'Show logo' });
  await expect(showLogo).toHaveAttribute('aria-checked', 'true');
  const before = await firstPage(page).getAttribute('src');
  await showLogo.click();
  await expect(showLogo).toHaveAttribute('aria-checked', 'false');
  await expect(firstPage(page)).not.toHaveAttribute('src', before ?? '');
});

test('downloads the design as a PDF', async ({ page }) => {
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Download PDF' }).click(),
  ]);
  expect(download.suggestedFilename()).toBe('spec-preview.pdf');
  const bytes = await readFile(await download.path());
  expect(bytes.subarray(0, 5).toString()).toBe('%PDF-');
});

test('panels scroll on their own; the page and sidebar stay put', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 700 });
  const sizes = await page.evaluate(() => {
    const doc = document.scrollingElement as HTMLElement;
    const sidebar = document.querySelector('body aside') as HTMLElement;
    const stylePanel = document.querySelector('main aside > div') as HTMLElement;
    return {
      viewport: window.innerHeight,
      pageScroll: doc.scrollHeight - doc.clientHeight,
      sidebar: sidebar.getBoundingClientRect().height,
      panelScrolls: stylePanel.scrollHeight > stylePanel.clientHeight,
    };
  });
  expect(sizes.pageScroll, 'the page itself never scrolls').toBe(0);
  expect(sizes.sidebar, 'the sidebar fills the window').toBe(sizes.viewport);
  expect(sizes.panelScrolls, 'the style panel scrolls inside itself').toBe(true);

  // Scrolling the style panel to the end leaves the sidebar and header in place.
  await page.getByRole('heading', { name: 'Colours' }).scrollIntoViewIfNeeded();
  await expect(page.getByRole('link', { name: 'Design Studio' })).toBeInViewport();
  await expect(page.getByRole('button', { name: 'Download PDF' })).toBeInViewport();
});

test('fit-to-width zoom settles instead of shaking, at any window height', async ({ page }) => {
  const zoom = page.getByTitle('Fit to width');
  const a4 = await zoom.textContent();
  await page.getByText('US Letter', { exact: true }).click();
  // Letter is wider than A4, so the fitted zoom drops once its preview arrives.
  await expect(zoom).not.toHaveText(a4 ?? '');
  // The page fits by width; at some heights it is just tall enough to need a
  // scrollbar, which narrows the desk, which shrinks the page… Check many sizes.
  for (let height = 640; height <= 1100; height += 15) {
    await page.setViewportSize({ width: 1440, height });
    await page.waitForTimeout(200);
    const seen = new Set<string>();
    for (let i = 0; i < 8; i++) {
      seen.add((await zoom.textContent()) ?? '');
      await page.waitForTimeout(60);
    }
    expect([...seen], `zoom keeps changing at ${height}px tall`).toHaveLength(1);
  }
});
