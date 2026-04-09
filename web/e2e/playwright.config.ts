import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: '.',
  timeout: 60_000,
  fullyParallel: false,
  retries: 0,
  reporter: [['list']],
  use: {
    baseURL: 'http://localhost:3006',
    headless: true,
    screenshot: 'only-on-failure',
    viewport: { width: 1440, height: 900 },
  },
});
