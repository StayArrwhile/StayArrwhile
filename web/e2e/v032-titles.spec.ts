import { expect, test, type Locator, type Page } from '@playwright/test'
import {
  axe,
  call,
  ensureUser,
  login,
  mainNav,
  openPalette,
  openTab,
  openTitle,
  signInAs,
  worstContrast,
} from './helpers'

// v0.3.2 (F25 phase 2): one page per title (field notes F24), "Add with…"
// (item 56), the Collections row and "Read file details". These are the
// checks of docs/design/f25/plan.md's title-pages section. Runs after the phase
// specs, so Northlight has been grabbed and imported, the fixture *arr
// library (Undertow, Glass Harbour…) has moved in and the media servers
// exist.
test.describe.configure({ mode: 'serial' })

// The real plex.tv must never be reached from a test.
const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
test.beforeEach(async ({ context }) => {
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
})

// The fake TMDB's quiet titles (internal/testfakes): nothing else uses them.
const LANTERNFALL = [
  { id: 812021, title: 'Lanternfall' },
  { id: 812022, title: 'Lanternfall: The Long Night' },
  { id: 812023, title: 'Lanternfall: Morning' },
] as const
const LONG_TITLE = { id: 812020, title: 'The Extraordinary Voyage of Gannet Gorse' }
const LONG_SHOW = 91020 // The Long Watch: 15 seasons and specials
const DIRECTOR = { id: 7900001, name: 'Morgan Quill' }

type Film = { id: number; title: string; tmdbId: number; profileId: number; monitored: boolean }

/** The fixture media servers hold no title Discover knows, so Play is
 * answered here (as v026.spec.ts does): it only decides whether Play shows. */
async function everythingPlays(page: Page) {
  await page.route('**/api/v1/play?*', (route) =>
    route.fulfill({
      json: {
        prefer: 'jellyfin',
        links: [
          {
            serverId: 1,
            kind: 'jellyfin',
            server: 'Harbour House',
            url: 'http://127.0.0.1:7719/web/#/details',
          },
        ],
      },
    }),
  )
}

async function filmByTmdb(page: Page, tmdbId: number, title: string): Promise<Film | undefined> {
  const res = await call<{ items: Film[] }>(
    page,
    'GET',
    `/films?limit=50&search=${encodeURIComponent(title)}`,
  )
  return res.items.find((f) => f.tmdbId === tmdbId)
}

async function removeFilm(page: Page, tmdbId: number, title: string) {
  const f = await filmByTmdb(page, tmdbId, title)
  if (f) await call(page, 'DELETE', `/films/${f.id}?deleteFiles=false`)
}

/** Whether any word of a heading is broken across two lines ("UNDERTO / W"). */
function brokenWords(heading: Locator) {
  return heading.evaluate((h) => {
    const out: string[] = []
    const walker = document.createTreeWalker(h, NodeFilter.SHOW_TEXT)
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const text = n.textContent ?? ''
      for (const m of text.matchAll(/S+/g)) {
        const range = document.createRange()
        range.setStart(n, m.index)
        range.setEnd(n, m.index + m[0].length)
        // One word on one line is one box.
        if (range.getClientRects().length > 1) out.push(m[0])
      }
    }
    return out
  })
}

async function fitsScreen(page: Page, what: string) {
  const { sw, vw } = await page.evaluate(() => ({
    sw: document.documentElement.scrollWidth,
    vw: document.documentElement.clientWidth,
  }))
  expect(sw, `${what} is wider than the screen`).toBeLessThanOrEqual(vw)
}

const fill = (el: Locator) => el.evaluate((e) => getComputedStyle(e).backgroundColor)

/** A token's colour as the browser computes it. */
const token = (page: Page, name: string) =>
  page.evaluate((n) => {
    const probe = document.createElement('span')
    probe.style.color = `var(${n})`
    document.body.append(probe)
    const c = getComputedStyle(probe).color
    probe.remove()
    return c
  }, name)

