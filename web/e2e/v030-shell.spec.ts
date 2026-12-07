import { expect, test, type Page } from '@playwright/test'
import {
  axe,
  bridgeNav,
  call,
  ensureUser,
  login,
  mainNav,
  mainNavNames,
  searchButton,
  signInAs,
} from './helpers'

// v0.3.0 · F25 phase 1 (docs/design/f25/plan.md): the new shell. A top bar for
// everyone, The bridge (owners and admins) behind one door, the phone's
// tabs and More sheet, every old address still working, and Home as the
// place everyone lands.
test.describe.configure({ mode: 'serial' })

const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
test.beforeEach(async ({ context }) => {
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
})

const banned = /Overview|Forecast|Manage/

/** The page's h1 (visible or for screen readers) and the tab title. */
async function titles(page: Page) {
  await expect(page.locator('h1').first()).toBeAttached()
  return { h1: (await page.locator('h1').first().textContent()) ?? '', tab: await page.title() }
}

test('computer, owner: a top bar with the pages, no sidebar, and aria-current on the current one', async ({
  page,
}) => {
  await login(page)
  await page.goto('/')
  expect(await mainNavNames(page)).toEqual(['Home', 'Discover', 'Films', 'Series', 'Music', 'Coming up'])
  // The sidebar and the drawer's button are gone.
  await expect(page.getByRole('complementary')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Open menu' })).toHaveCount(0)
  for (const group of ['Library', 'Automation', 'System']) {
    await expect(page.getByRole('navigation', { name: group })).toHaveCount(0)
  }
  // One door to the admin side, with its tooltip; the status chip; the account.
  const bridge = page.getByRole('link', { name: 'The bridge' })
  await expect(bridge).toBeVisible()
  await expect(bridge).toHaveAttribute('title', 'Settings and upkeep')
  await expect(page.getByRole('button', { name: /^Status: / })).toBeVisible()
  await expect(page.getByRole('button', { name: /Account menu/ })).toBeVisible()

  const nav = mainNav(page)
  for (const name of ['Home', 'Discover', 'Films', 'Series', 'Music', 'Coming up']) {
    await nav.getByRole('link', { name, exact: true }).click()
    await expect(nav.getByRole('link', { name, exact: true })).toHaveAttribute('aria-current', 'page')
    await expect(nav.locator('[aria-current="page"]')).toHaveCount(1)
    const t = await titles(page)
    expect(t.h1, `${name}: h1`).not.toMatch(banned)
    expect(t.tab, `${name}: tab title`).not.toMatch(banned)
  }
  expect((await mainNavNames(page)).join(' ')).not.toMatch(banned)
  // Home and Coming up are the names; the addresses are the old ones.
  await page.goto('/forecast')
  await expect(page.getByRole('heading', { name: 'Coming up', level: 1 })).toBeVisible()
  await expect(page).toHaveTitle(/^Coming up · /)
  await page.goto('/overview')
  await expect(page).toHaveTitle(/^Home · /)
  await expect(nav.getByRole('link', { name: 'Home', exact: true })).toHaveAttribute('aria-current', 'page')
  await axe(page, 'the shell at 1440 px (owner, Home)')
})

const bridgePages: Array<[string, string]> = [
  ['/activity', 'Activity'],
  ['/requests', 'Requests'],
  ['/indexers', 'Indexers'],
  ['/settings/connections', 'Connections'],
  ['/settings/autopilot', 'Autopilot'],
  ['/profiles', 'Profiles'],
  ['/settings/media', 'Files and naming'],
  ['/settings/notifications', 'Notifications'],
  ['/settings/users', 'People'],
  ['/settings/general', 'General'],
  ['/system', 'System'],
]

test('the bridge: one door, a side list in three groups, wrapping the admin pages', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  await page.goto('/')
  await expect(bridgeNav(page)).toHaveCount(0)
  await page.getByRole('link', { name: 'The bridge' }).click()
  await expect(page).toHaveURL(/\/activity$/)
  const side = bridgeNav(page)
  await expect(side).toBeVisible()
  for (const group of ['Now', 'Set up', 'Health']) {
    await expect(side.getByRole('group', { name: group })).toBeVisible()
  }
  const names = await side.getByRole('link').evaluateAll((els) =>
    els.map((e) => {
      // The label only: a note ("▲ 1 waiting") comes after it.
      return (e.querySelector('span.flex-1')?.textContent ?? '').trim()
    }),
  )
  expect(names).toEqual(bridgePages.map(([, name]) => name))
  expect(names.join(' ')).not.toMatch(banned)
  await expect(page.getByRole('link', { name: 'The bridge' })).toHaveAttribute('aria-current', 'true')
  // The top bar's pages aren't current while you are on the bridge.
  await expect(mainNav(page).locator('[aria-current="page"]')).toHaveCount(0)

  for (const [path, name] of bridgePages) {
    await page.goto(path)
    await expect(page.locator('h1').first()).toBeVisible()
    await expect(side.locator('[aria-current="page"]')).toHaveCount(1)
    await expect(side.locator('[aria-current="page"]')).toContainText(name)
    // The settings tabs are gone: the side list is the way round.
    await expect(page.getByRole('navigation', { name: 'Settings sections' })).toHaveCount(0)
    expect((await titles(page)).tab, path).not.toMatch(banned)
  }
  // A note beside an entry is a symbol and words, never a bare number.
  for (const note of await side.locator('a span[aria-hidden="true"]').allTextContents()) {
    if (/\d/.test(note)) expect(note, `note "${note}"`).toMatch(/^[●◐○▲✕] \d+ [a-z]/)
  }

  // v0.3.3: Settings · Indexers is part of Indexers (its Search and
  // FlareSolverr group); the old address lands there.
  await page.goto('/settings/indexers')
  await expect(page).toHaveURL(/\/indexers#search-settings$/)
  await expect(side.locator('[aria-current="page"]')).toContainText('Indexers')
  await expect(page.getByRole('heading', { name: 'Search and FlareSolverr', level: 2 })).toBeVisible()
  await expect(page.getByRole('navigation', { name: 'Indexers pages' })).toHaveCount(0)
  // /settings/profiles is the Profiles page.
  await page.goto('/settings/profiles')
  await expect(side.locator('[aria-current="page"]')).toContainText('Profiles')
  await axe(page, 'a bridge page at 1440 px')
})

test('the bridge is found in search under settings, manage and admin; the status chip opens a tray', async ({
  page,
}) => {
  await login(page)
  await page.goto('/discover')
  for (const word of ['settings', 'manage', 'admin', 'bridge']) {
    await searchButton(page).click()
    const palette = page.getByRole('dialog', { name: 'Search, add or run a command' })
    await palette.getByRole('combobox').fill(word)
    await expect(palette.getByRole('option', { name: /The bridge/ }), word).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(palette).toBeHidden()
  }
  await searchButton(page).click()
  const palette = page.getByRole('dialog', { name: 'Search, add or run a command' })
  await palette.getByRole('combobox').fill('bridge')
  await palette.getByRole('option', { name: /The bridge/ }).click()
  await expect(page).toHaveURL(/\/activity$/)

  await page.goto('/films')
  await page.getByRole('button', { name: /^Status: / }).click()
  const tray = page.getByRole('dialog', { name: 'Status tray' })
  await expect(tray).toBeVisible()
  // v0.3.3: the same Needs you cards and flights as Home; every status is
  // a symbol and words.
  for (const head of await tray.locator('[data-needs-you] h3').allTextContents()) {
    expect(head).toMatch(/^[●◐○▲✕] \S/)
  }
  for (const pill of await tray.locator('[data-flight] .rounded-chip').allTextContents()) {
    expect(pill).toMatch(/^[●◐○▲✕]\s?\S/)
  }
  await axe(page, 'the status tray')
  await tray.getByRole('link', { name: /^See all in Activity/ }).click()
  await expect(page).toHaveURL(/\/activity$/)
})

test('between 640 and 899 px the bridge is a sheet with the same list', async ({ page }) => {
  await page.setViewportSize({ width: 800, height: 900 })
  await login(page)
  await page.goto('/activity')
  await expect(page.getByRole('heading', { name: 'Activity', level: 1 })).toBeVisible()
  await expect(bridgeNav(page)).toBeHidden()
  await page.getByRole('button', { name: 'The bridge' }).click()
  const sheet = page.getByRole('dialog', { name: 'The bridge' })
  await expect(sheet.getByRole('group', { name: 'Set up' })).toBeVisible()
  await expect(sheet.locator('[aria-current="page"]')).toContainText('Activity')
  await axe(page, 'the bridge sheet at 800 px')
  await sheet.getByRole('link', { name: 'People' }).click()
  await expect(page).toHaveURL(/\/settings\/users$/)
  await expect(sheet).toBeHidden()
})

test('a member: only their own pages, no bridge, and they land on Home', async ({
  page,
  browser,
  baseURL,
}) => {
  test.setTimeout(120_000)
  await login(page)
  const nell = await ensureUser(page, 'Nell')
  // Back to today's defaults, whatever an earlier run of this spec left.
  await call(page, 'PATCH', `/users/${nell.id}`, {
    pages: ['discover', 'requests', 'overview'],
    landingPage: 'overview',
  })
  const m = await signInAs(browser, baseURL, nell)
  // A new member opens on Home, at /.
  await expect(m).toHaveURL(/\/$/)
  await expect(m.getByRole('heading', { name: 'Home', level: 1 })).toBeAttached()
  await expect(m).toHaveTitle(/^Home · /)
  expect(await mainNavNames(m)).toEqual(['Home', 'Discover', 'Requests'])
  await expect(mainNav(m).getByRole('link', { name: 'Home', exact: true })).toHaveAttribute(
    'aria-current',
    'page',
  )
  await expect(m.getByRole('link', { name: 'The bridge' })).toHaveCount(0)
  await expect(m.getByRole('button', { name: 'The bridge' })).toHaveCount(0)
  await expect(m.getByRole('button', { name: /^Status: / })).toHaveCount(0)
  // Pages they can't open, the bridge's included, send them home with no error.
  for (const path of ['/activity', '/settings/general', '/indexers', '/system', '/films', '/bridge']) {
    await m.goto(path)
    await expect(m, path).toHaveURL(/\/$/)
  }
  await expect(bridgeNav(m)).toHaveCount(0)

  // Their Home is their own: the answer has nothing of the owner's in it.
  const home = (await (await m.request.get('/api/v1/home')).json()) as Record<string, unknown>
  expect(
    Object.keys(home).filter((k) => !['hero', 'ready', 'requests', 'recent', 'flights'].includes(k)),
  ).toEqual([])
  // v0.3.3: their flights are their own requests', with nothing of the owner's tools.
  for (const f of (home.flights ?? []) as Array<Record<string, unknown>>) {
    expect(
      Object.keys(f).filter((k) => ['client', 'indexer', 'score', 'release', 'queueId'].includes(k)),
    ).toEqual([])
  }
  expect((await m.request.get('/api/v1/overview')).status()).toBe(403)
  await m.goto('/')
  await expect(m.getByRole('heading', { name: 'Ready for you' })).toBeVisible()
  for (const owners of ['Needs you', 'Harbour board', 'Instruments', 'Wanted']) {
    await expect(m.getByRole('heading', { name: owners })).toHaveCount(0)
  }
  await expect(m.getByRole('button', { name: 'View as the household' })).toHaveCount(0)
  await axe(m, "a member's Home at 1440 px")

  // The owner can still give one person another landing page, and it sticks.
  await call(page, 'PATCH', `/users/${nell.id}`, { landingPage: 'discover' })
  await m.goto('/')
  await expect(m).toHaveURL(/\/discover$/)
  // Home is then at /overview, and the bar's Home goes there.
  await mainNav(m).getByRole('link', { name: 'Home', exact: true }).click()
  await expect(m).toHaveURL(/\/overview$/)
  await expect(m.getByRole('heading', { name: 'Home', level: 1 })).toBeAttached()
  await call(page, 'PATCH', `/users/${nell.id}`, { landingPage: 'overview' })

  // With a library page and Coming up, the bar grows in the phone tabs' order.
  await call(page, 'PATCH', `/users/${nell.id}`, {
    pages: ['discover', 'requests', 'overview', 'films', 'series', 'music', 'forecast'],
  })
  await m.goto('/')
  expect(await mainNavNames(m)).toEqual([
    'Home',
    'Discover',
    'Films',
    'Series',
    'Music',
    'Requests',
    'Coming up',
  ])
  await call(page, 'PATCH', `/users/${nell.id}`, { pages: ['discover', 'requests', 'overview'] })
  await m.context().close()
})

test('the owner can view Home as the household, and come back', async ({ page }) => {
  await login(page)
  await page.goto('/')
  await page.getByRole('button', { name: 'View as the household' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Home as the household sees it' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Ready for you' })).toBeVisible()
  await expect(page.getByRole('heading', { name: /Needs you/ })).toHaveCount(0)
  // It is remembered in this browser, like the old viewer mode.
  await page.reload()
  await expect(page.getByRole('status').filter({ hasText: 'Home as the household sees it' })).toBeVisible()
  await axe(page, 'Home as the household (owner)')
  await page.getByRole('button', { name: 'Back to your Home' }).click()
  await expect(page.getByRole('button', { name: 'View as the household' })).toBeVisible()
})

