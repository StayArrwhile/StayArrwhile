import { expect, test, type Locator, type Page } from '@playwright/test'
import { axe, call, ensureUser, login, signInAs, worstContrast } from './helpers'

// v0.3.0 · F25 phase 1 (docs/design/f25/plan.md): Discover and the library as
// rows. The preview card (350 ms rest, focus, Escape), the peek sheet on a
// phone, a title opened over the row with its own address, the motion
// system and its fallbacks, the Rows / Grid / Table views, and text on
// bright artwork.
test.describe.configure({ mode: 'serial' })

const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
test.beforeEach(async ({ context }) => {
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
})

/** A row's rail (the list) by the row's heading. */
function rail(page: Page, name: string | RegExp): Locator {
  return page.getByRole('list', { name })
}

const posters = (list: Locator) => list.locator('a[data-poster]')

test('Discover at 1440 px: a full row of posters without scrolling, badges not buttons', async ({ page }) => {
  await login(page)
  await page.goto('/discover')
  const trending = rail(page, 'Trending this week')
  await expect(posters(trending).first()).toBeVisible()
  // The whole first row (posters and their captions) is on the first screen.
  const row = await trending.boundingBox()
  expect(row!.y + row!.height).toBeLessThanOrEqual(1000)
  expect(await page.evaluate(() => window.scrollY)).toBe(0)
  // The page's own search box is gone: the bar's Search is the one search.
  await expect(page.getByLabel('Search for a film or series')).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'Discover', level: 1 })).toBeAttached()
  // No poster has a button under it; where a title stands is a corner
  // badge, as a symbol and a word.
  await expect(trending.getByRole('button')).toHaveCount(0)
  const count = await posters(trending).count()
  expect(count).toBeGreaterThan(5)
  const badges = await posters(trending).evaluateAll((els) =>
    els.map((a) => (a.querySelector('span.rounded-chip')?.textContent ?? '').trim()),
  )
  for (const b of badges) expect(b, `badge "${b}"`).toMatch(/^[●◐○▲✕✓]\s?[A-Z][A-Za-z0-9 %]+$/)
  // A screen reader hears a poster as one sentence: its title, its badge,
  // its facts (the words on the card, in that order), then its kind.
  expect(await posters(trending).first().getAttribute('aria-label')).toMatch(
    /^.+, [A-Z][A-Za-z0-9 %]+, \d{4}( · ★ \d\.\d)?, (film|series)$/,
  )
  // Studios and networks: type tiles from the library, no logos.
  const studios = rail(page, 'Studios and networks')
  await studios.scrollIntoViewIfNeeded()
  await expect(studios.getByRole('link').first()).toContainText(/\d+ (films?|series) here/)
  await expect(studios.locator('img')).toHaveCount(0)
  await axe(page, '/discover at 1440 px (rows)')
  await studios.getByRole('link').first().click()
  await expect(page).toHaveURL(/\/discover\/(studio|network)\/\d+$/)
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  await expect(posters(page.getByRole('list')).first()).toBeVisible()
  await axe(page, 'a studio page at 1440 px')
})

