import { defineConfig } from '@playwright/test';

const baseURL = 'http://127.0.0.1:4332/lazyclash/';

export default defineConfig({
  testDir: './tests',
  use: { baseURL, channel: process.env.PLAYWRIGHT_CHANNEL, locale: 'zh-CN', colorScheme: 'dark' },
  webServer: {
    command: 'npm run preview -- --port 4332 --ignore-lock',
    url: baseURL,
  },
});
