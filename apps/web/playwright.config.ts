import { defineConfig, devices } from '@playwright/test';

// End-to-end tests run against the real single binary (API + embedded web app),
// in Playwright's own Chromium (a test-only download, never shipped). Build first with `make build` (or use `make e2e`).
const port = 8099;

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['github'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 1000 } } }],
  webServer: {
    command: './apps/api/bin/invoice-studio serve',
    cwd: '../..',
    env: { HTTP_ADDR: `127.0.0.1:${port}`, DATA_DIR: './.out/e2e-data', LOG_LEVEL: 'warn' },
    url: `http://127.0.0.1:${port}/api/v1/health`,
    reuseExistingServer: !process.env.CI,
    timeout: 30_000,
  },
});