test('every old address still lands on the right page', async ({ page }) => {
  test.setTimeout(180_000)
  await login(page)
  const films = await call<{ items: Array<{ id: number }> }>(page, 'GET', '/films?limit=1')
  const series = await call<{ items: Array<{ id: number }> }>(page, 'GET', '/series')
  const artists = await call<Array<{ id: number }>>(page, 'GET', '/music/artists')
  const users = await call<Array<{ id: number; role: string }>>(page, 'GET', '/users')
  const member = users.find((u) => u.role !== 'owner')!
  // [the old address, where it ends up, the bridge entry that is current there (if any)]
  const old: Array<[string, RegExp, string?]> = [
    ['/', /\/$/],
    ['/overview', /\/overview$/],
    ['/discover', /\/discover$/],
    ['/discover?kind=series', /\/discover\?kind=series$/],
    ['/discover/genre/film/18', /\/discover\/genre\/film\/18$/],
    ['/films', /\/films$/],
    ['/films?state=wanted', /\/films\?state=wanted$/],
    ['/films?sort=size', /\/films\?sort=size$/],
    // v0.3.2: a film and a series have one page each, by TMDB id.
    [`/films/${films.items[0]!.id}`, /\/title\/film\/\d+$/],
    ['/series', /\/series$/],
    ['/series?state=wanted', /\/series\?state=wanted$/],
    [`/series/${series.items[0]!.id}`, /\/title\/series\/\d+$/],
    ['/discover/title/film/812001', /\/title\/film\/812001$/],
    ['/discover/title/series/91001', /\/title\/series\/91001$/],
    ['/music', /\/music$/],
    ['/music?missing=1', /\/music\?missing=(1|true)$/],
    [`/music/${artists[0]!.id}`, /\/music\/\d+$/],
    ['/forecast', /\/forecast$/],
    ['/activity', /\/activity$/, 'Activity'],
    ['/requests', /\/requests$/, 'Requests'],
    ['/indexers', /\/indexers$/, 'Indexers'],
    ['/profiles', /\/profiles$/, 'Profiles'],
    ['/system', /\/system$/, 'System'],
    ['/settings', /\/settings\/general$/, 'General'],
    ['/settings/general', /\/settings\/general$/, 'General'],
    ['/settings/media', /\/settings\/media$/, 'Files and naming'],
    ['/settings/connections', /\/settings\/connections$/, 'Connections'],
    ['/settings/indexers', /\/indexers#search-settings$/, 'Indexers'],
    ['/settings/profiles', /\/settings\/profiles$/, 'Profiles'],
    ['/settings/notifications', /\/settings\/notifications$/, 'Notifications'],
    ['/settings/users', /\/settings\/users$/, 'People'],
    [`/settings/users/${member.id}`, /\/settings\/users\/\d+$/, 'People'],
    ['/settings/no-such-section', /\/settings\/general$/, 'General'],
    ['/account', /\/account$/],
    ['/import', /\/import$/],
    // New in v0.3.0: the phone's Library tab and the bridge's own address.
    ['/library', /\/(films|series|music)$/],
    ['/bridge', /\/activity$/, 'Activity'],
  ]
  for (const [path, lands, entry] of old) {
    await page.goto(path)
    await expect(page, path).toHaveURL(lands)
    await expect(page.locator('h1, h2').first(), `${path}: a heading`).toBeAttached()
    await expect(page.getByText('Off the chart'), `${path}: not the 404`).toHaveCount(0)
    if (entry) {
      await expect(bridgeNav(page).locator('[aria-current="page"]'), path).toContainText(entry)
    }
  }
  // ?title= (the detail panel up to v0.2.6) is now the title's own page.
  await page.goto('/discover?title=film-812001')
  await expect(page).toHaveURL(/\/title\/film\/812001$/)
  await expect(page.getByRole('heading', { name: 'Northlight', level: 1 })).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.goto('/discover/genre/film/18?title=series-91001')
  await expect(page).toHaveURL(/\/title\/series\/91001$/)
  await expect(page.getByRole('heading', { name: 'Undertow', level: 1 })).toBeVisible()
  // /ask (the old Ask page) opens Discover with the one search ready.
  await page.goto('/ask')
  await expect(page).toHaveURL(/\/discover$/)
  await expect(page.getByRole('dialog', { name: 'Search, add or run a command' })).toBeVisible()
})

test('phone, owner: five tabs, More lists the rest, Library is one tab with three kinds', async ({
  page,
}) => {
  test.setTimeout(120_000)
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  await page.goto('/')
  expect(await mainNavNames(page)).toEqual(['Home', 'Discover', 'Library', 'Activity', 'More'])
  const tabs = mainNav(page)
  await expect(tabs.getByRole('link', { name: 'Home' })).toHaveAttribute('aria-current', 'page')
  // The top bar shrinks to the title, search and the avatar; no drawer.
  await expect(page.getByRole('button', { name: 'Open menu' })).toHaveCount(0)
  await expect(page.locator('[data-topbar-title]')).toHaveText('Home')
  await expect(page.getByRole('link', { name: 'The bridge' })).toBeHidden()

  // More: a sheet from the bottom with Requests, Coming up and the bridge's pages.
  await tabs.getByRole('button', { name: /^More/ }).click()
  const more = page.getByRole('dialog', { name: 'More' })
  await expect(more).toBeVisible()
  const listed = await more
    .getByRole('link')
    .evaluateAll((els) => els.map((e) => (e.querySelector('span.flex-1')?.textContent ?? '').trim()))
  expect(listed).toEqual([
    'Requests',
    'Coming up',
    'Indexers',
    'Connections',
    'Autopilot',
    'Profiles',
    'Files and naming',
    'Notifications',
    'People',
    'General',
    'System',
    'Your account',
  ])
  await expect(more.getByRole('group', { name: 'The bridge' })).toBeVisible()
  await expect(more.getByRole('button', { name: 'Sign out' })).toBeVisible()
  await axe(page, 'the More sheet at 390 px')
  await more.getByRole('link', { name: 'People' }).click()
  await expect(page).toHaveURL(/\/settings\/users$/)
  await expect(more).toBeHidden()
  await expect(page.locator('[data-topbar-title]')).toHaveText('People')
  // Escape closes it and focus goes back to the tab.
  await tabs.getByRole('button', { name: /^More/ }).click()
  await page.keyboard.press('Escape')
  await expect(more).toBeHidden()
  await expect(tabs.getByRole('button', { name: /^More/ })).toBeFocused()

  // Library: Films, Series and Music across the top; it remembers the last one.
  await page.evaluate(() => window.localStorage.removeItem('stayarr.library.kind'))
  await tabs.getByRole('link', { name: 'Library' }).click()
  await expect(page).toHaveURL(/\/films$/)
  await expect(tabs.getByRole('link', { name: 'Library' })).toHaveAttribute('aria-current', 'page')
  await expect(page.locator('[data-topbar-title]')).toHaveText('Library')
  const kinds = page.getByRole('navigation', { name: 'Library' })
  await expect(kinds.getByRole('link', { name: 'Films' })).toHaveAttribute('aria-current', 'page')
  await kinds.getByRole('link', { name: 'Series' }).click()
  await expect(page).toHaveURL(/\/series$/)
  await expect(tabs.getByRole('link', { name: 'Library' })).toHaveAttribute('aria-current', 'page')
  await tabs.getByRole('link', { name: 'Home' }).click()
  await tabs.getByRole('link', { name: 'Library' }).click()
  await expect(page).toHaveURL(/\/series$/)
  await page.evaluate(() => window.localStorage.removeItem('stayarr.library.kind'))

  // Search opens full-screen from the magnifier.
  await searchButton(page).click()
  const palette = page.getByRole('dialog', { name: 'Search, add or run a command' })
  await expect(palette).toBeVisible()
  const box = await palette.boundingBox()
  expect(box).toMatchObject({ x: 0, y: 0, width: 390, height: 844 })
  await axe(page, 'search, full-screen at 390 px')
  await palette.getByRole('button', { name: 'Close search' }).click()
  await expect(palette).toBeHidden()

  // Every tab is at least 44 px tall (phone target size).
  const heights = await tabs
    .locator('a, button')
    .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height))
  for (const h of heights) expect(h).toBeGreaterThanOrEqual(44)
  await page.goto('/')
  await axe(page, 'the shell at 390 px (owner, Home)')
})