test('the preview card: 350 ms rest, focus opens it at once, Escape closes it', async ({ page }) => {
  await login(page)
  await page.goto('/discover')
  const trending = rail(page, 'Trending this week')
  const first = posters(trending).first()
  const second = posters(trending).nth(1)
  await expect(first).toBeVisible()
  const preview = page.locator('[data-preview]')

  // Sweeping along the row sets nothing off.
  await first.hover()
  await second.hover()
  await first.hover()
  await page.mouse.move(700, 80)
  await page.waitForTimeout(500)
  await expect(preview).toHaveCount(0)

  // Resting does: not at 150 ms, there by a little after 350 ms.
  await first.hover()
  await page.waitForTimeout(150)
  await expect(preview).toHaveCount(0)
  await expect(preview).toBeVisible({ timeout: 1500 })
  await expect(first).toHaveAttribute('data-lifted', 'true')
  const title = (await first.locator('span.line-clamp-2').first().textContent()) ?? ''
  await expect(preview).toContainText(title)
  // It has the facts, the one action when there is one (Add, Ask, Play),
  // and Details. There is no "Open" since v0.3.2: Details is that door.
  await expect(preview.getByRole('link', { name: /^Details: / })).toHaveCount(1)
  await expect(preview.getByRole('link', { name: /^Open / })).toHaveCount(0)
  // It opens under the poster, never over the way to the next card.
  const a = await first.boundingBox()
  const b = await second.boundingBox()
  const p = await preview.boundingBox()
  const overNext = p!.y < b!.y + b!.height && p!.y + p!.height > b!.y && p!.x + p!.width > b!.x
  expect(overNext && p!.y < a!.y + a!.height * 0.5, 'the preview covers the next poster').toBe(false)
  await axe(page, '/discover with a preview card open')
  // Leaving closes it at once.
  await page.mouse.move(700, 80)
  await expect(preview).toHaveCount(0)

  // Keyboard: focus opens it straight away; the arrows move along the rail.
  await page.keyboard.press('Tab') // the skip link
  let guard = 0
  while (!(await first.evaluate((el) => el === document.activeElement)) && guard++ < 40) {
    await page.keyboard.press('Tab')
  }
  await expect(first).toBeFocused()
  await expect(preview).toBeVisible()
  await expect(preview).toContainText(title)
  await page.keyboard.press('Escape')
  await expect(preview).toHaveCount(0)
  await expect(first).toBeFocused()
  await page.keyboard.press('ArrowRight')
  await expect(second).toBeFocused()
  await expect(preview).toBeVisible()
  // Down goes into the card; Escape comes back to the poster.
  await page.keyboard.press('ArrowDown')
  await expect(preview.locator(':focus')).toHaveCount(1)
  await page.keyboard.press('Escape')
  await expect(second).toBeFocused()
  await expect(preview).toHaveCount(0)
  // Home and End; Tab leaves the rail in one press.
  const shown = await posters(trending).count()
  await page.keyboard.press('End')
  await expect(posters(trending).nth(shown - 1)).toBeFocused()
  await page.keyboard.press('Home')
  await expect(first).toBeFocused()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Tab')
  expect(await trending.evaluate((el) => el.contains(document.activeElement))).toBe(false)
  // The rail is one tab stop.
  expect(await posters(trending).evaluateAll((els) => els.filter((e) => e.tabIndex === 0).length)).toBe(1)
})

test('a title opens over the row with its own address; Back returns to the same place', async ({ page }) => {
  await login(page)
  await page.goto('/discover')
  await page.getByRole('heading', { name: 'Popular films', level: 2 }).scrollIntoViewIfNeeded()
  const popular = rail(page, 'Popular films')
  const poster = posters(popular).nth(2)
  await expect(poster).toBeVisible()
  await poster.scrollIntoViewIfNeeded()
  const name = (await poster.locator('span.line-clamp-2').first().textContent()) ?? ''
  const y = await page.evaluate(() => window.scrollY)
  expect(y).toBeGreaterThan(100)
  await poster.focus()
  await page.keyboard.press('Escape') // its preview, opened by the focus
  await page.keyboard.press('Enter')
  const sheet = page.getByRole('dialog', { name })
  await expect(sheet).toBeVisible()
  await expect(page).toHaveURL(/\/title\/(film|series)\/\d+$/)
  const address = page.url()
  // The row is still there underneath, where it was.
  expect(await page.evaluate(() => window.scrollY)).toBe(y)
  await axe(page, 'a title opened over Discover')

  // Back: the same scroll position, focus on the same poster.
  await page.goBack()
  await expect(sheet).toBeHidden()
  await expect(page).toHaveURL(/\/discover$/)
  expect(await page.evaluate(() => window.scrollY)).toBe(y)
  await expect(poster).toBeFocused()

  // Escape and the close button do the same as Back.
  await page.keyboard.press('Escape')
  await page.keyboard.press('Enter')
  await expect(sheet).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(sheet).toBeHidden()
  await expect(page).toHaveURL(/\/discover$/)
  await expect(poster).toBeFocused()
  expect(await page.evaluate(() => window.scrollY)).toBe(y)

  // The address, opened directly or reloaded, is a full page.
  await page.keyboard.press('Enter')
  await expect(sheet).toBeVisible()
  await page.reload()
  await expect(page).toHaveURL(address)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByRole('heading', { name, level: 1 })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Discover', exact: true }).first()).toBeVisible()
  await axe(page, 'a title as a page')
})

