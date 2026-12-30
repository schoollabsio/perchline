import { type Page, expect, test } from '@playwright/test'
import { FIXTURE_RUNS } from './fixtureRuns'

// Structural responsive-layout and keyboard checks for the shared shell, the
// overlays (chat drawer, send-message dialog) and the Inspector timeline with a
// populated runs list. No pixel/screenshot comparison: the assertions are on
// layout geometry, so the checks stay stable while the visual design evolves.
//
// The /v2 API never runs here: a route interception handler serves fixed
// fixtures (including a populated /v2/runs list, so the timeline is measured
// with data on screen, not only with the empty state), so the specs need
// neither the Go backend nor live data.
//
// The shell only reserves space for the drawer (a side-by-side split layout)
// from the xl breakpoint up; below it the drawer is an overlay and the top
// bar keeps its full width. The checks below pin that contract at every
// tested width, including the 640px and 768px breakpoints where the
// reserved-pane layout used to collapse the primary navigation to 0px and
// push the "+ Invoke" button underneath the drawer.

const WIDTHS = [375, 640, 768, 1024, 1280] as const
/** The breakpoints these layouts are built on (Tailwind 4 defaults). */
const SM = 640
/** Width at which the shell starts reserving space for the drawer (`xl` = 1280px). */
const SPLIT_MIN = 1280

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
  '/v2/runs': FIXTURE_RUNS,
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

interface Rect {
  x: number
  width: number
}

async function overflowPx(page: Page): Promise<number> {
  return page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
}

/** Read the layout boxes the checks assert on, straight from the page. */
function rect(page: Page, selector: string) {
  return page.evaluate((sel) => {
    const r = document.querySelector(sel)?.getBoundingClientRect()
    return r ? { x: r.x, width: r.width } : null
  }, selector)
}

/** The Inspector screen, measured with a populated timeline (never the empty
 * state): the run rows, the timeline container, and the "load more" sentinel
 * at the bottom of the list. */
const CONTENT = 'main.content'
const TIMELINE = `${CONTENT} .lib-card-body > div`
const RUN_ROW = `${CONTENT} .lib-card-body button`
const SENTINEL = `${CONTENT} .lib-card-body div[aria-hidden="true"]`

/**
 * The drawer slides in and the shell padding transitions, so sampling once can
 * catch a mid-transition frame. Sample the boxes the checks assert on until
 * two consecutive samples agree, so the measurements describe the settled
 * layout.
 */
async function settled(page: Page): Promise<void> {
  const sample = () =>
    page.evaluate(() => {
      const overflow = document.documentElement.scrollWidth - document.documentElement.clientWidth
      const box = (selector: string) => {
        const r = document.querySelector(selector)?.getBoundingClientRect()
        return r ? `${r.x}:${r.width}` : ''
      }
      return `${overflow}|${box('aside')}|${box('header')}|${box('[role="dialog"]')}`
    })
  let previous = await sample()
  for (let attempt = 0; attempt < 25; attempt += 1) {
    await page.waitForTimeout(60)
    const now = await sample()
    if (now === previous) return
    previous = now
  }
}

