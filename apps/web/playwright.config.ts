import { defineConfig, devices } from '@playwright/test';
import { ownerStatePath } from './e2e/owner';

// End-to-end tests run against the real single binary (API + embedded web app),
// in Playwright's own Chromium (a test-only download, never shipped). Build first with `make build` (or use `make e2e`).
// E2E_PORT lets several checkouts run browser tests at once.
const port = Number(process.env.E2E_PORT ?? 8099);
// A database just for browser tests (created by deploy/dev-init.sql; make db starts it).
const databaseURL =
  process.env.E2E_DATABASE_URL ?? 'postgres://invoice:invoice@127.0.0.1:5432/invoice_studio_e2e?sslmode=disable';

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
  projects: [
    // Signs in the e2e owner once (running the real setup wizard on a fresh
    // database) and saves the session for every other spec. See e2e/auth.setup.ts.
    { name: 'setup', testMatch: /auth\.setup\.ts/, use: { ...devices['Desktop Chrome'] } },
    {
      name: 'chromium',
      dependencies: ['setup'],
      use: {
        ...devices['Desktop Chrome'],
        viewport: { width: 1440, height: 1000 },
        storageState: ownerStatePath,
        // Headless Chromium hides scrollbars, but desktop browsers with a mouse
        // show classic ones that take up space. Show them so layout bugs that
        // depend on a scrollbar appearing are caught.
        launchOptions: { ignoreDefaultArgs: ['--hide-scrollbars'] },
      },
    },
  ],
  webServer: {
    command: './apps/api/bin/invoice-studio serve',
    cwd: '../..',
    env: { HTTP_ADDR: `127.0.0.1:${port}`, DATA_DIR: './.out/e2e-data', LOG_LEVEL: 'warn', DATABASE_URL: databaseURL },
    url: `http://127.0.0.1:${port}/api/v1/health`,
    reuseExistingServer: !process.env.CI,
    timeout: 30_000,
  },
});