/** Counts the view transitions the page starts, from before any script runs. */
async function countTransitions(page: Page) {
  await page.addInitScript(() => {
    const w = window as unknown as { __vt: number }
    w.__vt = 0
    const doc = document as unknown as { startViewTransition?: (cb: () => unknown) => unknown }
    const real = doc.startViewTransition?.bind(document)
    if (real) {
      doc.startViewTransition = (cb) => {
        w.__vt++
        return real(cb)
      }
    }
  })
}
const transitions = (page: Page) => page.evaluate(() => (window as unknown as { __vt: number }).__vt)

async function openFirstTitle(page: Page) {
  await page.goto('/discover')
  const poster = posters(rail(page, 'Trending this week')).first()
  await expect(poster).toBeVisible()
  await poster.click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await expect(page).toHaveURL(/\/title\/(film|series)\/\d+$/)
}

test('poster to page animates; with reduced motion, Animate off or no View Transitions it cuts', async ({
  page,
  browser,
  baseURL,
}) => {
  test.setTimeout(120_000)
  await login(page)
  // Motion on (the default): opening a title starts a view transition, and
  // the poster carries the name the title's poster takes over.
  await countTransitions(page)
  await openFirstTitle(page)
  expect(await transitions(page)).toBeGreaterThanOrEqual(1)
  await expect
    .poll(() =>
      page.evaluate(
        () =>
          Array.from(document.querySelectorAll('*')).filter(
            (e) => getComputedStyle(e).viewTransitionName === 'poster',
          ).length,
      ),
    )
    .toBe(1)
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toBeHidden()
  // Closing animates back too.
  expect(await transitions(page)).toBeGreaterThanOrEqual(2)

  // Settings · General · Animate off: a cut, and nothing else changes.
  const general = (
    await call<{ settings: Record<string, Record<string, unknown>> }>(page, 'GET', '/settings/general')
  ).settings
  await call(page, 'PUT', '/settings/general', {
    ...general,
    interface: { ...general.interface, animate: false },
  })
  try {
    await page.goto('/discover')
    await expect(page.locator('html')).toHaveAttribute('data-motion', 'off')
    const before = await transitions(page)
    await openFirstTitle(page)
    expect(await transitions(page)).toBe(before)
    // The hero doesn't pan, and skeletons don't shimmer.
    expect(
      await page.evaluate(() =>
        Array.from(document.querySelectorAll('.pan, .skel')).every(
          (e) => getComputedStyle(e).animationName === 'none',
        ),
      ),
    ).toBe(true)
  } finally {
    await call(page, 'PUT', '/settings/general', general)
  }

  // prefers-reduced-motion: a cut, the lift is the ring only, no pan.
  const calm = await browser.newContext({
    baseURL,
    reducedMotion: 'reduce',
    viewport: { width: 1440, height: 1000 },
  })
  const p2 = await calm.newPage()
  await countTransitions(p2)
  await login(p2)
  await openFirstTitle(p2)
  expect(await transitions(p2)).toBe(0)
  await p2.keyboard.press('Escape')
  await expect(p2.getByRole('dialog')).toBeHidden()
  expect(await transitions(p2)).toBe(0)
  expect(
    await p2.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--lift').trim()),
  ).toBe('1')
  expect(
    await p2.evaluate(() =>
      Array.from(document.querySelectorAll('.pan')).every(
        (e) => getComputedStyle(e).animationName === 'none',
      ),
    ),
  ).toBe(true)
  await calm.close()

  // A browser without View Transitions: the same pages, by a cut.
  const old = await browser.newContext({ baseURL, viewport: { width: 1440, height: 1000 } })
  const p3 = await old.newPage()
  await p3.addInitScript(() => {
    // @ts-expect-error the API is taken away on purpose
    delete Document.prototype.startViewTransition
  })
  await login(p3)
  expect(await p3.evaluate(() => 'startViewTransition' in document)).toBe(false)
  await openFirstTitle(p3)
  await p3.keyboard.press('Escape')
  await expect(p3.getByRole('dialog')).toBeHidden()
  await expect(p3).toHaveURL(/\/discover$/)
  await old.close()
})

