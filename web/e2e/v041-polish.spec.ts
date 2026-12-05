import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { axe, bridgeNav, call, login, openPalette, openTitle, password, searchButton } from './helpers'
import { layoutProblems } from './layout'

// v0.4.1's design passes and UI fixes (field notes items 76, 84, 92, 94,
// 96, 98, 99, 100, 101 and 103). Needs only the foundation (phase1–4): the
// fixture Sonarr's Undertow, its season 1 all here, and the setup's owner.
//
// With E2E_SHOTS_V041=<folder>, the pictures for the owner's look at 98,
// 100, 101 and 103 are taken too, at 1440 px and on a 390 px phone.
const shots = process.env.E2E_SHOTS_V041

async function shoot(page: Page, name: string, full = false) {
  if (!shots) return
  mkdirSync(shots, { recursive: true })
  await page
    .waitForFunction(() => Array.from(document.images).every((i) => i.complete), undefined, {
      timeout: 10_000,
    })
    .catch(() => {})
  await page.waitForTimeout(300)
  await page.screenshot({ path: join(shots, `${name}.png`), fullPage: full })
}

async function fits(page: Page, label: string) {
  const r = await layoutProblems(page)
  expect(r.overflow, `${label}: nothing wider than the screen`).toEqual([])
  expect(r.small, `${label}: targets`).toEqual([])
}

test('76: the search lists places without build-phase numbers', async ({ page }) => {
  await login(page)
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: width === 390 ? 844 : 900 })
    await page.goto('/')
    if (width === 390) await searchButton(page).click()
    else await openPalette(page)
    const palette = page.getByRole('dialog', { name: 'Search, add or run a command' })
    await expect(palette.getByRole('option', { name: /Series/ }).first()).toBeVisible()
    await expect(palette).not.toContainText(/phase \d/i)
    await page.keyboard.press('Escape')
  }
})

test('94: On this page and the skip link stay on the page', async ({ page }) => {
  await login(page)
  await page.setViewportSize({ width: 1440, height: 900 })
  for (const path of [
    '/settings/connections',
    '/settings/media',
    '/settings/general',
    '/settings/notifications',
  ]) {
    await page.goto(path)
    const nav = page.getByRole('navigation', { name: 'On this page' })
    const links = nav.getByRole('link')
    await expect(links.first()).toBeVisible()
    const n = await links.count()
    for (let i = 0; i < n; i++) {
      const link = links.nth(i)
      const href = (await link.getAttribute('href'))!
      expect(href.startsWith(`${path}#`), `${path}: ${href} keeps the page`).toBe(true)
      await link.click()
      await expect(page).toHaveURL(new RegExp(`${path}#${href.split('#')[1]}$`))
      await expect(page.locator(`#${href.split('#')[1]}`)).toBeInViewport()
    }
  }
  // Skip to content: the first Tab stop, and it lands on the page's main.
  // goto returns at the load event, but the shell (and the link) is drawn
  // only once the app has heard who is signed in: tens of milliseconds
  // later, more on a busy machine. A Tab before then finds nothing to focus,
  // and the browser takes focus out of the page altogether, so wait for it.
  await page.goto('/settings/general')
  const skip = page.getByRole('link', { name: 'Skip to content' })
  await expect(skip).toBeAttached()
  await page.keyboard.press('Tab')
  await expect(skip).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/settings\/general#main$/)
  await expect(page.locator('main#main')).toBeFocused()
})

test('99 and 84: one media server fills its row; Files and naming fits at 1360–1600 px', async ({ page }) => {
  await login(page)
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/settings/connections')
  const grid = page.locator('#media-servers [data-divided-grid]').first()
  if (await grid.count()) {
    const cells = grid.locator(':scope > *')
    const gridBox = (await grid.boundingBox())!
    const last = (await cells.last().boundingBox())!
    // The last (or only) card reaches the right edge: no empty cell beside it.
    expect(Math.abs(last.x + last.width - (gridBox.x + gridBox.width))).toBeLessThan(3)
  }
  for (const width of [1360, 1480, 1600]) {
    await page.setViewportSize({ width, height: 900 })
    await page.goto('/settings/media')
    const card = page.locator('[data-root-cards] > li').first()
    await expect(card).toBeVisible()
    expect((await card.boundingBox())!.width, `a root folder card at ${width} px`).toBeGreaterThanOrEqual(280)
    // A path wraps at "/", never one letter a line.
    const path = page.locator('[data-root-path]').first()
    const lines = await path.evaluate((e) =>
      Math.round(e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight)),
    )
    // Never one letter a line: a line holds at least a whole folder name.
    const segments = (await path.getAttribute('title'))!.split('/').filter(Boolean).length
    expect(lines, `the path's lines at ${width} px`).toBeLessThanOrEqual(Math.max(2, segments))
    expect((await path.boundingBox())!.width, `the path's width at ${width} px`).toBeGreaterThanOrEqual(150)
    // Every switch shows its whole word.
    for (const sw of await page.getByRole('switch').all()) {
      if (!(await sw.isVisible())) continue
      expect(await sw.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), `a switch at ${width} px`).toBe(
        true,
      )
    }
  }
})

