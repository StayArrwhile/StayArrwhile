import { expect, test } from '@playwright/test'
import { axe, call, login } from './helpers'

// v0.3.1 (field notes item 58): Background work, Gentle or Normal, beside
// the resource dials on System; subtitle syncs on Activity, one at a time,
// with how long each is likely to take and Cancel all. Runs after the phase
// specs, so the owner exists.
test.describe.configure({ mode: 'serial' })

test('System: Background work is Gentle by default and can be Normal', async ({ page }) => {
  await login(page)
  await page.goto('/system')
  const group = page.getByRole('group', { name: 'Background work' })
  const gentle = group.getByRole('button', { name: 'Gentle' })
  const normal = group.getByRole('button', { name: 'Normal' })
  await expect(gentle).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByText('Subtitle syncs always run one at a time, at low priority.')).toBeVisible()
  await normal.click()
  await expect(normal).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByText('● saved')).toBeVisible()
  await page.reload()
  await expect(
    page.getByRole('group', { name: 'Background work' }).getByRole('button', { name: 'Normal' }),
  ).toHaveAttribute('aria-pressed', 'true')
  await axe(page, '/system')
  await page.getByRole('group', { name: 'Background work' }).getByRole('button', { name: 'Gentle' }).click()
  await expect(gentle).toHaveAttribute('aria-pressed', 'true')
})

test('Activity: subtitle syncs say how long and offer Cancel all', async ({ page }) => {
  await login(page)
  // The fixtures have no sync waiting, so the activity answer is given here;
  // Cancel all goes to the real server (nothing to cancel there).
  // The server's clock, which the e2e server sets to the fixture date.
  const { now } = await call<{ now: number }>(page, 'GET', '/system/summary')
  await page.route('**/api/v1/subtitles/activity', async (route) => {
    const res = await route.fetch()
    const body = await res.json()
    body.syncs = {
      running: { mediaFileId: 1, title: 'Northlight', lang: 'en', expectedS: 500, startedAt: now - 60_000 },
      queued: [
        { jobId: 91, mediaFileId: 2, title: 'Halcyon Road', lang: 'en', expectedS: 300 },
        { jobId: 92, mediaFileId: 3, title: 'Undertow · S02E03', lang: 'fr', expectedS: 40 },
      ],
      queuedCount: 2,
      queuedExpectedS: 340,
    }
    await route.fulfill({ response: res, json: body })
  })
  let cancelled = false
  await page.route('**/api/v1/subtitles/syncs/cancel', async (route) => {
    cancelled = true
    await route.continue()
  })
  await page.goto('/activity')
  const panel = page.getByRole('region', { name: /Subtitle syncs/ })
  await expect(panel).toContainText('Northlight · en · syncing')
  await expect(panel).toContainText('about 7 min left')
  await expect(panel).toContainText('Halcyon Road · en · waiting')
  await expect(panel).toContainText('about 5 min')
  await expect(panel).toContainText('under a minute')
  await expect(panel).toContainText('2 queued · about 6 min in all')
  await axe(page, '/activity')
  await panel.getByRole('button', { name: 'Cancel all' }).click()
  await expect.poll(() => cancelled).toBe(true)
})

// Item 63: EXT (ext.to) is in the Add indexer picker, marked as needing
// FlareSolverr, which is ticked when it's picked. Nothing is saved, and the
// real site is never contacted.
test('Indexers: EXT is in the picker and needs FlareSolverr', async ({ page }) => {
  await login(page)
  await page.goto('/indexers')
  await page.getByRole('button', { name: 'Add indexer' }).click()
  const add = page.getByRole('dialog', { name: 'Add indexer' })
  // v0.3.3 (item 62): the picker's Popular row, with a badge for what it needs.
  const ext = add
    .getByRole('group', { name: 'Popular' })
    .getByRole('option', { name: 'EXT needs FlareSolverr' })
  // The badge shows ▲ FlareSolverr; a screen reader hears “needs FlareSolverr”.
  await expect(ext).toContainText(/▲ ?needs FlareSolverr/)
  await ext.click()
  await expect(add.getByRole('list', { name: 'What EXT needs' })).toContainText(
    'Behind a browser challenge: needs FlareSolverr',
  )
  await expect(add.getByLabel(/Route through FlareSolverr/)).toBeChecked()
  await expect(add.getByRole('radio', { name: 'ext.to' })).toBeChecked()
  await axe(page, '/indexers')
  await add.getByRole('button', { name: 'Cancel' }).click()
})
