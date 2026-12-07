import { expect, test, type Locator, type Page } from '@playwright/test'
import { axe, call, ensureProfile, ensureUser, login, signInAs } from './helpers'

// v0.3.3 (F25 phase 3, docs/design/f25/plan.md): the owner's Home with Needs
// you under the hero and its fixes in place; one in-flight card, so the
// same download reads the same on Home, the status tray, Activity,
// Requests and its title's page; harbour words everywhere; and Activity's
// Table view with its sort in the address.
//
// Tinplate Coble (the fake TMDB's 812030) has one release, a sample, so
// its import is always held up. A member asks for it; the owner approves
// it from Home. With E2E_SHOTS_V033 set the held-up download is left for
// v033-shots.spec (which cleans it up); otherwise this spec does.
test.describe.configure({ mode: 'serial' })

const coble = { tmdbId: 812030, title: 'Tinplate Coble' }

type QueueItem = { id: number; status: string; state: string; itemTitle?: string; itemId: number }

async function queue(page: Page) {
  const res = await page.request.get('/api/v1/queue')
  expect(res.ok()).toBe(true)
  return ((await res.json()) as { items: QueueItem[] }).items
}

/** A flight's words where it is shown: its state, its pill and its line. */
async function flightWords(card: Locator) {
  await expect(card).toBeVisible()
  return {
    state: await card.getAttribute('data-flight'),
    pill: (await card.locator('.rounded-chip').first().innerText()).replace(/\s+/g, ' ').trim(),
    line: (await card.locator('.t-small').first().innerText()).trim(),
  }
}

test('Home: Needs you is under the hero, and a request is approved there', async ({
  page,
  browser,
  baseURL,
}) => {
  test.setTimeout(120_000)
  await login(page)
  // Pella requests with her first allowed profile, and one click approves
  // with it: a profile of this spec's own (v0.2.6's lesson in phase4.spec).
  // Without phase 2's 10k seed (the README's screens, E2E_MEDIA) the members'
  // profile is the fixture Radarr's HD-1080p, whose "No-RlsGroup" format
  // scores this release -10000, so nothing would be grabbed.
  const own = await ensureProfile(page, 'E2E films', 'Any')
  const pella = await ensureUser(page, 'Pella', 'member')
  await call(page, 'PATCH', `/users/${pella.id}`, {
    pages: ['discover', 'requests', 'overview', 'forecast'],
    landingPage: 'overview',
    autoApprove: false,
    allowedProfiles: [own.id],
  })
  const m = await signInAs(browser, baseURL, pella)
  try {
    const res = await m.request.post('/api/v1/requests', {
      headers: { Origin: new URL(m.url()).origin, 'Content-Type': 'application/json' },
      data: JSON.stringify({ kind: 'film', tmdbId: coble.tmdbId, source: 'web' }),
    })
    expect(res.status(), await res.text()).toBeLessThan(300)
  } finally {
    await m.context().close()
  }

  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/')
  const first = page.locator('main h2.t-section').first()
  await expect(first).toHaveText(/^Needs you/)
  const needs = page.getByRole('region', { name: /^Needs you/ })
  const card = needs.getByRole('article', { name: `Request for ${coble.title}` })
  await expect(card).toContainText('Asked by Pella')
  await expect(card).toContainText('E2E films')
  await axe(page, '/ with a request in Needs you')
  await card.getByRole('button', { name: `Approve: ${coble.title}` }).click()
  await expect(card.getByRole('status')).toContainText('Approved · looking for it now')
  await expect(page).toHaveURL(/\/$/)
})