test('100: System’s health rows line up, and a fine row has no button', async ({ page }) => {
  await login(page)
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/system')
  const list = page.locator('[data-health-list]')
  const rows = list.locator('[data-health-row]')
  await expect(rows.nth(2)).toBeVisible({ timeout: 20_000 })
  const xs = await rows
    .locator('[data-health-title]')
    .evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().left)))
  expect(new Set(xs).size, `every name starts at the same x (${xs.join(', ')})`).toBe(1)
  expect((await list.boundingBox())!.width).toBeLessThanOrEqual(900)
  for (const row of await rows.all()) {
    const status = (await row.locator('[data-health-status]').innerText()).trim()
    if (status.startsWith('●')) await expect(row.getByRole('button')).toHaveCount(0)
    if (status.startsWith('○')) {
      // ○ is idle: grey, never OK green.
      const colour = await row
        .locator('[data-health-status] > span')
        .first()
        .evaluate((e) => getComputedStyle(e).color)
      const ok = await page.evaluate(() =>
        getComputedStyle(document.documentElement).getPropertyValue('--ok').trim(),
      )
      expect(colour).not.toBe(ok)
    }
  }
  await axe(page, '/system health rows')
  await shoot(page, '100-system-health-1440')
  await page.setViewportSize({ width: 390, height: 844 })
  const first = rows.first()
  const s = (await first.locator('[data-health-status]').boundingBox())!
  const t = (await first.locator('[data-health-title]').boundingBox())!
  expect(t.y, 'on a phone the status sits above the name').toBeGreaterThanOrEqual(s.y + s.height - 1)
  await fits(page, '/system at 390 px')
  await shoot(page, '100-system-health-390')
})

test('101: quiet hours on the noon-to-noon strip, picked in half hours', async ({ page }) => {
  await login(page)
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/settings/notifications#quiet-hours')
  const group = page.locator('#quiet-hours')
  await expect(group.getByText('The exceptions below are sent at once.', { exact: false })).toBeVisible()
  await expect(group).not.toContainText(/break(s)? through/i)
  await expect(group.getByRole('heading', { name: 'Still send at once' })).toBeVisible()
  const quiet = group.getByRole('switch', { name: 'Quiet hours', exact: true })
  if ((await quiet.getAttribute('aria-checked')) !== 'true') await quiet.click()
  const from = group.getByLabel('From', { exact: true })
  const to = group.getByLabel('To', { exact: true })
  // Keyboard: the dropdowns are native selects.
  await from.focus()
  await expect(from).toBeFocused()
  await from.selectOption({ label: '23:00' })
  await to.selectOption({ label: '07:00' })
  const strip = group.locator('[data-quiet-strip]')
  await expect(strip.locator('[data-quiet-band]')).toHaveCount(1)
  // Across midnight: one band in the middle of the strip.
  const sb = (await strip.locator('[role=img]').boundingBox())!
  const bb = (await strip.locator('[data-quiet-band]').boundingBox())!
  expect(Math.abs(bb.x - (sb.x + (sb.width * 11) / 24))).toBeLessThan(4)
  await from.blur()
  await shoot(page, '101-quiet-hours-1440')
  // A band that doesn't cross midnight, in its place on the same strip.
  await from.selectOption({ label: '13:00' })
  await to.selectOption({ label: '17:30' })
  const day = (await strip.locator('[data-quiet-band]').boundingBox())!
  expect(Math.abs(day.x - (sb.x + sb.width / 24))).toBeLessThan(4)
  await expect(group.getByText('Waits until 17:30').first()).toBeVisible()
  // Start equal to end is off.
  await to.selectOption({ label: '13:00' })
  await expect(strip.locator('[data-quiet-band]')).toHaveCount(0)
  await expect(group.locator('[data-quiet-status]')).toContainText('start and end at the same time')
  await axe(page, '/settings/notifications quiet hours')
  await from.selectOption({ label: '23:00' })
  await to.selectOption({ label: '07:00' })
  await page.setViewportSize({ width: 390, height: 844 })
  await group.scrollIntoViewIfNeeded()
  await fits(page, 'quiet hours at 390 px')
  await shoot(page, '101-quiet-hours-390')
  // Nothing is saved: the page is left with its draft.
})