test('on a phone a tap opens the peek sheet; Details goes on to the title', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  await page.goto('/discover')
  const trending = rail(page, 'Trending this week')
  await expect(posters(trending).first()).toBeVisible()
  // A title that isn't in the library: its sheet has the action and Details.
  const poster = posters(trending).filter({ hasText: 'Not here' }).first()
  await expect(poster).toBeVisible()
  const name = (await poster.locator('span.line-clamp-2').first().textContent()) ?? ''
  // Three and a bit posters show, so there is clearly more to the right.
  const widths = await posters(trending).evaluateAll(
    (els) => els.map((e) => e.getBoundingClientRect()).filter((r) => r.left < window.innerWidth).length,
  )
  expect(widths).toBe(4)
  await poster.click()
  const peek = page.getByRole('dialog', { name })
  await expect(peek).toBeVisible()
  await expect(page).toHaveURL(/\/discover$/) // a peek isn't a page
  await expect(peek.getByRole('link', { name: `Details: ${name}` })).toBeVisible()
  // A sheet from the bottom edge.
  // It rises into place: measure where it comes to rest.
  await expect
    .poll(async () => {
      const b = await peek.boundingBox()
      return b ? Math.round(b.y + b.height) : 0
    })
    .toBe(844)
  const box = await peek.boundingBox()
  expect(box!.width).toBe(390)
  await axe(page, 'the peek sheet at 390 px')
  // No preview card on a phone.
  await expect(page.locator('[data-preview]')).toHaveCount(0)
  // Escape closes it and focus goes back to the poster.
  await page.keyboard.press('Escape')
  await expect(peek).toBeHidden()
  await expect(poster).toBeFocused()
  // Details opens the title (full screen on a phone), at its own address.
  await poster.click()
  await peek.getByRole('link', { name: `Details: ${name}` }).click()
  await expect(page).toHaveURL(/\/title\/(film|series)\/\d+$/)
  await expect(page.getByRole('dialog', { name })).toBeVisible()
  await axe(page, 'a title over Discover at 390 px')
  await page.goBack()
  await expect(page).toHaveURL(/\/discover$/)
  await axe(page, '/discover at 390 px (rows)')
  // A title already in the library: Details, and Play beside it when a
  // media server has it. No "Open" (v0.3.2).
  const here = posters(rail(page, 'Trending this week'))
    .filter({ hasText: /● ?Here/ })
    .first()
  await expect(here).toBeVisible()
  const hereName = (await here.locator('span.line-clamp-2').first().textContent()) ?? ''
  await here.click()
  const herePeek = page.getByRole('dialog', { name: hereName })
  await expect(herePeek.getByRole('link', { name: `Details: ${hereName}` })).toBeVisible()
  await expect(herePeek.getByRole('link', { name: /^Open / })).toHaveCount(0)
  expect(await herePeek.getByRole('link', { name: /^Play / }).count()).toBeLessThanOrEqual(1)
})