test('a film has one page: one primary action, your copy, the director first, tools as tabs', async ({
  page,
}) => {
  test.setTimeout(120_000)
  await everythingPlays(page)
  await login(page)
  // The address it had before goes on to its own.
  await openTitle(page, 'film', 'Northlight')
  await expect(page).toHaveURL(/\/title\/film\/812001$/)
  await expect(page.getByRole('link', { name: 'Films', exact: true }).first()).toBeVisible()
  // The library has it: the bar marks Films, as the Back chip says.
  await expect(mainNav(page).locator('[aria-current="page"]')).toHaveText('Films')

  // Exactly one filled button, and it is the cream Play.
  const actions = page.locator('[data-title-actions]')
  const play = actions.getByRole('link', { name: /^Play on (Plex|Jellyfin)$/ })
  await expect(play).toHaveCount(1)
  const [cream, accent] = await Promise.all([token(page, '--play'), token(page, '--brass')])
  expect(await fill(play)).toBe(cream)
  const fills = await actions
    .locator('a, button')
    .evaluateAll((els) => els.map((e) => getComputedStyle(e).backgroundColor))
  expect(
    fills.filter((c) => c === cream || c === accent),
    'one filled button in the hero',
  ).toHaveLength(1)
  // The trailer is a link out, never a player.
  const trailer = actions.getByRole('link', { name: /^Trailer/ })
  await expect(trailer).toHaveAttribute('href', /^https:\/\/www\.youtube\.com\/watch\?v=/)
  await expect(trailer).toHaveAttribute('target', '_blank')
  await expect(page.locator('iframe, video')).toHaveCount(0)

  // Your copy, in words: what it is, how big, where it came from and where it is.
  const copy = page.getByRole('region', { name: 'Your copy' })
  const panel = copy.locator('[data-copy-panel]')
  await expect(panel).toContainText('Remux-2160p')
  await expect(panel).toContainText('Cutoff met')
  for (const label of ['Size', 'Release group', 'Imported', 'File', 'Folder']) {
    await expect(panel.locator('dt').filter({ hasText: new RegExp(`^${label}`) })).toBeVisible()
  }
  await expect(panel.locator('dd').filter({ hasText: / · from / })).toBeVisible()
  await expect(panel.getByRole('button', { name: 'Copy the folder' })).toBeVisible()
  // The file name and the folder are the only monospace on the page's first tab.
  const mono = await page.evaluate(() =>
    Array.from(document.querySelectorAll<HTMLElement>('main *'))
      .filter(
        (e) =>
          e.children.length === 0 &&
          (e.textContent ?? '').trim() !== '' &&
          e.getClientRects().length > 0 &&
          /mono/i.test(getComputedStyle(e).fontFamily),
      )
      .map((e) => e.closest('dd')?.previousElementSibling?.textContent ?? `(${e.textContent})`),
  )
  expect(mono.filter((m) => !/^(File|Folder)/.test(m))).toEqual([])

  // Cast and crew: the director first. A face opens the person's page.
  const cast = page.getByRole('region', { name: 'Cast and crew' })
  const first = cast.getByRole('link').first()
  await expect(first).toContainText(DIRECTOR.name)
  await expect(first).toContainText('Director')
  await axe(page, 'a film’s page (owner)')
  await first.click()
  await expect(page).toHaveURL(new RegExp(`/person/${DIRECTOR.id}$`))
  await expect(page.getByRole('heading', { name: DIRECTOR.name, level: 1 })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'In your library', level: 2 })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'More of their work', level: 2 })).toBeVisible()
  // The biography is three lines until More is pressed.
  const more = page.getByRole('button', { name: 'More', exact: true })
  if (await more.count()) {
    await more.click()
    await expect(page.getByRole('button', { name: 'Less', exact: true })).toHaveAttribute(
      'aria-expanded',
      'true',
    )
  }
  await axe(page, 'a person’s page (owner)')
  await page.goBack()
  await expect(page).toHaveURL(/\/title\/film\/812001$/)

  // The owner's tools are tabs with their own addresses; switching between
  // them doesn't pile up in history.
  const tabs = page.getByRole('navigation', { name: 'Northlight: sections' })
  await expect(tabs.getByRole('link')).toHaveText(['Overview', 'Releases', 'Subtitles', 'History'])
  await page.goto('/films')
  await page.goto('/title/film/812001')
  await openTab(page, 'Releases')
  await expect(page).toHaveURL(/\/title\/film\/812001\/releases$/)
  await axe(page, 'a film’s Releases tab')
  await openTab(page, 'History')
  await expect(page).toHaveURL(/\/title\/film\/812001\/history$/)
  await expect(page.getByRole('region', { name: 'History' })).toContainText('Docked')
  await axe(page, 'a film’s History tab')
  await openTab(page, 'Overview')
  await expect(page).toHaveURL(/\/title\/film\/812001$/)
  await page.goBack()
  await expect(page).toHaveURL(/\/films$/)
  // A tab's address, opened directly, is that tab.
  await page.goto('/title/film/812001/history')
  await expect(tabs.getByRole('link', { name: 'History' })).toHaveAttribute('aria-current', 'page')
  // The address before v0.3.0's keeps working too.
  await page.goto('/discover/title/film/812001')
  await expect(page).toHaveURL(/\/title\/film\/812001$/)

  // More: Remove is last, set apart, and asks first.
  await page.getByRole('button', { name: 'More for Northlight', exact: true }).click()
  const items = page.getByRole('menuitem')
  await expect(items.last()).toHaveText(/Remove from library…/)
  await items.last().click()
  const remove = page.getByRole('dialog', { name: /Remove Northlight/ })
  await expect(remove).toBeVisible()
  await axe(page, 'the Remove dialog')
  await remove.getByRole('button', { name: 'Keep it' }).click()
  await expect(remove).toBeHidden()
})

test('a title the library lacks is the same page: Add is the one filled button', async ({ page }) => {
  await login(page)
  await removeFilm(page, LONG_TITLE.id, LONG_TITLE.title)
  await page.goto(`/title/film/${LONG_TITLE.id}`)
  await expect(page.getByRole('heading', { name: LONG_TITLE.title, level: 1 })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Discover', exact: true }).first()).toBeVisible()
  // The library doesn't have it: the Back chip says Discover, and so does the bar.
  await expect(mainNav(page).locator('[aria-current="page"]')).toHaveText('Discover')
  const actions = page.locator('[data-title-actions]')
  const add = actions.getByRole('button', { name: `Add ${LONG_TITLE.title}`, exact: true })
  await expect(add).toBeVisible()
  await expect(
    actions.getByRole('button', { name: `Add ${LONG_TITLE.title} with…`, exact: true }),
  ).toBeVisible()
  expect(await fill(add)).toBe(await token(page, '--brass'))
  await expect(actions.getByRole('link', { name: /^Play / })).toHaveCount(0)
  // No tools for a title that isn't here: no tabs, no More.
  await expect(page.getByRole('navigation', { name: /: sections$/ })).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^More for / })).toHaveCount(0)
  await expect(page.getByRole('region', { name: 'Cast and crew' }).getByRole('link').first()).toContainText(
    DIRECTOR.name,
  )
  await expect(page.getByRole('heading', { name: 'More like this' })).toBeVisible()
  await axe(page, 'a title that isn’t in the library (owner)')

  // A 40-character title fits a phone, and nothing scrolls sideways.
  for (const width of [390, 360]) {
    await page.setViewportSize({ width, height: 844 })
    const h1 = page.getByRole('heading', { name: LONG_TITLE.title, level: 1 })
    await expect(h1).toBeVisible()
    const box = (await h1.boundingBox())!
    expect(box.x, `the title starts on screen at ${width} px`).toBeGreaterThanOrEqual(0)
    expect(box.x + box.width, `the title ends on screen at ${width} px`).toBeLessThanOrEqual(width)
    expect(
      await h1.evaluate((h) => h.scrollWidth <= h.clientWidth + 1),
      `the title isn't cut off at ${width} px`,
    ).toBe(true)
    await fitsScreen(page, `the long title at ${width} px`)
    // The phone's bar and its tabs say Discover too, not Library.
    await expect(page.locator('[data-topbar-title]')).toHaveText('Discover')
    await expect(mainNav(page).locator('[aria-current="page"]')).toContainText('Discover')
    // On a phone the one action is in the bar at the bottom.
    const bar = page.locator('[data-title-bar]')
    await expect(bar.getByRole('button', { name: `Add ${LONG_TITLE.title}`, exact: true })).toBeVisible()
    await expect(actions).toBeHidden()
  }
  await axe(page, 'a title that isn’t in the library at 360 px')
})

