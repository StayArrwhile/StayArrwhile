import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Browser, type Page } from '@playwright/test'
import { login } from './helpers'

// v0.3.0 (F25 phase 1): the before-and-after pictures, with
// E2E_SHOTS_V030=<folder> (tools\media.ps1 -Shots took them for v0.3.0; it takes v0.3.3's now). Skipped in a normal
// run. The same file runs on the release before (the "before" set) and on
// this one, so it leans only on addresses and on things both shells have.
const out = process.env.E2E_SHOTS_V030
test.skip(!out, 'only when taking the v0.3.0 pictures (E2E_SHOTS_V030)')

const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
const ruthPassword = 'a long local password for ruth'

async function api<T>(page: Page, path: string): Promise<T> {
  const res = await page.request.get(`/api/v1${path}`)
  expect(res.ok(), `${path}: ${res.status()}`).toBe(true)
  return (await res.json()) as T
}

/** Opens a route and lets its pictures on screen arrive. */
async function open(page: Page, path: string) {
  await page.goto(path)
  await page.waitForLoadState('networkidle')
  await expect(page.locator('h1, h2').first()).toBeVisible()
  await page
    .waitForFunction(
      () =>
        Array.from(document.images).every((i) => {
          const r = i.getBoundingClientRect()
          const away =
            r.width === 0 ||
            r.bottom <= 0 ||
            r.top >= window.innerHeight ||
            r.right <= 0 ||
            r.left >= window.innerWidth
          return i.complete || away
        }),
      undefined,
      { timeout: 10_000 },
    )
    .catch(() => {})
  await page.waitForTimeout(400)
}

async function member(browser: Browser, baseURL: string | undefined, width: number, height: number) {
  const ctx = await browser.newContext({ baseURL, viewport: { width, height }, reducedMotion: 'reduce' })
  await ctx.route(realPlex, (route) => route.abort('blockedbyclient'))
  const page = await ctx.newPage()
  await page.goto('/login')
  await page.getByLabel('Username', { exact: true }).fill('ruth')
  await page.getByLabel('Password', { exact: true }).fill(ruthPassword)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).not.toHaveURL(/\/login/)
  // The pointer is still where Sign in was: move it off the posters.
  await page.mouse.move(2, 300)
  return page
}

test('v0.3.0 pictures', async ({ page, browser, baseURL, context }) => {
  test.setTimeout(600_000)
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
  mkdirSync(out!, { recursive: true })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await login(page)
  const films = await api<{ items: Array<{ id: number; title: string }> }>(
    page,
    '/films?limit=50&sort=title&search=Northlight',
  )
  const series = await api<{ items: Array<{ id: number; title: string }> }>(page, '/series')
  const film = films.items.find((f) => f.title === 'Northlight') ?? films.items[0]!
  const show = series.items.find((s) => s.title === 'Undertow') ?? series.items[0]!
  // The plan's list (docs/design/f25/plan.md, v0.3.0), plus the pages whose
  // names or places changed.
  const routes: Array<[string, string]> = [
    ['home', '/'],
    ['discover', '/discover'],
    ['discover-title', '/discover?title=film-812001'],
    ['films', '/films'],
    ['series', '/series'],
    ['music', '/music'],
    ['film', `/films/${film.id}`],
    ['a-series', `/series/${show.id}`],
    ['coming-up', '/forecast'],
    ['requests', '/requests'],
    ['activity', '/activity'],
    ['indexers', '/indexers'],
    ['settings-general', '/settings/general'],
  ]
  for (const width of [1440, 390]) {
    const height = width < 600 ? 844 : 1000
    await page.setViewportSize({ width, height })
    for (const [name, path] of routes) {
      await open(page, path)
      await page.screenshot({ path: join(out!, `${name}-${width}.png`) })
    }
    // The phone's way to everything else: v0.2.6's drawer, v0.3.0's More sheet.
    if (width < 600) {
      await open(page, '/')
      const more = page.getByRole('button', { name: /^(Open menu|More)/ }).first()
      if (await more.isVisible().catch(() => false)) {
        await more.click()
        await page.getByRole('dialog').first().waitFor()
        await page.waitForTimeout(500)
        await page.screenshot({ path: join(out!, `more-${width}.png`) })
        await page.keyboard.press('Escape')
      }
    }
    // A household member (Ruth): where she lands, and Discover.
    const ruth = await member(browser, baseURL, width, height)
    await ruth.waitForLoadState('networkidle')
    await ruth.waitForTimeout(800)
    await ruth.screenshot({ path: join(out!, `member-landing-${width}.png`) })
    await open(ruth, '/discover')
    await ruth.screenshot({ path: join(out!, `member-discover-${width}.png`) })
    await ruth.context().close()
  }
})

