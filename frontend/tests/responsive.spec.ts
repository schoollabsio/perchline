import { type Page, expect, test } from '@playwright/test'

// Structural responsive-layout checks for the shared shell and the overlays
// (chat drawer, send-message dialog). No pixel/screenshot comparison: the
// assertions are on layout geometry, so the checks stay stable while the
// visual design evolves.
//
// Two separate things have to hold, and the document alone cannot tell them
// apart:
//
//   1. the page must not scroll horizontally;
//   2. the shell must not hide any of its own controls.
//
// (2) is the one that bites. An overflowing topbar is clipped, not scrolled, so
// the document still measures 0 while a control is pushed out from under the
// open drawer. Every check below therefore measures the topbar's own box as well
// as the document's.
//
// The /v2 API never runs here: a route interception handler serves fixed
// fixtures, so the specs need neither the Go backend nor live data.

// 1280 is on the list because the open drawer costs the topbar 420px: a 1280px
// screen lays the topbar out in 860px, which is tight enough to overflow.
// Stopping the list at 1024 missed that.
const WIDTHS = [375, 640, 768, 1024, 1280] as const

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
 * The controls the checks treat as "the topbar's own". They sit at the far right
 * of the bar, so they are the first things an open drawer covers.
 */
const TOPBAR_CONTROLS = [
  { selector: '.btn-chat', label: 'AI assistant' },
  { selector: '.btn-msg', label: '+ Invoke' },
] as const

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

/** A laid-out element, reduced to the horizontal extent the checks assert on. */
interface Span {
  x: number
  width: number
}

interface Metrics {
  docOverflow: number
  /** What the topbar was given, and how much it wanted to lay out in. */
  topbar: { client: number; scroll: number }
  drawer: Span | null
  dialog: Span | null
}

/** Read the layout numbers the checks assert on, straight from the page. */
async function metrics(page: Page): Promise<Metrics> {
  return page.evaluate(() => {
    const span = (selector: string): Span | null => {
      const r = document.querySelector(selector)?.getBoundingClientRect()
      return r ? { x: r.x, width: r.width } : null
    }
    const topbar = document.querySelector<HTMLElement>('.topbar')
    return {
      docOverflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      topbar: { client: topbar?.clientWidth ?? 0, scroll: topbar?.scrollWidth ?? 0 },
      drawer: span('.chat-drawer.open'),
      dialog: span('.dialog-panel'),
    }
  })
}

/**
 * The drawer slides in and the shell padding transitions, so sampling once can
 * catch a mid-transition frame. Wait until two consecutive samples agree and
 * the measurements below describe the settled layout.
 */
async function settled(page: Page): Promise<Metrics> {
  const key = (m: Metrics): string =>
    [m.docOverflow, m.topbar.client, m.topbar.scroll, m.drawer?.x, m.drawer?.width, m.dialog?.x, m.dialog?.width].join('|')

  let previous = await metrics(page)
  for (let attempt = 0; attempt < 25; attempt += 1) {
    await page.waitForTimeout(60)
    const now = await metrics(page)
    if (key(now) === key(previous)) return now
    previous = now
  }
  return previous
}

/** Assert the document itself does not scroll horizontally at the current width. */
async function expectNoHorizontalOverflow(page: Page): Promise<void> {
  const m = await settled(page)
  expect(m.docOverflow, 'page must not scroll horizontally').toBeLessThanOrEqual(0)
}

/**
 * The topbar must lay all of its controls out inside the box the shell gave it.
 *
 * This is the assertion a document-level check cannot make: the topbar's
 * overflow is clipped rather than scrolled, so a topbar holding 880px of
 * controls inside 604px still leaves the document measuring 0. The controls that
 * do not fit are simply pushed out from under the open drawer, out of reach.
 */
async function expectTopbarContentFits(page: Page): Promise<void> {
  const m = await settled(page)
  expect(m.topbar.client, 'the topbar must have a layout box').toBeGreaterThan(0)
  expect(
    m.topbar.scroll,
    `the topbar holds ${m.topbar.scroll}px of controls in the ${m.topbar.client}px the shell gave it`,
  ).toBeLessThanOrEqual(m.topbar.client + 1)
}

/**
 * Assert a control is really the thing a click lands on, not merely present in
 * the DOM. A visibility check passes for a control that is laid out and then
 * covered by an overlay; a hit test at its centre does not.
 */
async function expectControlUncovered(page: Page, selector: string, label: string): Promise<void> {
  const coveredBy = await page.locator(selector).evaluate((el) => {
    const r = el.getBoundingClientRect()
    if (r.width === 0 || r.height === 0) return 'it has no layout box'
    const hit = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)
    if (!hit) return 'it is outside the viewport'
    if (hit === el || el.contains(hit)) return null
    return `it is covered by ${hit.className?.toString?.() || hit.tagName}`
  })
  expect(coveredBy, `${label} must be reachable`).toBeNull()
}

/** Assert an overlay fits inside the viewport at the current width. */
async function expectFitsInViewport(page: Page, selector: string): Promise<void> {
  const locator = page.locator(selector)
  await expect(locator).toBeVisible()
  const { width: viewportWidth } = page.viewportSize()!
  const span = await settled(page).then((m) => (selector === '.chat-drawer.open' ? m.drawer : m.dialog))
  expect(span, `${selector} must have a layout box`).not.toBeNull()
  expect(span!.x, `${selector} must not start left of the viewport`).toBeGreaterThanOrEqual(-1)
  expect(span!.x + span!.width, `${selector} must not extend past the right viewport edge`).toBeLessThanOrEqual(
    viewportWidth + 1,
  )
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
      await expectTopbarContentFits(page)
    })

    test('the topbar controls stay reachable with the drawer closed', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      // Nothing overlaps the topbar here, so each control has to be the thing a
      // click actually lands on.
      for (const control of TOPBAR_CONTROLS) {
        await expect(page.locator(control.selector), `${control.label} must be visible`).toBeVisible()
        await expectControlUncovered(page, control.selector, control.label)
      }
    })

    test('the open drawer leaves the topbar controls reachable', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      await page.getByRole('button', { name: 'AI assistant' }).click()
      await expect(page.locator('.chat-drawer.open')).toBeVisible()
      // The regression this guards. An open drawer reserves a fixed side column,
      // and the topbar has to lay out in what is left of it. If the topbar
      // overflows instead, the controls that do not fit are clipped away and
      // unreachable while the document still measures 0.
      await expectTopbarContentFits(page)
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