test('Films opens in Rows; Grid and Table keep their filters, and only the switch is remembered', async ({
  page,
}) => {
  test.setTimeout(120_000)
  await login(page)
  await page.evaluate(() => {
    for (const k of Object.keys(localStorage))
      if (k.startsWith('stayarr.library.')) localStorage.removeItem(k)
  })
  await page.goto('/films')
  const view = page.getByRole('group', { name: 'View' })
  await expect(view.getByRole('button', { name: 'Rows' })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('heading', { name: 'Films', level: 1 })).toBeVisible()
  // One sentence in place of the stat tiles.
  await expect(page.getByText(/^[\d,]+ films\. /)).toBeVisible()
  await expect(page.locator('[data-tiles]')).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'Just docked', level: 2 })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'At sea and wanted', level: 2 })).toBeVisible()
  const docked = rail(page, 'Just docked')
  expect(await posters(docked).count()).toBeGreaterThan(0)
  expect(await posters(docked).count()).toBeLessThanOrEqual(20)
  await expect(posters(docked).first()).toContainText(/(Docked|Upgraded) /)
  await expect(docked.getByRole('button')).toHaveCount(0)
  // In Rows the toolbar is the switch and Filters; Sort and Title come with the list.
  await expect(page.getByLabel('Sort')).toHaveCount(0)
  await axe(page, '/films at 1440 px (rows)')

  // "See all" on a row lands on a filtered grid, without overwriting Rows.
  await page.getByRole('link', { name: 'See all: At sea and wanted' }).click()
  await expect(page).toHaveURL(/\/films\?state=wanted$/)
  await expect(view.getByRole('button', { name: 'Poster grid' })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('status').filter({ hasText: /Showing \d+ of \d+ · wanted/ })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Remove the filter: Wanted' })).toBeVisible()
  await expect(page.getByLabel('Sort')).toBeVisible()
  await expect(page.getByLabel('Title', { exact: true })).toBeVisible()
  expect(await page.evaluate(() => localStorage.getItem('stayarr.library.films.view'))).toBeNull()
  await axe(page, '/films?state=wanted at 1440 px (grid)')
  // Back returns to the rows.
  await page.goBack()
  await expect(page).toHaveURL(/\/films$/)
  await expect(view.getByRole('button', { name: 'Rows' })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('heading', { name: 'Just docked', level: 2 })).toBeVisible()

  // Filters is a sheet on a computer too. Picking a filter in Rows moves
  // to the grid; focus stays on Filters; Rows is still what is remembered.
  await page.getByRole('button', { name: 'Filters', exact: true }).click()
  const sheet = page.getByRole('dialog', { name: 'Filters' })
  await expect(sheet.getByRole('group', { name: 'Status' })).toBeVisible()
  await expect(sheet.getByLabel('Genre')).toBeVisible()
  await axe(page, 'the Filters sheet at 1440 px')
  await sheet.getByRole('group', { name: 'Status' }).getByRole('button', { name: /^Here/ }).click()
  await sheet.getByRole('button', { name: /^Show \d+ films?$/ }).click()
  await expect(sheet).toBeHidden()
  await expect(page.getByRole('button', { name: 'Filters, 1 on' })).toBeFocused()
  await expect(view.getByRole('button', { name: 'Poster grid' })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('list', { name: /^Films, / })).toBeVisible()
  expect(await page.evaluate(() => localStorage.getItem('stayarr.library.films.view'))).toBeNull()
  // Taking the filter off its chip goes back to Rows.
  await page.getByRole('button', { name: 'Remove the filter: Here' }).click()
  await expect(view.getByRole('button', { name: 'Rows' })).toHaveAttribute('aria-pressed', 'true')

  // The switch is what is remembered, across a reload.
  await view.getByRole('button', { name: 'Dense table' }).click()
  await expect(page.getByRole('table', { name: 'Films' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('table', { name: 'Films' })).toBeVisible()
  await view.getByRole('button', { name: 'Rows' }).click()
  await expect(page.getByRole('heading', { name: 'Just docked', level: 2 })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Just docked', level: 2 })).toBeVisible()
  expect(await page.evaluate(() => localStorage.getItem('stayarr.library.films.view'))).toBe('rows')

  // A genre row's "See all" is the list filtered by that genre: the list
  // used last (the table, above), with the genre as a chip. Rows stays
  // what is remembered.
  const genre = page.getByRole('link', { name: /^See all: / }).last()
  await genre.scrollIntoViewIfNeeded()
  await genre.click()
  await expect(page).toHaveURL(/\/films\?genre=/)
  await expect(page.getByRole('table', { name: 'Films' })).toBeVisible()
  await expect(page.getByRole('button', { name: /^Remove the filter: / })).toHaveCount(1)
  expect(await page.evaluate(() => localStorage.getItem('stayarr.library.films.view'))).toBe('rows')
})

test('Series and Music open in Rows too; skeletons hold the place while rows load', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  await page.evaluate(() => {
    for (const k of Object.keys(localStorage))
      if (k.startsWith('stayarr.library.')) localStorage.removeItem(k)
  })
  // Hold the rows back to see the skeletons, then let them through.
  let release: () => void = () => undefined
  const held = new Promise<void>((r) => (release = r))
  const seriesRows = (url: URL) =>
    url.pathname.endsWith('/api/v1/library/rows') && url.searchParams.get('kind') === 'series'
  await page.route(seriesRows, async (route) => {
    await held
    await route.continue()
  })
  await page.goto('/series')
  await expect(page.locator('[data-skeleton="row"]').first()).toBeVisible()
  await expect(page.getByRole('status').filter({ hasText: 'Loading the library' })).toBeAttached()
  release()
  await expect(page.locator('[data-skeleton="row"]')).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'Series', level: 1 })).toBeVisible()
  await expect(page.getByText(/^[\d,]+ series, [\d,]+ episodes\. /)).toBeVisible()
  await expect(page.locator('[data-tiles]')).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'Just docked', level: 2 })).toBeVisible()
  // Next episodes: wide stills, one card a series, with the day and the episode.
  const next = rail(page, 'Next episodes')
  if ((await next.count()) > 0) {
    const stills = next.locator('a[data-poster="still"]')
    expect(await stills.count()).toBeGreaterThan(0)
    const names = await stills.evaluateAll((els) =>
      els.map((e) => e.querySelector('span.line-clamp-2')?.textContent ?? ''),
    )
    expect(new Set(names).size).toBe(names.length)
    await expect(stills.first()).toContainText(/S\d+E\d+/)
  }
  await axe(page, '/series at 1440 px (rows)')
  const view = page.getByRole('group', { name: 'View' })
  await view.getByRole('button', { name: 'Poster grid' }).click()
  await expect(page.getByRole('status').filter({ hasText: /^Showing \d+ of \d+/ })).toBeVisible()
  await expect(page.getByLabel('Sort')).toBeVisible()
  await axe(page, '/series at 1440 px (grid)')
  await view.getByRole('button', { name: 'Rows' }).click()

  await page.goto('/music')
  await expect(page.getByRole('heading', { name: 'Music', level: 1 })).toBeVisible()
  await expect(page.getByText(/^[\d,]+ artists?, [\d,]+ albums?\. /)).toBeVisible()
  await expect(
    page.getByRole('group', { name: 'View' }).getByRole('button', { name: 'Rows' }),
  ).toHaveAttribute('aria-pressed', 'true')
  // Square covers.
  await expect(page.locator('a[data-poster="square"]').first()).toBeVisible()
  await axe(page, '/music at 1440 px (rows)')
  await page.getByRole('group', { name: 'View' }).getByRole('button', { name: 'Cover grid' }).click()
  await expect(page.getByRole('list', { name: /^Artists/ })).toBeVisible()
  await axe(page, '/music at 1440 px (grid)')
  await page.getByRole('group', { name: 'View' }).getByRole('button', { name: 'Rows' }).click()

  // The same three pages on a phone.
  await page.setViewportSize({ width: 390, height: 844 })
  for (const path of ['/films', '/series', '/music']) {
    await page.goto(path)
    await expect(page.locator('a[data-poster]').first()).toBeVisible()
    await axe(page, `${path} at 390 px (rows)`)
  }
})