// The pieces only the new shell has, for the design review: the Library
// tab, a title over its row, the preview card, the peek sheet, the
// loading shapes and a hero on one of the bright fixture backdrops.
test('v0.3.0 pictures: the new pieces', async ({ page, context }) => {
  test.setTimeout(300_000)
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
  mkdirSync(out!, { recursive: true })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await login(page)
  await page.setViewportSize({ width: 1440, height: 1000 })
  await open(page, '/discover')
  test.skip((await page.locator('[data-topbar]').count()) === 0, 'the release before has none of these')
  const shot = (name: string) => page.screenshot({ path: join(out!, `${name}.png`) })
  const trending = page.getByRole('list', { name: 'Trending this week' })
  const second = trending.locator('a[data-poster]').nth(1)

  // A pointer at rest on a poster: the lift and the preview card.
  await second.hover()
  await page.locator('[data-preview]').waitFor()
  await page.waitForTimeout(400)
  await shot('preview-card-1440')
  await page.mouse.move(700, 80)

  // A title opened from the row: over the page, with its own address.
  await second.click()
  await page.getByRole('dialog').first().waitFor()
  await page.waitForTimeout(600)
  await shot('title-over-row-1440')
  await page.keyboard.press('Escape')

  // Loading shapes: the rows held back.
  let release: () => void = () => undefined
  const held = new Promise<void>((r) => (release = r))
  const rows = (url: URL) => url.pathname.endsWith('/api/v1/library/rows')
  await page.route(rows, async (route) => {
    await held
    await route.continue()
  })
  await page.goto('/series')
  await page.locator('[data-skeleton="row"]').first().waitFor()
  await shot('skeleton-1440')
  release()
  await expect(page.locator('[data-skeleton="row"]')).toHaveCount(0)
  await page.unrouteAll({ behavior: 'wait' })

  // A hero on bright artwork: every backdrop is Kestrel's near-white one.
  const backdrops = '**/api/v1/images/w1280/**'
  await page.route(backdrops, (route) => {
    const url = new URL(route.request().url())
    url.pathname = '/api/v1/images/w1280/b812003.jpg'
    return route.continue({ url: url.toString() })
  })
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: width < 600 ? 844 : 1000 })
    await open(page, '/discover')
    await shot(`hero-bright-discover-${width}`)
    await open(page, '/films')
    await shot(`hero-bright-films-${width}`)
  }
  await page.unroute(backdrops)

  // On a phone: the Library tab, the peek sheet, a title from the row.
  await page.setViewportSize({ width: 390, height: 844 })
  await open(page, '/library')
  await shot('library-390')
  await open(page, '/discover')
  // A title that isn't in the library: its sheet has the action and Details
  // (one that is in the library and can only be opened has Open alone).
  const poster = page
    .getByRole('list', { name: 'Trending this week' })
    .locator('a[data-poster]')
    .filter({ hasText: 'Not here' })
    .first()
  await poster.click()
  const peek = page.getByRole('dialog').first()
  await peek.waitFor()
  await page.waitForTimeout(500)
  await shot('peek-sheet-390')
  await peek.getByRole('link', { name: /^Details: / }).click()
  await page.waitForURL(/\/discover\/title\//)
  await page.waitForTimeout(600)
  await shot('title-over-row-390')
})