test('a title opened over a row: its name is never broken inside a word', async ({ page }) => {
  await login(page)
  // The sheet is narrower than the page and has a poster beside the words:
  // the title's column is at its smallest here. Undertow is one wide word.
  for (const [width, height] of [
    [1440, 1000],
    [1000, 800],
    [900, 800],
    [700, 800],
  ] as const) {
    await page.setViewportSize({ width, height })
    await page.goto('/discover?sheet=series-91001')
    const sheet = page.getByRole('dialog', { name: 'Undertow', exact: true })
    const title = sheet.locator('[data-hero-words]').getByRole('heading', { name: 'Undertow' })
    await expect(title).toBeVisible()
    expect(await brokenWords(title), `the title in a sheet at ${width} px`).toEqual([])
    const box = (await title.boundingBox())!
    const inside = (await sheet.boundingBox())!
    expect(box.x + box.width, `the title stays inside the sheet at ${width} px`).toBeLessThanOrEqual(
      inside.x + inside.width,
    )
  }
  // As a page too, at the widths where v0.3.0 found its hero bugs.
  for (const width of [1440, 1000, 900, 640, 390, 360]) {
    await page.setViewportSize({ width, height: 844 })
    for (const path of ['/title/series/91001', '/title/series/91020', '/title/film/812001']) {
      await page.goto(path)
      const title = page.locator('[data-hero-words]').getByRole('heading', { level: 1 })
      await expect(title).toBeVisible()
      if ((await title.locator('img').count()) > 0) continue
      expect(await brokenWords(title), `${path} at ${width} px`).toEqual([])
    }
  }
})

test('the hero holds its words on the bright fixture backdrops', async ({ page }) => {
  test.setTimeout(120_000)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await login(page)
  // Kestrel's and Fathom's backdrops are nearly white (internal/testfakes/images.go).
  for (const [width, height] of [
    [1440, 1000],
    [1000, 800],
    [390, 844],
  ] as const) {
    await page.setViewportSize({ width, height })
    for (const id of [812003, 812008]) {
      await page.goto(`/title/film/${id}`)
      const words = page.locator('[data-hero-words]').first()
      await expect(words.getByRole('heading', { level: 1 })).toBeVisible()
      await page.waitForFunction(() =>
        Array.from(document.querySelectorAll<HTMLImageElement>('.pan-hold img')).some(
          (i) => i.complete && i.naturalWidth > 0,
        ),
      )
      const what = `title ${id} at ${width} px`
      // The title is display type (3:1); the rest is body text (4.5:1).
      const h1 = words.getByRole('heading', { level: 1 })
      if ((await h1.locator('img').count()) === 0) {
        expect(await worstContrast(page, h1), `${what}: the title`).toBeGreaterThanOrEqual(3)
      }
      const small = words.locator('p, span.rounded-chip, a, button')
      const n = await small.count()
      expect(n).toBeGreaterThan(1)
      for (let i = 0; i < n; i++) {
        const el = small.nth(i)
        if (!(await el.isVisible())) continue
        const label = ((await el.textContent()) ?? '').trim().slice(0, 30)
        expect(await worstContrast(page, el), `${what}: "${label}"`).toBeGreaterThanOrEqual(4.5)
      }
    }
  }
})

