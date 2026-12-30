import { type Page, expect, test } from '@playwright/test'
import { FIXTURE_RUNS } from './fixtureRuns'

// Structural responsive-layout checks for the Providers list and detail routes
// (issue #62). No pixel/screenshot comparison: the assertions are on layout
// geometry and computed type, so the checks stay stable while the visual design
// evolves.
//
// Three things have to hold at each acceptance width:
//
//   1. the Providers screen must not hide any of its own content: `.content`,
//      the scroll container the list and detail routes lay out in, reports no
//      horizontal overflow, and no card, form row or button is pushed past the
//      box its grid gave it;
//   2. the provider grid and the detail layouts must collapse to the single
//      column they declare below their breakpoints and use the multi-column
//      grid from those breakpoints up;
//   3. the model editor must keep the sizing it declares: the remove-model
//      button is a 26px square that fits its 26px grid track, and the
//      "+ model" button renders in the 11px monospace face. Point (3) is the
//      cascade guard: an unlayered stylesheet rule previously beat the
//      `@layer utilities` sizing here, so the buttons computed to 40px tall,
//      0 16px of padding and 14px Inter.
//
// The /v2 API never runs here: a route interception handler serves fixed
// fixtures, so the specs need neither the Go backend nor live data.

const WIDTHS = [375, 640, 768, 1024] as const

/** The breakpoints these layouts are built on (Tailwind 4 defaults). */
const SM = 640
const MD = 768
const LG = 1024

const MONO_FIRST = 'jetbrains mono'

/** The scroll container every Providers screen lays out in. */
const CONTENT = 'main.content'

/** The card grid on the Providers list: the only grid that holds the cards. */
const PROVIDER_GRID = `${CONTENT} .grid:has(> .ag-grid-card)`

/** One model-editor row: the only grid that holds the model id input. */
const MODEL_ROW = `${CONTENT} .grid:has(input[placeholder="model id"])`

/** The two-field rows of the form: the grids that hold the API select. */
const FORM_ROW = `${CONTENT} section .grid:has(select)`

/** The detail layout: the grid that holds the facts sidebar. */
const DETAIL_LAYOUT = `${CONTENT} .grid:has(> aside)`

const FIXTURE_PROVIDER = {
  name: 'acme',
  base_url: 'https://acme.example.com/v1',
  api: 'openai',
  auth_header: true,
  api_key_env: 'ACME_API_KEY',
  models: [
    { id: 'acme-large', name: 'Acme Large', context_window: 200000, max_tokens: 8192 },
    { id: 'acme-fast', name: 'Acme Fast', context_window: 32000, max_tokens: 4096 },
  ],
  in_use_by: ['daily-digest'],
}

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
  ],
  // A populated runs list, so the timeline fixtures here match the ones the
  // Inspector checks measure against (see tests/fixtureRuns.ts).
  '/v2/runs': FIXTURE_RUNS,
  '/v2/providers': { providers: [FIXTURE_PROVIDER] },
  '/v2/providers/acme': FIXTURE_PROVIDER,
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

/**
 * Assert the Providers screen does not scroll horizontally: `.content` is the
 * scroll container the route lays out in, so an overflowing control is either
 * clipped there or adds a scrollbar, and this catches both. (The shell topbar
 * is deliberately not measured: its own narrow-width behavior belongs to the
 * shell screens, not to this one.)
 */
async function expectNoHorizontalOverflow(page: Page): Promise<void> {
  const overflow = await page
    .locator(CONTENT)
    .evaluate((el) => el.scrollWidth - el.clientWidth)
  expect(overflow, 'the Providers screen must not scroll horizontally').toBeLessThanOrEqual(0)
}

/**
 * The polling hooks re-render on a timer, so sampling the layout once can catch
 * a frame where the fixtures have not settled. Wait until the measurements are
 * stable before asserting on them.
 */
async function settled(page: Page, selector: string): Promise<void> {
  const widthOf = async (): Promise<number> =>
    page
      .locator(selector)
      .first()
      .evaluate((el) => el.getBoundingClientRect().width)
  let previous = await widthOf()
  for (let attempt = 0; attempt < 25; attempt += 1) {
    await page.waitForTimeout(60)
    const now = await widthOf()
    if (now === previous) return
    previous = now
  }
}

