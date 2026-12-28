import { defineConfig } from 'vitest/config'

// The tests mount the hooks directly, so the shared vite config's build plugins
// (react, tailwind) are not needed here; jsdom provides the DOM they render
// into.
export default defineConfig({
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.{ts,tsx}'],
  },
})