test('103: the episode list says the season once, and no title wraps past two lines', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  const lines = async () =>
    page
      .locator('[data-episode-title]')
      .evaluateAll((els) =>
        els.map((e) =>
          Math.round(e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight)),
        ),
      )
  const season1 = async () => {
    const picker = page.getByRole('tablist', { name: 'Season' })
    await picker.getByRole('tab', { name: /^Season 1\b/ }).click()
    await expect(page.locator('[data-episode]').first()).toBeVisible()
  }
  // The title's own page at four widths and a phone.
  // The fixture Sonarr's Undertow, by the address its library page goes on to.
  await openTitle(page, 'series', 'Undertow')
  const undertow = new URL(page.url()).pathname
  const tmdb = undertow.split('/').pop()
  for (const width of [768, 990, 1280, 1600, 390]) {
    await page.setViewportSize({ width, height: 1000 })
    await page.goto(undertow)
    await season1()
    const facts = page.locator('[data-season-facts]')
    await expect(facts).toContainText(/All \d+ episodes:|The \d+ episodes here:|Most episodes here:/)
    // Rows carry no chips of facts any more: only what differs.
    for (const n of await lines()) expect(n, `a title's lines at ${width} px`).toBeLessThanOrEqual(2)
    // Every row has a picture: the still, the backdrop or a numbered tile.
    await expect(page.locator('[data-episode] [data-episode-picture]').first()).toBeVisible()
    if (width === 390) await fits(page, 'the episode list at 390 px')
    if (width === 1600) await shoot(page, '103-episodes-page-1600', true)
    if (width === 390) {
      await page.locator('[data-season-facts]').scrollIntoViewIfNeeded()
      await page.evaluate(() => window.scrollBy(0, -80))
      await shoot(page, '103-episodes-page-390')
    }
  }
  // In the pop-up over Series, about 990 px wide (where the owner saw it).
  await page.setViewportSize({ width: 1280, height: 1000 })
  await page.goto(`/series?sheet=series-${tmdb}`)
  const sheet = page.getByRole('dialog')
  await expect(sheet).toBeVisible()
  await season1()
  for (const n of await lines()) expect(n, 'a title’s lines in the pop-up').toBeLessThanOrEqual(2)
  const languages = page.getByRole('button', { name: 'Show the languages' })
  if (await languages.count()) {
    await languages.click()
    await expect(page.getByRole('button', { name: 'Hide the languages' })).toBeVisible()
  }
  await axe(page, 'the episode list in the pop-up')
  await shoot(page, '103-episodes-popup-1280')
  // A series added from TMDB (phase4's), with its stills and summaries.
  // Closing the pop-up changes the address: let it settle before going on.
  await page.keyboard.press('Escape')
  await expect(sheet).toBeHidden()
  await page.waitForLoadState('networkidle')
  await openTitle(page, 'series', 'Kite Runner Hana')
  await page
    .getByRole('tablist', { name: 'Season' })
    .getByRole('tab', { name: /^Season 2\b/ })
    .click()
  await expect(page.locator('[data-episode] [data-episode-picture="still"]').first()).toBeVisible()
  for (const n of await lines()) expect(n, 'a title’s lines with stills').toBeLessThanOrEqual(2)
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 })
    await page.locator('[data-episode]').first().scrollIntoViewIfNeeded()
    await page.evaluate(() => window.scrollBy(0, -160))
    await shoot(page, `103-episodes-stills-${width}`)
  }
})

test('98: sign-in is the calm centre, with its states and only the connected servers', async ({
  browser,
  baseURL,
}) => {
  const ctx = await browser.newContext({ baseURL })
  const page = await ctx.newPage()
  try {
    for (const [w, h] of [
      [1440, 900],
      [390, 844],
      [844, 390],
    ] as const) {
      await page.setViewportSize({ width: w, height: h })
      await page.goto('/login')
      await expect(page.getByRole('heading', { name: 'Sign in', level: 1 })).toBeAttached()
      await expect(page.getByText('Welcome back')).toHaveCount(0)
      await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeVisible()
      await expect(page.getByText('Forgot your password? Ask the owner to reset it.')).toBeVisible()
      const line = await page.locator('[data-signin-household]').innerText()
      for (const server of ['Plex', 'Jellyfin'] as const) {
        const button = page.getByRole('button', { name: `Continue with ${server}` })
        if ((await button.count()) === 0)
          expect(line, `the line names ${server} only when it is connected`).not.toContain(server)
      }
      await fits(page, `/login at ${w}×${h}`)
      if (w !== 844) await shoot(page, `98-signin-${w}`)
    }
    await axe(page, '/login (calm centre)')
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto('/login?reason=out')
    await expect(page.locator('[data-signin-reason="out"]')).toHaveText(/You’re signed out\./)
    await shoot(page, '98-signed-out-1440')
    await page.goto('/login?reason=expired')
    await expect(page.locator('[data-signin-reason="expired"]')).toContainText('Your session ended')
    await shoot(page, '98-session-ended-1440')
    await page.setViewportSize({ width: 390, height: 844 })
    await shoot(page, '98-session-ended-390')
  } finally {
    await ctx.close()
  }
})