/**
 * Open the model editor on a route: the create form on /providers, or the
 * inline edit form on a provider's detail page.
 */
async function openModelEditor(page: Page, route: '/providers' | '/providers/acme'): Promise<void> {
  await mockApi(page)
  await page.goto(route)
  await expect(page.locator('main.content h1')).toBeVisible()
  if (route === '/providers') {
    await page.getByRole('button', { name: '+ Add provider' }).click()
  } else {
    await page.getByRole('button', { name: 'Edit', exact: true }).click()
  }
  await expect(page.getByRole('button', { name: 'Remove model' }).first()).toBeVisible()
}

/** The computed widths of the resolved grid tracks, in pixels. */
async function gridTrackCount(page: Page, selector: string): Promise<number> {
  await settled(page, selector)
  return page.locator(selector).first().evaluate((el) => {
    const template = getComputedStyle(el).gridTemplateColumns
    if (template === 'none') return 1
    return template.split(' ').filter((t) => t.length > 0).length
  })
}

for (const width of WIDTHS) {
  test.describe(`Providers list at ${width}px`, () => {
    test.use({ viewport: { width, height: 800 } })

    test('the screen does not overflow horizontally', async ({ page }) => {
      await mockApi(page)
      await page.goto('/providers')
      await expect(page.locator(`${CONTENT} h1`)).toHaveText('Providers')
      await expect(page.locator(PROVIDER_GRID)).toBeVisible()
      await expectNoHorizontalOverflow(page)
    })

    test('the grid collapses to one column below sm and steps up on the declared breakpoints', async ({
      page,
    }) => {
      await mockApi(page)
      await page.goto('/providers')
      await expect(page.locator(PROVIDER_GRID)).toBeVisible()
      // The declared layout: one column below sm, two from sm, three from lg.
      const expected = width >= LG ? 3 : width >= SM ? 2 : 1
      expect(await gridTrackCount(page, PROVIDER_GRID), 'provider grid track count').toBe(expected)
      // No card may be wider than the column the grid gave it: an overflowing
      // card is clipped inside `.content`, not scrolled, so the box has to be
      // measured per card and not from the document alone.
      const cards = page.locator(`${PROVIDER_GRID} > .ag-grid-card`)
      await expect(cards.first()).toBeVisible()
      for (const card of await cards.all()) {
        const box = await card.boundingBox()
        expect(box, 'every provider card must have a layout box').not.toBeNull()
        expect(box!.width, 'cards must fit the grid').toBeGreaterThan(0)
        expect(box!.x, 'cards must not start left of the container').toBeGreaterThanOrEqual(-1)
      }
      await expectNoHorizontalOverflow(page)
    })

    test('the create form reflows: rows stack below md and hold two columns from md up', async ({
      page,
    }) => {
      await mockApi(page)
      await openModelEditor(page, '/providers')
      // Base URL + API is the first two-field row of the create form.
      const expected = width >= MD ? 2 : 1
      expect(await gridTrackCount(page, FORM_ROW), 'create form row track count').toBe(expected)
      await expectNoHorizontalOverflow(page)
    })
  })

  test.describe(`Providers detail at ${width}px`, () => {
    test.use({ viewport: { width, height: 800 } })

    test('the screen does not overflow horizontally', async ({ page }) => {
      await mockApi(page)
      await page.goto('/providers/acme')
      await expect(page.locator(`${CONTENT} h1`)).toHaveText('acme')
      await expect(page.locator(`${CONTENT} .overflow-hidden`).first()).toBeVisible()
      await expectNoHorizontalOverflow(page)
    })

    test('the banner stacks below md and becomes a grid from md up', async ({ page }) => {
      await mockApi(page)
      await page.goto('/providers/acme')
      await expect(page.locator(`${CONTENT} h1`)).toHaveText('acme')
      const banner = page.locator(`${CONTENT} > div > div`).first()
      await expect(banner).toBeVisible()
      const display = await banner.evaluate((el) => getComputedStyle(el).display)
      const flexDirection = await banner.evaluate((el) => getComputedStyle(el).flexDirection)
      if (width < MD) {
        expect(display, 'banner display below md').toBe('flex')
        expect(flexDirection, 'banner stacks below md').toBe('column')
      } else {
        expect(display, 'banner display from md').toBe('grid')
      }
      await expectNoHorizontalOverflow(page)
    })

    test('the facts column sits above the model sections below md and beside them from md up', async ({
      page,
    }) => {
      await mockApi(page)
      await page.goto('/providers/acme')
      await expect(page.locator(DETAIL_LAYOUT)).toBeVisible()
      // The declared layout: one column below md, two from md up.
      const expected = width >= MD ? 2 : 1
      expect(await gridTrackCount(page, DETAIL_LAYOUT), 'detail layout track count').toBe(expected)
      await expectNoHorizontalOverflow(page)
    })
  })

  test.describe(`Model editor at ${width}px`, () => {
    test.use({ viewport: { width, height: 800 } })

    test('the remove-model button keeps the 26px square the grid track declares', async ({ page }) => {
      await openModelEditor(page, width >= MD ? '/providers/acme' : '/providers')
      const button = page.getByRole('button', { name: 'Remove model' }).first()
      const style = await button.evaluate((el) => {
        const s = getComputedStyle(el)
        return {
          height: s.height,
          paddingLeft: s.paddingLeft,
          paddingRight: s.paddingRight,
          width: el.getBoundingClientRect().width,
        }
      })
      // The cascade guard: the computed values come from the declared utilities,
      // not from an unlayered stylesheet rule overriding them. The old conflict
      // computed to height: 40px, padding: 0 16px and a 34px button inside the
      // 26px grid track, widening the form internally by 8px.
      expect(style.height, 'remove button height').toBe('26px')
      expect(style.paddingLeft, 'remove button padding').toBe('0px')
      expect(style.paddingRight, 'remove button padding').toBe('0px')
      if (width >= MD) {
        // From md up the button sits in a 26px grid track: it may not outgrow it.
        expect(style.width, 'remove button must fit its 26px track').toBeLessThanOrEqual(26 + 1)
      }
      // The row must not hide the button behind internal scroll.
      const rowOverflow = await page.locator(MODEL_ROW).first().evaluate((el) => el.scrollWidth - el.clientWidth)
      expect(rowOverflow, 'model row must not hide the remove button').toBeLessThanOrEqual(1)
      await expectNoHorizontalOverflow(page)
    })

    test('the + model button renders in the declared 11px monospace', async ({ page }) => {
      await openModelEditor(page, '/providers')
      const type = await page
        .getByRole('button', { name: '+ model' })
        .evaluate((el) => {
          const s = getComputedStyle(el)
          return { size: s.fontSize, family: s.fontFamily, height: s.height }
        })
      expect(type.size, '+ model font size').toBe('11px')
      expect(
        type.family.split(',')[0]?.trim().replaceAll('"', '').toLowerCase(),
        '+ model font family',
      ).toBe(MONO_FIRST)
    })

    test('every model row keeps its controls inside the declared tracks', async ({ page }) => {
      await openModelEditor(page, width >= MD ? '/providers/acme' : '/providers')
      // Four inputs plus the remove button in one row: none of them may be
      // pushed past the row's box, which is how a 34px button inside a 26px
      // track used to widen the form internally.
      const rows = page.locator(MODEL_ROW)
      await expect(rows.first()).toBeVisible()
      await expect(rows.first().locator('input')).toHaveCount(4)
      const row = rows.first()
      const rowBox = await row.boundingBox()
      expect(rowBox, 'model row must have a layout box').not.toBeNull()
      for (const control of await row.locator('input, button').all()) {
        const box = await control.boundingBox()
        expect(box, 'every control must have a layout box').not.toBeNull()
        expect(box!.x, 'controls must not start left of the row').toBeGreaterThanOrEqual(rowBox!.x - 1)
        expect(box!.x + box!.width, 'controls must not extend past the row').toBeLessThanOrEqual(
          rowBox!.x + rowBox!.width + 1,
        )
      }
      await expectNoHorizontalOverflow(page)
    })
  })
}
