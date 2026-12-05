import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { call, ensureUser, login, signInAs } from './helpers'

// v0.4.3: the pictures the owner approves before items land (122, 107, and
// later 123 and 102), with E2E_SHOTS_V043=<folder>. Skipped in a normal
// run; it needs only the foundation (E2E_ONLY=v043-shots.spec.ts).
const out = process.env.E2E_SHOTS_V043
test.skip(!out, 'only when taking the v0.4.3 pictures (E2E_SHOTS_V043)')

const widths = [1440, 390] as const

/** Opens a route and lets its pictures on screen arrive. */
async function open(page: Page, path: string) {
  await page.goto(path)
  await page.waitForLoadState('networkidle')
  await expect(page.locator('h1, h2').first()).toBeAttached()
  await page
    .waitForFunction(() => Array.from(document.images).every((i) => i.complete), undefined, {
      timeout: 10_000,
    })
    .catch(() => {})
  await page.waitForTimeout(500)
}

const size = (page: Page, width: number) => page.setViewportSize({ width, height: width < 600 ? 844 : 1000 })

test('v0.4.3 pictures: one poster badge vocabulary (item 107)', async ({ page }) => {
  test.setTimeout(240_000)
  mkdirSync(out!, { recursive: true })
  await login(page)
  const shot = (name: string, full = false) =>
    page.screenshot({ path: join(out!, `107-${name}.png`), fullPage: full })
  for (const width of widths) {
    await size(page, width)
    for (const [name, path] of [
      ['home', '/'],
      ['films', '/films'],
      ['series', '/series'],
      ['music', '/music'],
      ['discover', '/discover'],
    ] as const) {
      await open(page, path)
      await shot(`${name}-${width}`)
      await shot(`${name}-${width}-full`, true)
    }
  }
})

test('v0.4.3 pictures: asking from search opens the details first (item 122)', async ({
  page,
  browser,
  baseURL,
}) => {
  test.setTimeout(180_000)
  mkdirSync(out!, { recursive: true })
  await login(page)
  const who = await ensureUser(page, 'Wyn')
  await call(page, 'PATCH', `/users/${who.id}`, { pages: ['discover', 'requests'] })
  for (const width of widths) {
    const m = await signInAs(browser, baseURL, who, { width })
    const shot = (name: string) => m.screenshot({ path: join(out!, `122-${name}-${width}.png`) })
    await m.goto('/ask')
    const pal = m.getByRole('dialog', { name: 'Search, add or run a command' })
    await pal.getByRole('combobox').fill('Saltmarsh')
    await expect(pal.getByText('Ask for it')).toBeVisible()
    await m.waitForTimeout(600)
    await shot('1-results')
    await pal.getByRole('option', { name: /Saltmarsh/ }).click()
    await expect(pal.getByRole('heading', { name: 'Saltmarsh', level: 2 })).toBeVisible()
    await m.waitForTimeout(600)
    await shot('2-details')
    if (width === 390) {
      await pal.getByRole('button', { name: 'Ask for Saltmarsh', exact: true }).click()
      await expect(pal.getByRole('button', { name: 'Asked: cancel the request for Saltmarsh' })).toBeVisible()
      await m.waitForTimeout(400)
      await shot('3-asked')
    }
    await m.context().close()
  }
})

test('v0.4.3 pictures: System · Memory, in use with the file cache apart (item 123)', async ({ page }) => {
  test.setTimeout(120_000)
  mkdirSync(out!, { recursive: true })
  await login(page)
  // The e2e server isn't in Docker, so it has no container numbers: these
  // are the owner's install's on 1 Dec (493 MB counted, 83 MB in use, a
  // 512 MB limit), then one in use near the limit.
  const MB = 1 << 20
  for (const [name, anon, total] of [
    ['calm', 83, 493],
    ['near', 430, 505],
  ] as const) {
    await page.route('**/api/v1/system/status', async (route) => {
      const res = await route.fetch()
      const st = await res.json()
      await route.fulfill({
        response: res,
        json: { ...st, memoryBytes: total * MB, memoryAnonBytes: anon * MB, memoryLimitBytes: 512 * MB },
      })
    })
    for (const width of widths) {
      await size(page, width)
      await open(page, '/system')
      await page.getByRole('heading', { name: 'Resources', level: 2 }).scrollIntoViewIfNeeded()
      await page.evaluate(() => window.scrollBy(0, -80))
      await page.waitForTimeout(300)
      await page.screenshot({ path: join(out!, `123-memory-${name}-${width}.png`) })
    }
    await page.unroute('**/api/v1/system/status')
  }
})
