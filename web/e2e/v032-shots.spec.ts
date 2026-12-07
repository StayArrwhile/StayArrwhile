import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { call, ensureUser, login, signInAs } from './helpers'

// v0.3.2 (F25 phase 2): the before-and-after pictures of the title pages,
// with E2E_SHOTS_V032=<folder> (tools\media.ps1 -Shots took them for v0.3.2;
// it takes v0.3.3's now, and two picture specs in one run would change each
// other's world). Skipped in a normal run. The first test runs on the release
// before too (the "before" set), so it leans only on addresses both releases answer.
const out = process.env.E2E_SHOTS_V032
test.skip(!out, 'only when taking the v0.3.2 pictures (E2E_SHOTS_V032)')

const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
const longShow = 91020 // The Long Watch: 15 seasons and specials (the fake TMDB)

type Row = { id: number; title: string }

async function api<T>(page: Page, path: string): Promise<T> {
  const res = await page.request.get(`/api/v1${path}`)
  expect(res.ok(), `${path}: ${res.status()}`).toBe(true)
  return (await res.json()) as T
}

/** Opens a route and lets its pictures on screen arrive. */
export async function open(page: Page, path: string) {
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

/** The titles the pictures are of; The Long Watch is added for them. */
export async function subjects(page: Page) {
  type Films = { items: Array<Row & { state: string }> }
  // The library has hundreds of films: ask for these by name, then by state.
  const film = async (title: string, state: string) => {
    const named = await api<Films>(page, `/films?limit=20&search=${encodeURIComponent(title)}`)
    const hit = named.items.find((f) => f.title === title && f.state === state)
    if (hit) return hit
    const any = await api<Films>(page, `/films?limit=20&state=${state}`)
    expect(any.items.length, `a film that is ${state}`).toBeGreaterThan(0)
    return any.items[0]!
  }
  const series = await api<{ items: Row[] }>(page, '/series')
  const withCopy = await film('Glass Harbour', 'ondisk')
  const without = await film('Northlight', 'wanted')
  const mid = series.items.find((s) => s.title === 'Undertow') ?? series.items[0]!
  let long = series.items.find((s) => s.title === 'The Long Watch')
  if (!long) {
    const origin = new URL(page.url()).origin
    const res = await page.request.post('/api/v1/series', {
      headers: { Origin: origin, 'Content-Type': 'application/json' },
      // Not followed and not searched for: it is only here to be looked at.
      data: JSON.stringify({ tmdbId: longShow, monitored: false, monitor: 'none', search: false }),
    })
    expect(res.ok(), `add The Long Watch: ${res.status()} ${await res.text()}`).toBe(true)
    long = (await res.json()) as Row
  }
  return { withCopy, without, mid, long }
}

export async function removeLongShow(page: Page, id: number) {
  const origin = new URL(page.url()).origin
  await page.request.delete(`/api/v1/series/${id}?deleteFiles=false`, { headers: { Origin: origin } })
}

test('v0.3.2 pictures: the title pages', async ({ page, context }) => {
  test.setTimeout(600_000)
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
  mkdirSync(out!, { recursive: true })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await login(page)
  const s = await subjects(page)
  // The plan's list (docs/design/f25/plan.md, this release's first check), the
  // title that isn't in the library, and Films (for the Collections row).
  const routes: Array<[string, string]> = [
    ['film-with-copy', `/films/${s.withCopy.id}`],
    ['film-without-copy', `/films/${s.without.id}`],
    ['series-mid-season', `/series/${s.mid.id}`],
    ['series-long-running', `/series/${s.long.id}`],
    ['title-not-here', '/discover?title=film-812008'],
    ['films', '/films'],
  ]
  try {
    for (const [width, height] of [
      [1440, 1000],
      [1000, 900],
      [390, 844],
    ] as const) {
      await page.setViewportSize({ width, height })
      for (const [name, path] of routes) {
        // 1000 px is for the heroes (v0.3.0 found its hero bugs there).
        if (width === 1000 && name === 'films') continue
        await open(page, path)
        await page.screenshot({ path: join(out!, `${name}-${width}.png`) })
        if (width !== 1000 && name !== 'films') {
          await page.screenshot({ path: join(out!, `${name}-${width}-full.png`), fullPage: true })
        }
      }
    }
  } finally {
    await removeLongShow(page, s.long.id)
  }
})

// The pieces that are new in v0.3.2, so they have no "before": the Add
// dialog, what a member gets in its place, an open episode row, the copy
// panel before a file has been read, a person's page, a collection, a
// title opened over a row, and a hero on a bright backdrop.
test('v0.3.2 pictures: the new pieces', async ({ page, context, browser, baseURL }) => {
  test.setTimeout(600_000)
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
  mkdirSync(out!, { recursive: true })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await login(page)
  const shot = (name: string, p: Page = page) => p.screenshot({ path: join(out!, `${name}.png`) })
  const size = (width: number, p: Page = page) =>
    p.setViewportSize({ width, height: width < 600 ? 844 : 1000 })
  const lantern = [812021, 812022]
  const added: number[] = []
  for (const tmdbId of lantern) {
    const film = await call<{ id: number }>(page, 'POST', '/films', {
      tmdbId,
      monitored: true,
      search: false,
    })
    added.push(film.id)
  }
  // A member who may open Films and Series, and a kids account (within PG).
  const odile = await ensureUser(page, 'Odile', 'member')
  await call(page, 'PATCH', `/users/${odile.id}`, {
    pages: ['discover', 'requests', 'overview', 'films', 'series'],
    landingPage: 'overview',
  })
  const wilf = await ensureUser(page, 'Wilf', 'kids')
  await call(page, 'PATCH', `/users/${wilf.id}`, {
    pages: ['discover', 'requests', 'overview'],
    landingPage: 'overview',
    maxCertification: 'PG',
  })
  try {
    // Add with…, for a series the library doesn't have: a dialog on a
    // computer, a sheet on a phone.
    for (const width of [1440, 390]) {
      await size(width)
      await open(page, '/title/series/91001')
      const actions = page.locator(width < 640 ? '[data-title-bar]' : '[data-title-actions]')
      await actions.getByRole('button', { name: /^Add .* with…$/ }).click()
      await expect(page.getByRole('dialog', { name: /^Add / })).toBeVisible()
      await page.waitForTimeout(400)
      await shot(`add-with-${width}`)
      await page.keyboard.press('Escape')
    }
    // The same title for a member: Ask, and the seasons behind its arrow.
    const o = await signInAs(browser, baseURL, odile, { reducedMotion: 'reduce' })
    await open(o, '/title/series/91001')
    await shot('member-title-1440', o)
    await o
      .locator('[data-title-actions]')
      .getByRole('button', { name: /^Ask for .* with…$/ })
      .click()
    await expect(o.getByRole('dialog', { name: /^Ask for / })).toBeVisible()
    await o.waitForTimeout(400)
    await shot('member-ask-with-1440', o)
    await o.keyboard.press('Escape')
    // A film the library has, as a member sees it: the watching facts only.
    const s = await subjects(page)
    await open(o, `/films/${s.withCopy.id}`)
    await shot('member-film-with-copy-1440', o)
    await o.context().close()

    // An episode's row, open.
    await size(1440)
    await open(page, `/series/${s.mid.id}`)
    await page
      .getByRole('tablist', { name: 'Season' })
      .getByRole('tab', { name: /^Season 1\b/ })
      .click()
    const row = page.getByRole('tabpanel').locator('[data-episode]').filter({ hasText: 'Here' }).first()
    await row.getByRole('button').first().click()
    await row.scrollIntoViewIfNeeded()
    await page.waitForTimeout(400)
    await shot('episode-open-1440')
    await size(390)
    await row.scrollIntoViewIfNeeded()
    await page.waitForTimeout(400)
    await shot('episode-open-390')

    // The copy panel before the file has been read. The fakes always have
    // an ffprobe, so the title's answer is changed on its way to the page:
    // the facts are marked as the release name's, as they are without one.
    await size(1440)
    await page.route('**/api/v1/titles/film/*', async (route) => {
      const res = await route.fetch()
      const body = (await res.json()) as { copy?: Record<string, unknown> }
      if (body.copy) {
        Object.assign(body.copy, {
          factsFrom: 'name',
          probedAt: 0,
          hdr: [],
          audio: null,
          audioTracks: [],
          subtitles: [],
          languages: [],
          runtimeS: 0,
        })
      }
      await route.fulfill({ response: res, json: body })
    })
    await open(page, `/films/${s.withCopy.id}`)
    await page.locator('[data-copy-panel]').scrollIntoViewIfNeeded()
    await page.waitForTimeout(300)
    await shot('copy-from-the-release-name-1440')
    await page.unroute('**/api/v1/titles/film/*')

    // A person's page, as the owner and as a kids account.
    await open(page, '/person/7900001')
    await shot('person-owner-1440')
    const k = await signInAs(browser, baseURL, wilf, { reducedMotion: 'reduce' })
    await open(k, '/person/7900001')
    await shot('person-kids-1440', k)
    await k.context().close()

    // A collection: the row on Films, its list, and the banner on a film.
    await open(page, '/films')
    const row2 = page.getByRole('heading', { name: 'Collections', level: 2 })
    await expect(async () => {
      await page.reload()
      await expect(row2).toBeVisible({ timeout: 3_000 })
    }).toPass({ timeout: 60_000 })
    await row2.scrollIntoViewIfNeeded()
    await page.waitForTimeout(600)
    await shot('films-collections-1440')
    await open(page, '/collection/5003')
    await shot('collection-1440')
    await open(page, '/title/film/812021')
    await shot('film-in-a-collection-1440')
    await size(390)
    await open(page, '/collection/5003')
    await shot('collection-390')

    // A title opened over the row it came from.
    await size(1440)
    await open(page, '/discover')
    const poster = page.getByRole('list', { name: 'Trending this week' }).locator('a[data-poster]').nth(1)
    await poster.focus()
    await page.keyboard.press('Escape')
    await page.keyboard.press('Enter')
    await expect(page.getByRole('dialog')).toBeVisible()
    await page.waitForLoadState('networkidle')
    await page.waitForTimeout(600)
    await shot('title-over-row-1440')
    await page.keyboard.press('Escape')

    // A hero on a bright backdrop (Kestrel's is nearly white).
    for (const width of [1440, 1000, 390]) {
      await size(width)
      await open(page, '/title/film/812003')
      await shot(`hero-bright-${width}`)
    }
    // The 40-character title on a phone.
    await size(390)
    await open(page, '/title/film/812020')
    await shot('long-title-390')
  } finally {
    for (const id of added) await call(page, 'DELETE', `/films/${id}?deleteFiles=false`)
    const list = await api<{ items: Row[] }>(page, '/series')
    const long = list.items.find((x) => x.title === 'The Long Watch')
    if (long) await removeLongShow(page, long.id)
  }
})