test('phone, a new member: Home, Discover and Requests, and no More', async ({ page, browser, baseURL }) => {
  await login(page)
  const nell = await ensureUser(page, 'Nell')
  await call(page, 'PATCH', `/users/${nell.id}`, {
    pages: ['discover', 'requests', 'overview'],
    landingPage: 'overview',
  })
  const m = await signInAs(browser, baseURL, nell, { width: 390 })
  await expect(m).toHaveURL(/\/$/)
  expect(await mainNavNames(m)).toEqual(['Home', 'Discover', 'Requests'])
  await expect(mainNav(m).getByRole('button', { name: /^More/ })).toHaveCount(0)
  await expect(mainNav(m).getByRole('link', { name: 'Home' })).toHaveAttribute('aria-current', 'page')
  await expect(m.getByRole('heading', { name: 'Ready for you' })).toBeVisible()
  await axe(m, "a member's Home at 390 px")
  // With everything allowed: five tabs, still no More.
  await call(page, 'PATCH', `/users/${nell.id}`, {
    pages: ['discover', 'requests', 'overview', 'films', 'series', 'music', 'forecast'],
  })
  await m.goto('/')
  expect(await mainNavNames(m)).toEqual(['Home', 'Discover', 'Library', 'Requests', 'Coming up'])
  await call(page, 'PATCH', `/users/${nell.id}`, { pages: ['discover', 'requests', 'overview'] })
  await m.context().close()
})