for (const width of WIDTHS) {
  const isSplit = width >= SPLIT_MIN

  test.describe(`responsive layout at ${width}px`, () => {
    test.use({ viewport: { width, height: 800 } })

    test('the shell does not overflow horizontally', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      await expect(page.locator('header').first()).toBeVisible()
      await settled(page)
      expect(await overflowPx(page), 'page must not scroll horizontally').toBeLessThanOrEqual(0)
    })

    test('the chat drawer opens without squeezing the top bar', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      await page.getByRole('button', { name: 'AI assistant' }).click()

      const drawer = page.locator('aside')
      await expect(drawer).toBeVisible()

      // The drawer itself always fits inside the viewport.
      await settled(page)
      const drawerBox = (await rect(page, 'aside'))!
      expect(drawerBox.x, 'drawer must not start left of the viewport').toBeGreaterThanOrEqual(-1)
      expect(drawerBox.x + drawerBox.width, 'drawer must fit the viewport').toBeLessThanOrEqual(width + 1)

      // The primary navigation must never collapse to 0px, whatever the
      // drawer does to the shell. This is the exact regression the 640px and
      // 768px checks exist for: the shell used to reserve a 420px side column
      // from the sm breakpoint up, leaving the top bar 220px of room.
      const navBox = (await rect(page, 'nav[aria-label="Primary"]'))!
      expect(navBox.width, 'primary navigation must not collapse to 0px').toBeGreaterThan(0)
      expect(navBox.x, 'primary navigation must start inside the viewport').toBeGreaterThanOrEqual(-1)

      if (!isSplit) {
        // Below the split breakpoint the drawer is an overlay: the shell keeps
        // the full viewport width, so nothing in the top bar gets squeezed.
        const headerBox = (await rect(page, 'header'))!
        expect(headerBox.width, 'the top bar must keep the full viewport width').toBe(width)
      } else {
        // At the split breakpoint the drawer takes part in the layout: the page
        // reserves a 420px column and no top bar control may sit underneath it.
        const headerBox = (await rect(page, 'header'))!
        expect(headerBox.width, 'the top bar must fit the reserved column').toBe(width - 420)
        for (const name of ['AI assistant', '+ Invoke']) {
          const box = await page.getByRole('button', { name }).boundingBox()
          expect(box, `${name} must have a layout box`).not.toBeNull()
          expect(
            box!.x + box!.width,
            `${name} must not extend under the drawer`,
          ).toBeLessThanOrEqual(drawerBox.x)
        }
      }

      expect(await overflowPx(page), 'page must not scroll horizontally').toBeLessThanOrEqual(0)
    })

    test('the send-message dialog fits within the viewport', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      await page.getByRole('button', { name: '+ Invoke' }).click()
      await expect(page.getByRole('dialog', { name: 'Send a message' })).toBeVisible()
      await settled(page)
      const dialog = (await rect(page, '[role="dialog"]'))!
      expect(dialog, 'dialog must have a layout box').not.toBeNull()
      expect(dialog.x, 'dialog must not start left of the viewport').toBeGreaterThanOrEqual(-1)
      expect(dialog.x + dialog.width, 'dialog must not extend past the right viewport edge').toBeLessThanOrEqual(width + 1)
      expect(await overflowPx(page), 'page must not scroll horizontally').toBeLessThanOrEqual(0)
    })
  })

  test.describe(`Inspector timeline at ${width}px`, () => {
    test.use({ viewport: { width, height: 800 } })

    test('the populated timeline does not overflow horizontally', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      await expect(page.locator(RUN_ROW).first()).toBeVisible()
      await expect(page.locator(SENTINEL)).toBeAttached()
      expect(await overflowPx(page), 'page must not scroll horizontally').toBeLessThanOrEqual(0)
    })

    test('run rows stack below sm and use the two-column grid from sm up', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      const row = page.locator(RUN_ROW).first()
      await expect(row).toBeVisible()
      const layout = await row.evaluate((el) => {
        const s = getComputedStyle(el)
        return {
          display: s.display,
          flexDirection: s.flexDirection,
          gridTemplateColumns: s.gridTemplateColumns,
        }
      })
      // The declared layout: the time and the run stack below sm, and the row
      // is a two-column grid (time | run) from sm up.
      if (width < SM) {
        expect(layout.display, 'row display below sm').toBe('flex')
        expect(layout.flexDirection, 'rows stack below sm').toBe('column')
      } else {
        expect(layout.display, 'row display from sm').toBe('grid')
        expect(layout.gridTemplateColumns.split(' ').filter((t) => t.length > 0).length, 'row grid track count').toBe(2)
      }
    })

    test('run rows, the timeline and the sentinel fit the viewport with data on screen', async ({ page }) => {
      await mockApi(page)
      await page.goto('/')
      await expect(page.locator(RUN_ROW).first()).toBeVisible()

      // The timeline container: the first block of the panel body, holding every
      // row. It must never be wider than the box the panel gave it.
      const timelineBox = await page.locator(TIMELINE).first().boundingBox()
      expect(timelineBox, 'the timeline must have a layout box').not.toBeNull()
      expect(timelineBox!.x, 'the timeline must not start left of the viewport').toBeGreaterThanOrEqual(-1)
      expect(timelineBox!.x + timelineBox!.width, 'the timeline must not extend past the right edge').toBeLessThanOrEqual(width + 1)

      // No row may be pushed past the viewport: the name truncates, the badge
      // and the duration stay fixed, so nothing hides behind a horizontal scroll.
      const rows = page.locator(RUN_ROW)
      for (const row of await rows.all()) {
        const box = await row.boundingBox()
        expect(box, 'every run row must have a layout box').not.toBeNull()
        expect(box!.x, 'run rows must not start left of the viewport').toBeGreaterThanOrEqual(-1)
        expect(box!.x + box!.width, 'run rows must not extend past the right edge').toBeLessThanOrEqual(width + 1)
      }

      // The "load more" sentinel sits at the bottom of the list: it must have a
      // layout box inside the viewport once scrolled to, with data above it.
      const sentinel = page.locator(SENTINEL)
      await sentinel.scrollIntoViewIfNeeded()
      const sentinelBox = await sentinel.boundingBox()
      expect(sentinelBox, 'the load-more sentinel must have a layout box').not.toBeNull()
      expect(sentinelBox!.x, 'the sentinel must not start left of the viewport').toBeGreaterThanOrEqual(-1)
      expect(sentinelBox!.x + sentinelBox!.width, 'the sentinel must not extend past the right edge').toBeLessThanOrEqual(width + 1)

      expect(await overflowPx(page), 'page must not scroll horizontally').toBeLessThanOrEqual(0)
    })
  })
}