test('98: a session that ends while the app is open goes to sign-in and back', async ({
  browser,
  baseURL,
}) => {
  const ctx = await browser.newContext({ baseURL })
  const page = await ctx.newPage()
  try {
    await login(page)
    await page.goto('/settings/general')
    await expect(page.getByRole('heading', { name: 'General' }).first()).toBeVisible()
    // The session goes (expired, or `stayarrwhile reset-owner` signed the owner out).
    await ctx.clearCookies()
    // The page's next call (a refresh of its own, or this click, whichever
    // comes first) answers 401, and the app goes to sign-in by itself.
    await bridgeNav(page)
      .getByRole('link', { name: /^System/ })
      .click({ timeout: 3000 })
      .catch(() => {})
    await expect(page.locator('[data-signin-reason="expired"]')).toContainText('Your session ended')
    const next = new URL(page.url()).searchParams.get('next')
    expect(next, 'it comes back to where it was').toMatch(/^\/(settings\/general|system)/)
    // Signing in again goes back there.
    await page.getByLabel('Username').fill('owner')
    await page.getByLabel('Password').fill(password)
    await page.getByRole('button', { name: 'Sign in', exact: true }).click()
    await expect(page).toHaveURL(new RegExp(`${next!.split('#')[0]}`))
  } finally {
    await ctx.close()
  }
})

test('96: on a phone, a search result to add opens its preview as a second step', async ({ page }) => {
  await login(page)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/')
  await searchButton(page).click()
  const palette = page.getByRole('dialog', { name: 'Search, add or run a command' })
  await palette.getByRole('combobox').fill('Lanternfall')
  const row = palette.getByRole('option', { name: /Lanternfall: Morning/ })
  await expect(row).toBeVisible()
  // No keyboard hints on a phone.
  await expect(palette.getByText('open or preview')).toBeHidden()
  await row.click()
  const preview = palette.locator('[data-palette-preview="step"]')
  await expect(preview).toBeVisible()
  await expect(preview.getByRole('heading', { name: 'Lanternfall: Morning' })).toBeFocused()
  await expect(preview.getByRole('button', { name: /^Add Lanternfall: Morning$/ })).toBeVisible()
  await fits(page, 'the search’s second step at 390 px')
  // Back keeps the results and the typed text.
  await preview.getByRole('button', { name: 'Back to the results' }).click()
  await expect(row).toBeVisible()
  await expect(palette.getByRole('combobox')).toHaveValue('Lanternfall')
  await expect(palette.getByRole('combobox')).toBeFocused()
  // And Add works from there.
  await row.click()
  try {
    await preview.getByRole('button', { name: /^Add Lanternfall: Morning$/ }).click()
    await expect(page).toHaveURL(/\/title\/film\/812023/)
    const films = await call<{ items: Array<{ id: number; tmdbId: number }> }>(
      page,
      'GET',
      '/films?search=Lanternfall&limit=50',
    )
    expect(
      films.items.some((f) => f.tmdbId === 812023),
      'it is in Films',
    ).toBe(true)
  } finally {
    const films = await call<{ items: Array<{ id: number; tmdbId: number }> }>(
      page,
      'GET',
      '/films?search=Lanternfall&limit=50',
    )
    for (const f of films.items.filter((x) => x.tmdbId === 812023)) {
      await call(page, 'DELETE', `/films/${f.id}?deleteFiles=false`)
    }
  }
})

test('92: the Harbour board’s note says “in the last day”', async ({ page }) => {
  await login(page)
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/')
  const board = page.getByRole('list', { name: 'Harbour board' })
  if (await board.count()) {
    await expect(page.getByText(/docked today/)).toHaveCount(0)
    const note = page.locator('section', { has: page.getByRole('heading', { name: 'Harbour board' }) })
    const text = await note.innerText()
    if (/docked|upgraded/.test(text)) expect(text).toMatch(/in the last day/)
  }
})