// A 1 × 1 white PNG: the worst artwork there is for light text.
const WHITE = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4//8/AAX+Av4N70a4AAAAAElFTkSuQmCC',
  'base64',
)

test('text on artwork holds 4.5:1 on white backdrops: the hero, its chips and the top bar', async ({
  page,
}) => {
  test.setTimeout(120_000)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  // Every backdrop becomes pure white for this test.
  await page.route('**/api/v1/images/w1280/**', (route) =>
    route.fulfill({ contentType: 'image/png', body: WHITE }),
  )
  await login(page)
  for (const [width, height] of [
    [1440, 1000],
    [1000, 800],
    [390, 844],
  ] as const) {
    await page.setViewportSize({ width, height })
    for (const path of ['/discover', '/films']) {
      await page.goto(path)
      const words = page.locator('[data-hero-words]').first()
      if (path === '/films' && width < 640) {
        // A phone's Library pages have no banner: the kinds, the sentence
        // and the rows come first, under a solid bar.
        await expect(page.getByRole('navigation', { name: 'Library' })).toBeVisible()
        await expect(page.locator('a[data-poster]').first()).toBeVisible()
        await expect(words).toHaveCount(0)
        await expect(page.locator('[data-topbar]')).toHaveAttribute('data-topbar', 'solid')
        continue
      }
      await expect(words).toBeVisible()
      await expect(words.locator('h2')).toBeVisible()
      await page.waitForFunction(() =>
        Array.from(document.querySelectorAll<HTMLImageElement>('.pan-hold img')).some(
          (i) => i.complete && i.naturalWidth > 0,
        ),
      )
      // The words stand clear of the top bar, and the title never breaks a
      // word: a long one-word title is sized to fit its column.
      const bar = (await page.locator('[data-topbar]').boundingBox())!
      const top = (await words.boundingBox())!.y
      expect(top, `${path} ${width}: the hero's words start under the bar`).toBeGreaterThanOrEqual(
        bar.y + bar.height,
      )
      const broken = await words.locator('h2').evaluate((h) => {
        const text = h.firstChild
        if (!text || text.nodeType !== Node.TEXT_NODE) return false
        const word = /\S+/.exec(text.textContent ?? '')
        if (!word) return false
        const range = document.createRange()
        range.setStart(text, word.index)
        range.setEnd(text, word.index + word[0].length)
        // One word on one line is one box.
        return range.getClientRects().length > 1
      })
      expect(broken, `${path} ${width}: the title's first word is on one line`).toBe(false)
      // The title is display type (3:1); everything else is body text (4.5:1).
      expect(
        await worstContrast(page, words.locator('h2')),
        `${path} ${width}: title`,
      ).toBeGreaterThanOrEqual(3)
      const small = words.locator('p, span.rounded-chip, a, button')
      const n = await small.count()
      expect(n).toBeGreaterThan(1)
      for (let i = 0; i < n; i++) {
        const el = small.nth(i)
        if (!(await el.isVisible())) continue
        const label = ((await el.textContent()) ?? '').trim().slice(0, 30)
        expect(await worstContrast(page, el), `${path} ${width}: "${label}"`).toBeGreaterThanOrEqual(4.5)
      }
      // The top bar is clear over the hero: its links stand on the bar's scrim.
      await expect(page.locator('[data-topbar]')).toHaveAttribute('data-topbar', 'clear')
      if (width >= 640) {
        const links = page.getByRole('navigation', { name: 'Main' }).getByRole('link')
        for (let i = 0; i < (await links.count()); i++) {
          expect(
            await worstContrast(page, links.nth(i)),
            `${path} ${width}: bar link ${i}`,
          ).toBeGreaterThanOrEqual(4.5)
        }
      } else {
        expect(
          await worstContrast(page, page.locator('[data-topbar-title]')),
          `${path} ${width}: bar title`,
        ).toBeGreaterThanOrEqual(4.5)
      }
    }
  }
  // After 20 px of scroll the bar turns to glass.
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/discover')
  // Once the rows are in there is a page to scroll.
  await expect(page.locator('a[data-poster]').first()).toBeVisible()
  await page.mouse.move(720, 500)
  await page.mouse.wheel(0, 300)
  await expect(page.locator('[data-topbar]')).toHaveAttribute('data-topbar', 'glass')
  // And on a page without a hero it is solid.
  await page.goto('/activity')
  await expect(page.locator('[data-topbar]')).toHaveAttribute('data-topbar', 'solid')
})