test.describe('overlay keyboard accessibility', () => {
  test.use({ viewport: { width: 1280, height: 800 } })

  test('the closed chat drawer cannot receive focus', async ({ page }) => {
    await mockApi(page)
    await page.goto('/')
    const drawer = page.locator('aside')
    await expect(drawer).toHaveAttribute('inert', '')

    // Programmatic focus must also be rejected while the drawer is inert.
    const focusedInsideDrawer = await drawer.evaluate((element) => {
      const button = element.querySelector<HTMLButtonElement>('button')
      button?.focus()
      return element.contains(document.activeElement)
    })
    expect(focusedInsideDrawer).toBe(false)
  })

  test('chat moves focus in, closes with Escape, and restores the trigger', async ({ page }) => {
    await mockApi(page)
    await page.goto('/')
    const trigger = page.getByRole('button', { name: 'AI assistant' })
    await trigger.focus()
    await page.keyboard.press('Enter')

    const drawer = page.locator('aside')
    await expect(drawer).not.toHaveAttribute('inert', '')
    await expect(drawer.locator('button').first()).toBeFocused()

    await page.keyboard.press('Escape')
    await expect(drawer).toHaveAttribute('inert', '')
    await expect(trigger).toBeFocused()
  })

  test('the send dialog traps Tab and restores focus on Escape', async ({ page }) => {
    await mockApi(page)
    await page.goto('/')
    const trigger = page.getByRole('button', { name: '+ Invoke' })
    await trigger.focus()
    await page.keyboard.press('Enter')

    const dialog = page.getByRole('dialog', { name: 'Send a message' })
    const input = dialog.locator('#dialog-input')
    await expect(input).toBeFocused()
    await input.fill('hello')

    const send = dialog.getByRole('button', { name: 'Send', exact: true })
    await expect(send).toBeEnabled()
    await send.focus()
    await page.keyboard.press('Tab')
    const close = dialog.getByRole('button', { name: 'Close dialog' })
    await expect(close).toBeFocused()

    await page.keyboard.press('Shift+Tab')
    await expect(send).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(trigger).toBeFocused()
  })

  test('Escape closes only the topmost open overlay', async ({ page }) => {
    await mockApi(page)
    await page.goto('/')
    await page.getByRole('button', { name: 'AI assistant' }).click()
    const drawer = page.locator('aside')
    await expect(drawer).not.toHaveAttribute('inert', '')

    await page.getByRole('button', { name: '+ Invoke' }).click()
    const dialog = page.getByRole('dialog', { name: 'Send a message' })
    await expect(dialog).toBeVisible()

    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(drawer).not.toHaveAttribute('inert', '')

    // With the modal dismissed, Escape returns to the chat drawer.
    await page.keyboard.press('Escape')
    await expect(drawer).toHaveAttribute('inert', '')
  })
})
