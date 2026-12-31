import { type Page, expect, test } from '@playwright/test'

const operators = [
  { id: 'writer', name: 'Writer' },
  { id: 'reviewer', name: 'Reviewer' },
  { id: 'publisher', name: 'Publisher' },
  { id: 'editor', name: 'Editor' },
  { id: 'unassigned', name: 'Unassigned operator' },
]

const lines = [
  {
    id: 'assembly',
    name: 'Assembly',
    output: 'assembled part',
    lead_operator_id: 'writer',
    operator_ids: ['writer', 'reviewer', 'publisher', 'editor'],
    child_line_ids: ['quality'],
  },
  {
    id: 'quality',
    name: 'Quality',
    output: 'inspected part',
    operator_ids: ['reviewer'],
    child_line_ids: [],
  },
]

const FIXTURES: Record<string, unknown> = {
  '/v2/health': { status: 'ok', operators: 4, api_version: 'v2', running: 0, execution: 'local' },
  '/v2/operators': operators,
  '/v2/operators/writer': operators[0],
  '/v2/operators/reviewer': operators[1],
  '/v2/operators/publisher': operators[2],
  '/v2/operators/editor': operators[3],
  '/v2/operators/unassigned': operators[4],
  '/v2/lines': lines,
  '/v2/lines/assembly': lines[0],
  '/v2/lines/quality': lines[1],
  '/v2/providers': { providers: [] },
  '/v2/secrets': { secrets: [] },
  '/v2/runs': [],
  '/v2/chat': { messages: [] },
}

async function mockApi(page: Page): Promise<void> {
  await page.route('**/v2/**', async (route) => {
    const { pathname } = new URL(route.request().url())
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(FIXTURES[pathname] ?? {}),
    })
  })
}

async function expectNoHorizontalOverflow(page: Page): Promise<void> {
  const overflow = await page.locator('main.content').evaluate((el) => el.scrollWidth - el.clientWidth)
  expect(overflow, 'Lines workspace must not scroll horizontally').toBeLessThanOrEqual(0)
}

for (const width of [375, 768, 1280] as const) {
  test.describe(`Lines workspace at ${width}px`, () => {
    test.use({ viewport: { width, height: 800 } })

    test('shows the appropriate list and detail panes without overflow', async ({ page }) => {
      await mockApi(page)
      await page.goto('/lines')

      const list = page.getByTestId('lines-list')
      const detail = page.getByTestId('line-detail-pane')
      await expect(list).toBeVisible()
      await expect(page.getByRole('button', { name: 'Open Line Assembly' })).toBeVisible()
      await expect(page.getByTestId('unassigned-operators')).toBeVisible()
      if (width >= 768) {
        await expect(detail).toBeVisible()
        await expect(page.getByTestId('line-detail-panel')).toBeVisible()
      } else {
        await expect(detail).toBeHidden()
      }
      await expectNoHorizontalOverflow(page)
    })
  })
}

test.describe('mobile Lines flow', () => {
  test.use({ viewport: { width: 375, height: 800 } })

  test('line cards open a detail route and back returns to the list', async ({ page }) => {
    await mockApi(page)
    await page.goto('/lines')

    await page.getByRole('button', { name: 'Open Line Assembly' }).click()
    await page.waitForURL('**/lines/assembly')
    await expect(page.getByTestId('lines-list')).toBeHidden()
    await expect(page.getByTestId('line-detail-pane')).toBeVisible()
    await expect(page.getByTestId('line-detail-panel')).toBeVisible()
    await expect(page.getByRole('button', { name: '← Back to lines' })).toBeVisible()
    await expect(page.getByTestId('line-detail-pane').getByText('Editor (editor)')).toBeVisible()

    await page.getByRole('button', { name: '← Back to lines' }).click()
    await page.waitForURL('**/lines')
    await expect(page.getByTestId('lines-list')).toBeVisible()
    await expect(page.getByTestId('line-detail-pane')).toBeHidden()
  })

  test('roster chips open operator details', async ({ page }) => {
    await mockApi(page)
    await page.goto('/lines/assembly')

    await page.getByTestId('line-detail-pane').getByRole('button', { name: 'Open operator Writer' }).click()
    await page.waitForURL('**/operators/writer')
    await expect(page).toHaveURL(/\/operators\/writer$/)
  })
})