test('the fixture has two bright backdrops, and the hero holds on one', async ({ page }) => {
  await login(page)
  // Kestrel's and Fathom's backdrops are nearly white (internal/testfakes/images.go).
  for (const id of [812003, 812008]) {
    const res = await page.request.get(`/api/v1/images/w1280/b${id}.jpg`)
    expect(res.ok()).toBe(true)
  }
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/title/film/812003')
  await expect(page.getByRole('heading', { name: 'Kestrel', level: 1 })).toBeVisible()
})

test("a kids account's rows and Home show only titles within the limit", async ({
  page,
  browser,
  baseURL,
}) => {
  await login(page)
  const tess = await ensureUser(page, 'Tess', 'kids')
  await call(page, 'PATCH', `/users/${tess.id}`, {
    pages: ['discover', 'requests', 'overview', 'films', 'series'],
    landingPage: 'overview',
    maxCertification: 'PG',
  })
  const k = await signInAs(browser, baseURL, tess)
  await expect(k).toHaveURL(/\/$/)
  const allowed = new Set(['', 'U', 'PG', 'G', 'TV-Y', 'TV-Y7', 'TV-G', 'TV-PG'])
  const certOf = async (kind: string, id: number) => {
    const res = await page.request.get(`/api/v1/${kind === 'series' ? 'series' : 'films'}/${id}`)
    return ((await res.json()) as { certification?: string }).certification ?? ''
  }
  const home = (await (await k.request.get('/api/v1/home')).json()) as {
    hero?: { kind: string; id: number; title: string }
    ready: Array<{ kind: string; id: number; title: string }>
    recent: Array<{ kind: string; id: number; title: string }>
  }
  for (const c of [...home.ready, ...home.recent, ...(home.hero ? [home.hero] : [])]) {
    expect(allowed.has((await certOf(c.kind, c.id)).toUpperCase()), `Home shows Tess ${c.title}`).toBe(true)
  }
  for (const kind of ['film', 'series']) {
    const rows = (await (await k.request.get(`/api/v1/library/rows?kind=${kind}`)).json()) as {
      rows: Array<{ items: Array<{ kind: string; id: number; title: string }> }>
    }
    for (const r of rows.rows) {
      for (const c of r.items) {
        expect(
          allowed.has((await certOf(c.kind, c.id)).toUpperCase()),
          `${kind} rows show Tess ${c.title}`,
        ).toBe(true)
      }
    }
  }
  await k.goto('/')
  await expect(k.getByRole('heading', { name: 'Home', level: 1 })).toBeAttached()
  await axe(k, "a kids account's Home")
  await k.context().close()
})