test('one download reads the same on Home, the tray, Activity, Requests and its page', async ({ page }) => {
  test.setTimeout(180_000)
  await login(page)
  // The sample arrives and its import is held up.
  await expect(async () => {
    const q = await queue(page)
    const held = q.find((x) => x.itemTitle === coble.title && x.status === 'blocked')
    if (!held) {
      // Say where it stands, so a failure says why (its search's note).
      const t = (await (await page.request.get(`/api/v1/titles/film/${coble.tmdbId}`)).json()) as {
        state?: string
        searchNote?: string
        flight?: { state: string; reason?: string }
      }
      const mine = q.filter((x) => x.itemTitle === coble.title).map((x) => x.status)
      expect(
        held,
        `Tinplate Coble is held up (queue: ${mine.join(', ') || 'none'}; title: ${t.state}` +
          `${t.searchNote ? `, nothing grabbed: ${t.searchNote}` : ''}${t.flight ? `, ${t.flight.state}` : ''})`,
      ).toBeTruthy()
    }
  }).toPass({ timeout: 150_000 })

  await page.setViewportSize({ width: 1440, height: 1000 })
  const seen: Record<string, Awaited<ReturnType<typeof flightWords>>> = {}

  await page.goto('/')
  const board = page.getByRole('list', { name: 'Harbour board' })
  seen.home = await flightWords(board.locator('[data-flight]').filter({ hasText: coble.title }))

  await page.getByRole('button', { name: /^Status: / }).click()
  const tray = page.getByRole('dialog', { name: 'Status tray' })
  seen.tray = await flightWords(
    tray.getByRole('list', { name: 'At sea' }).locator('[data-flight]').filter({ hasText: coble.title }),
  )
  await axe(page, 'the status tray, open')
  await page.keyboard.press('Escape')

  await page.goto('/requests')
  const way = page.getByRole('region', { name: /^On their way/ })
  seen.requests = await flightWords(way.locator('[data-flight]').filter({ hasText: coble.title }))

  await page.goto(`/title/film/${coble.tmdbId}`)
  const stands = page.getByRole('region', { name: 'Where it stands' })
  seen.title = await flightWords(stands.locator('[data-flight]'))

  for (const [where, w] of Object.entries(seen)) {
    expect(w, where).toEqual({ state: 'delayed', pill: '▲ Delayed', line: 'Sample only' })
  }

  // Activity: it is in Needs you, saying the same thing, with its fixes.
  await page.goto('/activity')
  const fix = page
    .getByRole('region', { name: /^Needs you/ })
    .getByRole('article', { name: 'Sample only' })
    .filter({ hasText: coble.title })
  await expect(fix).toBeVisible()
  await expect(fix.getByRole('button').first()).toBeVisible()
  await axe(page, '/activity with a held-up import')
})

test('harbour words: no page says downloading, importing or stalled as a status', async ({ page }) => {
  await login(page)
  const film = (
    await call<{ items: Array<{ id: number }> }>(
      page,
      'GET',
      `/films?limit=5&search=${encodeURIComponent(coble.title)}`,
    )
  ).items[0]
  for (const path of ['/', '/activity', '/activity?view=table', '/requests', `/title/film/${coble.tmdbId}`]) {
    await page.goto(path)
    await page.waitForLoadState('networkidle')
    const text = await page.locator('main').innerText()
    // Release names are a machine's words; leave out the cells that show them.
    const said = text
      .split('\n')
      .filter((l) => !/[._-](\d{3,4}p|WEB|BluRay|x26[45]|H\.26[45])\b/i.test(l))
      .join('\n')
    expect(said, path).not.toMatch(/\b(downloading|importing|stalled)\b/i)
  }
  expect(film, 'Tinplate Coble is in the library').toBeTruthy()
})

test('Activity: Cards or Table, and the table keeps its sort in the address', async ({ page }) => {
  await login(page)
  await page.goto('/activity')
  await expect(page.getByRole('heading', { name: 'Activity', level: 1 })).toBeVisible()
  // Needs you comes first.
  await expect(page.locator('main h2').first()).toHaveText(/^Needs you/)
  await page
    .getByRole('navigation', { name: 'Show the queue as' })
    .getByRole('link', { name: 'Table' })
    .click()
  await expect(page).toHaveURL(/view=table/)
  const table = page.getByRole('table', { name: 'Queue' })
  await expect(table.getByRole('columnheader', { name: /^Where it is/ })).toBeVisible()
  await table.getByRole('button', { name: /^Score/ }).click()
  await expect(page).toHaveURL(/qsort=score&qdir=asc/)
  await page.reload()
  await expect(
    page.getByRole('table', { name: 'Queue' }).getByRole('columnheader', { name: /^Score/ }),
  ).toHaveAttribute('aria-sort', 'ascending')
  await expect(page.getByRole('table', { name: 'Recent history' })).toBeVisible()
  await axe(page, '/activity (table)')
  await page
    .getByRole('navigation', { name: 'Show the queue as' })
    .getByRole('link', { name: 'Cards' })
    .click()
  await expect(page).not.toHaveURL(/view=table/)
})

test.afterAll(async ({ browser, baseURL }) => {
  if (process.env.E2E_SHOTS_V033) return // v033-shots.spec uses it, then cleans it up
  const ctx = await browser.newContext({ baseURL })
  const page = await ctx.newPage()
  await login(page)
  for (const q of await queue(page)) {
    if (q.itemTitle === coble.title) await call(page, 'DELETE', `/queue/${q.id}?removeFromClient=true`)
  }
  await ctx.close()
})