test('a series opens on its newest season with episodes; the picker works by arrows, keys and a menu', async ({
  page,
}) => {
  test.setTimeout(180_000)
  await login(page)
  type Row = { id: number; title: string }
  const list = await call<{ items: Row[] }>(page, 'GET', '/series')
  let long = list.items.find((s) => s.title === 'The Long Watch')
  if (!long) {
    // Not followed and not searched for: it is only here to be looked at.
    long = await call<Row>(page, 'POST', '/series', {
      tmdbId: LONG_SHOW,
      monitored: false,
      monitor: 'none',
      search: false,
    })
  }
  try {
    await page.goto(`/series/${long.id}`)
    await expect(page).toHaveURL(new RegExp(`/title/series/${LONG_SHOW}$`))
    await expect(page.getByRole('heading', { name: 'The Long Watch', level: 1 })).toBeVisible()
    // It is listed in the library and not followed: the one action is
    // Follow (you can't add what is already there), with the same dialog.
    const hero = page.locator('[data-title-actions]')
    await expect(hero.getByRole('button', { name: 'Follow The Long Watch', exact: true })).toBeVisible()
    await expect(hero.getByRole('button', { name: /^Add / })).toHaveCount(0)
    await hero.getByRole('button', { name: 'Follow The Long Watch with…', exact: true }).click()
    const followDlg = page.getByRole('dialog', { name: 'Follow The Long Watch', exact: true })
    await expect(followDlg.getByRole('button', { name: 'Follow', exact: true })).toBeVisible()
    await expect(followDlg.getByRole('status')).toContainText(/episodes will be followed/)
    await followDlg.getByRole('button', { name: 'Cancel' }).click()
    await expect(followDlg).toBeHidden()
    const picker = page.getByRole('tablist', { name: 'Season' })
    const tabs = picker.getByRole('tab')
    await expect(tabs).toHaveCount(16)
    // In season order with Specials last; the newest season with episodes is chosen.
    await expect(tabs.first()).toContainText('Season 1')
    await expect(tabs.nth(14)).toContainText('Season 15')
    await expect(tabs.last()).toContainText('Specials')
    const chosen = picker.getByRole('tab', { selected: true })
    await expect(chosen).toHaveCount(1)
    await expect(chosen).toContainText(/^Season \d+/)
    const panel = page.getByRole('tabpanel')
    const opened = ((await chosen.textContent()) ?? '').match(/^Season \d+/)![0]
    await expect(panel.getByRole('heading', { name: opened, level: 2 })).toBeVisible()
    await expect(panel.locator('[data-episode]').first()).toBeVisible()
    // No coverage dial and no colour strip.
    await expect(page.getByRole('meter')).toHaveCount(0)
    await expect(page.locator('[data-tiles]')).toHaveCount(0)

    // The arrows step; the ends stop.
    const selected = async () =>
      ((await chosen.textContent()) ?? '').replace(/^(Season \d+|Specials).*$/, '$1')
    await tabs.first().click()
    await expect(page.getByRole('button', { name: 'Previous season' })).toBeDisabled()
    await page.getByRole('button', { name: 'Next season' }).click()
    expect(await selected()).toBe('Season 2')
    await expect(panel.getByRole('heading', { name: 'Season 2', level: 2 })).toBeVisible()
    await page.getByRole('button', { name: 'Previous season' }).click()
    expect(await selected()).toBe('Season 1')

    // The keyboard: one tab stop; Left and Right move and choose; Home and End jump.
    expect(await tabs.evaluateAll((els) => els.filter((e) => (e as HTMLElement).tabIndex === 0).length)).toBe(
      1,
    )
    await chosen.focus()
    await page.keyboard.press('ArrowRight')
    await expect(picker.getByRole('tab', { name: /^Season 2\b/ })).toBeFocused()
    expect(await selected()).toBe('Season 2')
    await page.keyboard.press('End')
    await expect(tabs.last()).toBeFocused()
    expect(await selected()).toBe('Specials')
    await expect(panel.getByRole('heading', { name: 'Specials', level: 2 })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Next season' })).toBeDisabled()
    await page.keyboard.press('Home')
    await expect(tabs.first()).toBeFocused()
    await page.keyboard.press('ArrowLeft')
    await expect(tabs.first()).toBeFocused()

    // Fifteen seasons get the Season menu.
    const menu = page.getByLabel('Season…')
    await expect(menu).toBeVisible()
    await menu.selectOption({ label: await menu.locator('option').nth(6).innerText() })
    expect(await selected()).toBe('Season 7')
    await expect(panel.getByRole('heading', { name: 'Season 7', level: 2 })).toBeVisible()
    await axe(page, 'a long-running series (owner)')

    // An episode's row opens for its synopsis; a phone doesn't scroll sideways.
    const row = panel.locator('[data-episode]').first()
    const toggle = row.getByRole('button').first()
    await expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await toggle.click()
    await expect(toggle).toHaveAttribute('aria-expanded', 'true')
    await expect(row.locator(`#${await toggle.getAttribute('aria-controls')}`)).toBeVisible()
    for (const width of [390, 360]) {
      await page.setViewportSize({ width, height: 844 })
      await expect(picker).toBeVisible()
      await fitsScreen(page, `the long-running series at ${width} px`)
      // The arrows give way to a swipe; the menu stays.
      await expect(page.getByRole('button', { name: 'Next season' })).toBeHidden()
      await expect(menu).toBeVisible()
    }
    await axe(page, 'a long-running series at 360 px')
    await page.setViewportSize({ width: 1440, height: 1000 })

    // A season that isn't followed says so (nothing is "missing" from it).
    // While the series itself isn't followed, Follow in the hero is the step.
    await tabs.nth(14).click()
    const notFollowed = panel.locator('[data-not-followed]')
    await expect(notFollowed).toHaveText('Season 15 isn’t followed, so nothing is searched for.')
    await expect(panel.locator('[data-nothing-missing]')).toHaveCount(0)
    await expect(panel.getByRole('button', { name: 'Follow season 15' })).toHaveCount(0)
    // Once the series is followed, the season's own step is a quiet button.
    type Detail = Record<string, unknown>
    const d = await call<Detail>(page, 'GET', `/series/${long.id}`)
    await call(page, 'PUT', `/series/${long.id}`, {
      monitored: true,
      monitorNew: d.monitorNew,
      profileId: d.profileId,
      seriesType: d.seriesType,
      seasonFolder: d.seasonFolder,
      airTime: d.airTime,
      timezone: d.timezone,
      seasonPack: d.seasonPack,
      includeSpecials: d.includeSpecials,
    })
    await page.reload()
    await page
      .getByRole('tablist', { name: 'Season' })
      .getByRole('tab', { name: /^Season 15/ })
      .click()
    const followSeason = panel.getByRole('button', { name: 'Follow season 15' })
    await expect(followSeason).toBeVisible()
    expect(await fill(followSeason), 'Follow season is a quiet button').not.toBe(await token(page, '--brass'))
    await followSeason.click()
    await expect(followSeason).toHaveCount(0)
    await expect(notFollowed).toHaveCount(0)
    await expect(panel.getByRole('button', { name: /^(Search season 15|✓ Search queued)/ })).toBeVisible()
  } finally {
    await call(page, 'DELETE', `/series/${long.id}?deleteFiles=false`)
  }

  // Undertow (the fixture Sonarr's): few seasons, so no menu. Its first
  // season is all here: the reason replaces a dimmed "Search season 1".
  await openTitle(page, 'series', 'Undertow')
  const picker = page.getByRole('tablist', { name: 'Season' })
  await expect(page.getByLabel('Season…')).toHaveCount(0)
  await picker.getByRole('tab', { name: /^Season 1\b/ }).click()
  const panel = page.getByRole('tabpanel')
  await expect(panel.locator('[data-nothing-missing]')).toHaveText(
    'Nothing is missing from season 1, so there is nothing to search for.',
  )
  await expect(panel.getByRole('button', { name: /^Search season 1/ })).toHaveCount(0)
  // An episode that is here: its status is a symbol and a word, its row
  // has chips, and it opens for the file's facts.
  const here = panel.locator('[data-episode]').filter({ hasText: 'Here' }).first()
  await expect(here).toContainText('●')
  const toggle = here.getByRole('button').first()
  await toggle.click()
  const facts = here.locator(`#${await toggle.getAttribute('aria-controls')}`)
  await expect(facts.locator('dt').filter({ hasText: /^Size/ })).toBeVisible()
  await expect(facts.locator('dt').filter({ hasText: /^File/ })).toBeVisible()
  await axe(page, 'a series with an episode open (owner)')
  await page.setViewportSize({ width: 360, height: 844 })
  await fitsScreen(page, 'a series with an episode open at 360 px')
  await page.setViewportSize({ width: 1440, height: 1000 })

  // History says where the files came from.
  await openTab(page, 'History')
  await expect(page.locator('[data-history="migrated"]')).toContainText(/Imported from Sonarr on \d+ \w+/)
  await axe(page, 'a series’ History tab')
})

test('Add with…: the choices are sent, used and remembered; one click still uses the defaults', async ({
  page,
}) => {
  test.setTimeout(180_000)
  await login(page)
  for (const f of LANTERNFALL) await removeFilm(page, f.id, f.title)
  const defaults = await call<{ filmProfileId: number }>(page, 'GET', '/profiles/defaults')
  const options = await call<{
    profiles: Array<{ id: number; name: string }>
    folders: Array<{ id: number }>
    defaultProfileId: number
    last?: { profileId?: number }
  }>(page, 'GET', '/requests/add-options?kind=film')
  expect(options.defaultProfileId).toBe(defaults.filmProfileId)
  // A profile that is neither the default nor what an earlier spec chose last.
  const other = options.profiles.find(
    (p) => p.id !== options.defaultProfileId && p.id !== options.last?.profileId,
  )!
  expect(other, 'another film profile to choose').toBeTruthy()
  const [first, second, third] = LANTERNFALL
  try {
    // From a title's page: ▾ opens the dialog.
    await page.goto(`/title/film/${first.id}`)
    const actions = page.locator('[data-title-actions]')
    await actions.getByRole('button', { name: `Add ${first.title} with…`, exact: true }).click()
    const dlg = page.getByRole('dialog', { name: `Add ${first.title}`, exact: true })
    await expect(dlg).toBeVisible()
    await expect(dlg.getByRole('heading', { name: 'How to get it' })).toBeVisible()
    // A film has no seasons to choose.
    await expect(dlg.getByRole('heading', { name: 'What to get' })).toHaveCount(0)
    const profile = dlg.getByLabel('Quality profile')
    // It opens on the last choice (or the default), and marks the default.
    await expect(profile).toHaveValue(String(options.last?.profileId ?? options.defaultProfileId))
    await expect(profile.locator('option', { hasText: '(the default)' })).toHaveCount(1)
    await expect(profile.locator('option', { hasText: '(the default)' })).toHaveAttribute(
      'value',
      String(options.defaultProfileId),
    )
    // A field with one choice isn't shown.
    await expect(dlg.getByLabel('Folder')).toHaveCount(options.folders.length > 1 ? 1 : 0)
    await expect(dlg.getByLabel('Add it for')).toBeVisible()
    await expect(dlg.getByRole('link', { name: 'Change the default' })).toBeVisible()
    await axe(page, 'the Add dialog (owner, a film)')
    await profile.selectOption(String(other.id))
    await expect(dlg.getByText(/^Not the default \(/)).toBeVisible()
    // Not followed: it can't be looked for, and the dialog says so.
    const follow = dlg.getByRole('switch', { name: /^Follow it/ })
    const looking = dlg.getByRole('switch', { name: /^Start looking as soon as it's added/ })
    const on = async (sw: Locator) => (await sw.getAttribute('aria-checked')) === 'true'
    if (!(await on(follow))) await follow.click()
    await follow.click()
    await expect(looking).toBeDisabled()
    // Under the switch, and as the dialog's summary beside the buttons.
    await expect(dlg.getByText('It will be listed but not looked for.')).toHaveCount(2)
    await expect(dlg.getByRole('status')).toHaveText('It will be listed but not looked for.')
    await follow.click()
    await expect(looking).toBeEnabled()
    if (await on(looking)) await looking.click()
    await expect(looking).toHaveAttribute('aria-checked', 'false')
    await dlg.getByRole('button', { name: 'Add', exact: true }).click()
    await expect(dlg).toBeHidden()
    // It was added as chosen.
    await expect.poll(async () => (await filmByTmdb(page, first.id, first.title))?.profileId).toBe(other.id)
    expect((await filmByTmdb(page, first.id, first.title))!.monitored).toBe(true)
    const last = (
      await call<{ last?: { profileId?: number; searchNow: boolean } }>(
        page,
        'GET',
        '/requests/add-options?kind=film',
      )
    ).last
    expect(last?.profileId).toBe(other.id)
    expect(last?.searchNow).toBe(false)
    await expect(page.getByRole('navigation', { name: `${first.title}: sections` })).toBeVisible()

    // The next dialog opens on the last choice, and marks the default.
    await page.goto(`/title/film/${second.id}`)
    await actions.getByRole('button', { name: `Add ${second.title} with…`, exact: true }).click()
    const dlg2 = page.getByRole('dialog', { name: `Add ${second.title}`, exact: true })
    await expect(dlg2.getByText(/Filled in from last time\./)).toBeVisible()
    await expect(dlg2.getByLabel('Quality profile')).toHaveValue(String(other.id))
    await expect(
      dlg2.getByLabel('Quality profile').locator('option', { hasText: '(the default)' }),
    ).toHaveCount(1)
    await expect(dlg2.getByRole('switch', { name: /^Start looking as soon as it's added/ })).toHaveAttribute(
      'aria-checked',
      'false',
    )
    await dlg2.getByRole('button', { name: 'Cancel' }).click()
    await expect(dlg2).toBeHidden()
    // One click never uses the last choice: it is Profiles · Defaults.
    await actions.getByRole('button', { name: `Add ${second.title}`, exact: true }).click()
    await expect
      .poll(async () => (await filmByTmdb(page, second.id, second.title))?.profileId)
      .toBe(defaults.filmProfileId)

    // The same dialog from the palette…
    const palette = await openPalette(page)
    await palette.getByRole('combobox').fill(third.title)
    const option = palette.getByRole('option', { name: new RegExp(`${third.title}.*Not in library`) })
    await expect(option).toBeVisible()
    await option.click()
    await palette.getByRole('button', { name: `Add ${third.title} with…`, exact: true }).click()
    const dlg3 = page.getByRole('dialog', { name: `Add ${third.title}`, exact: true })
    await expect(dlg3.getByRole('heading', { name: 'How to get it' })).toBeVisible()
    await expect(dlg3.getByLabel('Quality profile')).toHaveValue(String(other.id))
    await dlg3.getByRole('button', { name: 'Cancel' }).click()
    await expect(dlg3).toBeHidden()
    await page.keyboard.press('Escape')

    // …and from a poster's preview card on Discover.
    await page.goto('/discover')
    await page.getByRole('heading', { name: 'Popular films', level: 2 }).scrollIntoViewIfNeeded()
    const free = page
      .getByRole('list', { name: 'Popular films' })
      .locator('a[data-poster]')
      .filter({ hasText: 'Not here' })
      .first()
    await free.hover()
    const preview = page.locator('[data-preview]')
    await expect(preview).toBeVisible()
    await preview.getByRole('button', { name: /^Add .* with…$/ }).click()
    const dlg4 = page.getByRole('dialog', { name: /^Add / })
    await expect(dlg4.getByRole('heading', { name: 'How to get it' })).toBeVisible()
    await dlg4.getByRole('button', { name: 'Cancel' }).click()
    await expect(dlg4).toBeHidden()

    // Films: two of the three Lanternfall films are here, so the
    // Collections row has it.
    await page.goto('/films')
    const row = page.getByRole('heading', { name: 'Collections', level: 2 })
    await expect(async () => {
      await page.reload()
      await expect(row).toBeVisible({ timeout: 3_000 })
    }).toPass({ timeout: 60_000 })
    await row.scrollIntoViewIfNeeded()
    const card = page
      .getByRole('list', { name: 'Collections' })
      .getByRole('link', { name: /Lanternfall/ })
      .first()
    // "In the library", never "here": neither film has a file yet.
    await expect(card).toContainText('2 of 3')
    await expect(card).toContainText('films in the library')
    await expect(card).not.toContainText('here')
    await axe(page, '/films with the Collections row')
    await card.click()
    await expect(page).toHaveURL(/\/collection\/5003$/)
    await expect(page.getByRole('heading', { name: 'Lanternfall', level: 1 })).toBeVisible()
    await expect(page.getByText('2 of 3 in the library')).toBeVisible()
    const parts = page.getByRole('list', { name: 'Lanternfall: films in release order' })
    await expect(parts.getByRole('listitem')).toHaveCount(3)
    await expect(parts.getByRole('listitem').first()).toContainText(first.title)
    await axe(page, 'a collection’s page')
    // A film in it says so, and links back.
    await page.goto(`/title/film/${first.id}`)
    const banner = page.getByRole('link', { name: /Part of a collection\s+Lanternfall/ })
    await expect(banner).toContainText('2 of 3 in the library')
    await expect(banner).toHaveAttribute('href', /\/collection\/5003$/)
    // In the library with no copy: Search releases stands beside More, outlined.
    const search = page.locator('[data-title-actions]').getByRole('link', { name: 'Search releases' })
    await expect(search).toBeVisible()
    const brass = await token(page, '--brass')
    expect(await fill(search)).not.toBe(brass)
    await axe(page, 'a film in the library with no copy')
  } finally {
    for (const f of LANTERNFALL) await removeFilm(page, f.id, f.title)
  }
})

test('the household: Ask is one click, the profile field needs two profiles, and tools stay with the owner', async ({
  page,
  browser,
  baseURL,
}) => {
  test.setTimeout(180_000)
  await login(page)
  const profiles = (
    await call<{ profiles: Array<{ id: number }> }>(page, 'GET', '/requests/add-options?kind=film')
  ).profiles
  expect(profiles.length).toBeGreaterThan(1)
  const odile = await ensureUser(page, 'Odile', 'member')
  await call(page, 'PATCH', `/users/${odile.id}`, {
    pages: ['discover', 'requests', 'overview', 'films', 'series'],
    landingPage: 'overview',
    allowedProfiles: [profiles[0]!.id],
  })
  const o = await signInAs(browser, baseURL, odile)
  const [first] = LANTERNFALL
  try {
    // One allowed profile: Ask, with nothing behind an arrow.
    await o.goto(`/title/film/${first.id}`)
    const actions = o.locator('[data-title-actions]')
    await expect(actions.getByRole('button', { name: `Ask for ${first.title}`, exact: true })).toBeVisible()
    await expect(actions.getByRole('button', { name: /with…$/ })).toHaveCount(0)
    await axe(o, 'a title that isn’t here (member)')

    // Two: the arrow opens the dialog, with the profile and nothing of the owner's.
    await call(page, 'PATCH', `/users/${odile.id}`, { allowedProfiles: [profiles[0]!.id, profiles[1]!.id] })
    await o.reload()
    await actions.getByRole('button', { name: `Ask for ${first.title} with…`, exact: true }).click()
    const dlg = o.getByRole('dialog', { name: `Ask for ${first.title}`, exact: true })
    await expect(dlg.getByLabel('Quality profile')).toBeVisible()
    await expect(dlg.getByLabel('Quality profile').locator('option')).toHaveCount(2)
    await expect(dlg.getByLabel('Folder')).toHaveCount(0)
    await expect(dlg.getByLabel('Add it for')).toHaveCount(0)
    await expect(dlg.getByRole('switch')).toHaveCount(0)
    await expect(dlg.getByRole('link', { name: 'Change the default' })).toHaveCount(0)
    // Nothing is added until someone says yes, and the dialog says so.
    await expect(dlg.getByRole('status')).toHaveText('The owner or an admin says yes or no.')
    await axe(o, 'the Ask dialog (member, two profiles)')
    await dlg.getByRole('button', { name: 'Cancel' }).click()

    // "Add it for", a folder or a search switch from a member is refused by the server.
    const origin = new URL(o.url()).origin
    for (const extra of [{ onBehalfOf: odile.id }, { searchNow: false }, { monitored: false }]) {
      const res = await o.request.post('/api/v1/requests', {
        headers: { Origin: origin, 'Content-Type': 'application/json' },
        data: JSON.stringify({ kind: 'film', tmdbId: first.id, ...extra }),
      })
      expect(res.status(), `a member sending ${Object.keys(extra)[0]}`).toBe(403)
    }

    // A film that is here: the watching facts, and none of the owner's.
    await o.goto('/title/film/812001')
    await expect(o.getByRole('heading', { name: 'Northlight', level: 1 })).toBeVisible()
    await expect(o.locator('[data-hero-words]').getByText('In your library', { exact: true })).toBeVisible()
    await expect(o.getByRole('navigation', { name: /: sections$/ })).toHaveCount(0)
    await expect(o.getByRole('button', { name: /^More for / })).toHaveCount(0)
    const panel = o.getByRole('region', { name: 'Your copy' }).locator('[data-copy-panel]')
    await expect(panel).toContainText('Remux-2160p')
    await expect(panel.locator('dt').filter({ hasText: /^Size/ })).toBeVisible()
    for (const label of ['File', 'Folder', 'Release group', 'Imported', 'Score']) {
      await expect(panel.locator('dt').filter({ hasText: new RegExp(`^${label}`) })).toHaveCount(0)
    }
    await expect(panel.getByText('Cutoff met')).toHaveCount(0)
    await expect(o.getByRole('region', { name: 'How StayArrwhile handles it' })).toHaveCount(0)
    // The tools' addresses give them the page, not the tool.
    await o.goto('/title/film/812001/releases')
    await expect(o.getByRole('heading', { name: 'Northlight', level: 1 })).toBeVisible()
    await expect(o.getByRole('region', { name: 'Releases' })).toHaveCount(0)
    // And the API leaves the owner's facts out, not the page.
    const title = (await (await o.request.get('/api/v1/titles/film/812001')).json()) as {
      copy: { fileName: string; folder: string; releaseGroup: string; quality: string }
    }
    expect(title.copy.quality).not.toBe('')
    expect([title.copy.fileName, title.copy.folder, title.copy.releaseGroup]).toEqual(['', '', ''])
    await axe(o, 'a film’s page (member)')

    // A series: Episodes and "Cast and details", and no more.
    const series = await call<{ items: Array<{ id: number; title: string }> }>(page, 'GET', '/series')
    const undertow = series.items.find((s) => s.title === 'Undertow')!
    await o.goto(`/series/${undertow.id}`)
    await expect(o).toHaveURL(/\/title\/series\/\d+$/)
    await expect(o.getByRole('navigation', { name: 'Undertow: sections' }).getByRole('link')).toHaveText([
      'Episodes',
      'Cast and details',
    ])
    await expect(o.getByRole('main').getByRole('button', { name: /^Search/ })).toHaveCount(0)
    await expect(o.locator('[data-nothing-missing]')).toHaveCount(0)
    await axe(o, 'a series’ page (member)')
  } finally {
    await o.context().close()
  }

  // A kids' account: a person's page has only the titles within the limit.
  const wilf = await ensureUser(page, 'Wilf', 'kids')
  await call(page, 'PATCH', `/users/${wilf.id}`, {
    pages: ['discover', 'requests', 'overview'],
    landingPage: 'overview',
    maxCertification: 'PG',
  })
  const k = await signInAs(browser, baseURL, wilf)
  try {
    type PersonTitles = { titles: Array<{ title: string; kind: string }> }
    const owners = await call<PersonTitles>(page, 'GET', `/people/${DIRECTOR.id}`)
    const kids = (await (await k.request.get(`/api/v1/people/${DIRECTOR.id}`)).json()) as PersonTitles
    // The fixtures within PG (vf2-discover.spec.ts): the films of that test, and no 15.
    const films = kids.titles.filter((t) => t.kind === 'film').map((t) => t.title)
    expect(films.length).toBeGreaterThan(0)
    for (const t of films)
      expect(t, 'a kids account sees this film on a person’s page').toMatch(
        /^(Little Thunder|Kite Season|Paper Boats)$/,
      )
    expect(kids.titles.length).toBeLessThan(owners.titles.length)
    await k.goto(`/person/${DIRECTOR.id}`)
    await expect(k.getByRole('heading', { name: DIRECTOR.name, level: 1 })).toBeVisible()
    await expect(k.locator('a[data-poster]').first()).toBeVisible()
    await expect(k.getByRole('link', { name: /Saltmarsh/ })).toHaveCount(0)
    await axe(k, 'a person’s page (kids)')
    // A title above the limit isn't there, by any address.
    await k.goto('/title/film/812010')
    await expect(k.getByRole('heading', { name: "Couldn't open this title", level: 1 })).toBeVisible()
    await k.goto('/collection/5001')
    await expect(k.getByRole('link', { name: /Add the missing/ })).toHaveCount(0)
  } finally {
    await k.context().close()
  }
})

test('Approve with… is the same dialog, and says who asked', async ({ page, browser, baseURL }) => {
  test.setTimeout(120_000)
  await login(page)
  const [, , third] = LANTERNFALL
  await removeFilm(page, third.id, third.title)
  const odile = await ensureUser(page, 'Odile', 'member')
  const o = await signInAs(browser, baseURL, odile)
  try {
    await o.goto(`/title/film/${third.id}`)
    await o
      .locator('[data-title-actions]')
      .getByRole('button', { name: `Ask for ${third.title}`, exact: true })
      .click()
    await expect(
      o.getByRole('button', { name: `Asked: cancel the request for ${third.title}` }).first(),
    ).toBeVisible()
    // The title's page shows the request's steps in place of a copy.
    await expect(o.getByRole('img', { name: new RegExp(`${third.title}: step 1 of 4`) })).toBeVisible()
  } finally {
    await o.context().close()
  }
  try {
    await page.goto('/requests')
    await page.getByRole('button', { name: `Approve ${third.title} with…`, exact: true }).click()
    const dlg = page.getByRole('dialog', { name: `Approve ${third.title}`, exact: true })
    await expect(dlg.getByRole('heading', { name: 'How to get it' })).toBeVisible()
    await expect(dlg.getByText('Asked for by Odile.')).toBeVisible()
    await expect(dlg.getByLabel('Quality profile')).toBeVisible()
    // It is Odile's: there is nobody else to add it for.
    await expect(dlg.getByLabel('Add it for')).toHaveCount(0)
    await axe(page, 'the Approve dialog')
    await dlg.getByRole('button', { name: 'Approve', exact: true }).click()
    await expect(dlg).toBeHidden()
    await expect.poll(async () => !!(await filmByTmdb(page, third.id, third.title))).toBe(true)
  } finally {
    await removeFilm(page, third.id, third.title)
  }
})

test('System: Read file details shows its progress and can be paused', async ({ page }) => {
  await login(page)
  await page.goto('/system')
  const facts = page.getByRole('region', { name: 'File details' })
  await expect(facts).toBeVisible()
  await expect(facts.getByRole('progressbar', { name: 'File details read' })).toHaveAttribute(
    'aria-valuetext',
    /^\d+ of \d+ files read/,
  )
  // The state is a symbol and a word.
  await expect(facts.getByRole('status').first()).toHaveText(/^[●◐○▲✕] \S+/)
  const pause = facts.getByRole('button', { name: 'Pause reading file details' })
  const resume = facts.getByRole('button', { name: 'Resume reading file details' })
  await expect(pause.or(resume)).toBeVisible()
  if (await resume.count()) await resume.click()
  try {
    await pause.click()
    await expect(resume).toBeVisible()
    await expect(facts.getByRole('status').first()).toContainText(/paused/i)
    const st = await call<{ paused: boolean }>(page, 'GET', '/system/file-facts')
    expect(st.paused).toBe(true)
    await axe(page, '/system with file details paused')
  } finally {
    if (await resume.count()) await resume.click()
  }
  await expect(pause).toBeVisible()
  expect((await call<{ paused: boolean }>(page, 'GET', '/system/file-facts')).paused).toBe(false)
  await page.setViewportSize({ width: 390, height: 844 })
  await fitsScreen(page, '/system at 390 px')
})
