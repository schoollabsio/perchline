import { type Page, expect, test } from '@playwright/test'

// Structural responsive-layout checks for the shared shell and the overlays
// (chat drawer, send-message dialog). No pixel/screenshot comparison: the
// assertions are on layout geometry, so the checks stay stable while the
// visual design evolves.
//
// The /v2 API never runs here: a route interception handler serves fixed
// fixtures, so the specs need neither the Go backend nor live data.

const WIDTHS = [375, 640, 768, 1024] as const

/** Fixed API fixtures, keyed by the /v2 path (query strings ignored). */
const FIXTURES: Record<string, unknown> = {
  '/v2/health': { status: 'ok', operators: 2, api_version: 'v2', running: 0, execution: 'local' },
  '/v2/operators': [
    {
      id: 'daily-digest',
      name: 'Daily digest',
      description: 'Summarize yesterday into a digest.',
      enabled: true,
      running: 0,
      last_run: null,
    },
    {
      id: 'inbox-triage',
      name: 'Inbox triage',
      description: 'Sort and label the inbox.',
      enabled: true,
      running: 0,
      last_run: null,
    },
  ],
  '/v2/runs': [],
  '/v2/providers': { providers: [] },
  '/v2/secrets': { secrets: [] },
  '/v2/chat': { messages: [] },
}

/**
 * Serve the fixed fixtures from a route interception handler registered before
 * any navigation, so no request ever reaches a backend.
 */
async function mockApi(page: Page): Promise<void> {
  await page.route('**/v2/**', async (route) => {
    const { pathname } = new URL(route.request().url())
    const body = FIXTURES[pathname] ?? {}
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(body),
    })
  })
}

interface Geometry {
  overflow: number
  drawer: string
  dialog: string
}

/** Read the layout numbers the checks assert on, straight from the page. */
async function geometry(page: Page): Promise<Geometry> {
  return page.evaluate(() => {
    const box = (selector: string) => {
      const r = document.querySelector(selector)?.getBoundingClientRect()
      return r ? `${r.x}:${r.width}` : ''
    }
    return {
      overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      drawer: box('.chat-drawer'),
      dialog: box('.dialog-panel'),
    }
  })
}

/**
 * The drawer slides in and the shell padding transitions, so sampling once can
 * catch a mid-transition frame. Wait until two consecutive samples agree and
 * the measurements below describe the settled layout.
 */
async function waitForSettledLayout(page: Page): Promise<Geometry> {
  let previous = await geometry(page)
  for (let attempt = 0; attempt < 25; attempt += 1) {
    await page.waitForTimeout(60)
    const now = await geometry(page)
    if (now.overflow === previous.overflow && now.drawer === previous.drawer && now.dialog === previous.dialog) {
      return now
    }
    previous = now
  }
  return previous
}

/** Assert the document itself does not scroll horizontally at the current width. */
async function expectNoHorizontalOverflow(page: Page): Promise<void> {
  const { overflow } = await waitForSettledLayout(page)
  expect(overflow, 'page must not scroll horizontally').toBeLessThanOrEqual(0)
}

/** Assert an element fits inside the viewport at the current width. */
async function expectFitsInViewport(page: Page, selector: string): Promise<void> {
  await expect(page.locator(selector)).toBeVisible()
  const { width: viewportWidth } = page.viewportSize()!
  await waitForSettledLayout(page)
  const [box, overflow] = await Promise.all([
    page.evaluate((sel) => {
      const r = document.querySelector(sel)?.getBoundingClientRect()
      return r ? { x: r.x, width: r.width } : null
    }, selector),
    page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth),
  ])
  expect(box, `${selector} must have a layout box`).not.toBeNull()
  expect(box!.x, `${selector} must not start left of the viewport`).toBeGreaterThanOrEqual(-1)
  expect(
    box!.x + box!.width,
    `${selector} must not extend past the right viewport edge`,
  ).toBeLessThanOrEqual(viewportWidth + 1)
  expect(overflow, 'page must not scroll horizontally').toBeLessThanOrEqual(0)
}

for (const width of WIDTHS) {
  test.describe(`responsive layout at ${width}px`, () => {
    test.use({ viewport: { width, height: 800 } })

    test('the shell does not overflow horizontally', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      await expect(page.locator('.topbar')).toBeVisible()
      await expect(page.locator('.chat-drawer')).toHaveCount(1)
      await expectNoHorizontalOverflow(page)
    })

    test('the chat drawer fits within the viewport', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      await page.getByRole('button', { name: 'AI assistant' }).click()
      await expect(page.locator('.chat-drawer.open')).toBeVisible()
      await expect(page.locator('.chat-head')).toBeVisible()
      await expectFitsInViewport(page, '.chat-drawer.open')
    })

    test('the send-message dialog fits within the viewport', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      await page.locator('.btn-msg').click()
      await expect(page.getByRole('dialog', { name: 'Send a message' })).toBeVisible()
      await expectFitsInViewport(page, '.dialog-panel')
    })
  })
}