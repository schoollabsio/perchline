import { defineConfig } from '@playwright/test'

// Playwright runs the structural responsive-layout checks (tests/providers.spec.ts and
// tests/responsive.spec.ts) against the Vite dev server. The /v2 API is mocked with
// fixed fixtures via route interception inside the specs, so no Go backend or live data
// is needed.
const PORT = 5199

export default defineConfig({
  testDir: './tests',
  fullyParallel: true,
  reporter: [['list']],
  use: {
    baseURL: `http://localhost:${PORT}`,
  },
  webServer: {
    command: `npx vite --port ${PORT} --strictPort`,
    url: `http://localhost:${PORT}`,
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
  },
})
