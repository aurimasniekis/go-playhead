import { defineConfig, devices } from '@playwright/test'

// Each spec file gets its own server per project (e2e/server.ts, wired
// through the baseURL fixture in e2e/fixtures.ts), so there is no webServer
// here. E2E_OUTPUT_DIR keeps parallel checkouts' artefacts apart.
export default defineConfig({
  testDir: './e2e',
  outputDir: process.env.E2E_OUTPUT_DIR ?? 'test-results',
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  // The browser pins a timezone and locale so rendered dates are stable.
  // E2E_BROWSER_ARGS (space separated) adds Chromium flags where the environment needs them, such as a container.
  use: {
    trace: 'retain-on-failure',
    timezoneId: 'Europe/Vilnius',
    locale: 'en-GB',
    launchOptions: { args: (process.env.E2E_BROWSER_ARGS ?? '').split(/\s+/).filter(Boolean) },
  },
  projects: [
    { name: 'desktop', use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 } } },
    // iPhone 14 viewport, touch and user agent, rendered with Chromium.
    { name: 'phone', use: { ...devices['iPhone 14'], browserName: 'chromium', defaultBrowserType: 'chromium' } },
  ],
})
