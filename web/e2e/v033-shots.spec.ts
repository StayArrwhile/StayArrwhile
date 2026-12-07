import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { call, ensureUser, login, signInAs } from './helpers'

// v0.3.3 (F25 phase 3): the before-and-after pictures of the owner's Home,
// Activity, Requests, the bridge's pages, Coming up and an artist, with
// E2E_SHOTS_V033=<folder> (tools\media.ps1 -Shots took them for v0.3.3; it takes v0.4.0's now). Skipped in a normal
// run. The first test runs on the release before too (the "before" set),
// so it leans only on addresses both releases answer.
const out = process.env.E2E_SHOTS_V033
test.skip(!out, 'only when taking the v0.3.3 pictures (E2E_SHOTS_V033)')

const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i

type QueueItem = { id: number; status: string; itemTitle?: string; title: string }
type Artist = { id: number; name: string }
type AlbumCard = { id: number; title: string }

/** Opens a route and lets its pictures on screen arrive (as in v032-shots). */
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

async function get<T>(page: Page, path: string): Promise<T> {
  const res = await page.request.get(`/api/v1${path}`)
  expect(res.ok(), `${path}: ${res.status()}`).toBe(true)
  return (await res.json()) as T
}

/**
 * A stuck import for Needs you: The Northern Arc's discography pack, taken
 * with Override for Glass Weather, holds no audio, so its import is held
 * up. (phase8.spec has already grabbed, blocked and removed Glass
 * Weather's own [FLAC] release, and a removed release can't be grabbed
 * again: field notes item 69.) Already there from an earlier run of this
 * test: left as it is.
 */
export async function stuckImport(page: Page) {
  const blocked = async () =>
    (await get<{ items: QueueItem[] }>(page, '/queue')).items.filter((q) => q.status === 'blocked')
  if ((await blocked()).length > 0) return
  const artists = await get<Artist[]>(page, '/music/artists')
  const arc = artists.find((a) => a.name === 'The Northern Arc')
  expect(arc, 'The Northern Arc is in the library').toBeTruthy()
  await page.goto(`/music/${arc!.id}`)
  await page
    .locator('section[aria-labelledby="alb-h"]')
    .getByRole('button')
    .filter({ hasText: 'Glass Weather' })
    .click()
  await page
    .getByRole('region', { name: 'Selected album' })
    .getByRole('button', { name: 'Manual search' })
    .click()
  const table = page.getByRole('region', { name: 'Releases' })
  await table
    .getByRole('button', { name: /^Override: The Northern Arc - Discography 2016-2024 \(.*\) \[FLAC\]$/ })
    .click({ timeout: 30_000 })
  await expect(async () => expect((await blocked()).length).toBeGreaterThan(0)).toPass({ timeout: 120_000 })
}

/**
 * A request waiting for a yes: Pella (an account of this spec's own, not
 * approved at once) asks for the first film of these the library hasn't got.
 */
export async function pendingRequest(
  page: Page,
  browser: import('@playwright/test').Browser,
  baseURL?: string,
) {
  const pella = await ensureUser(page, 'Pella', 'member')
  await call(page, 'PATCH', `/users/${pella.id}`, {
    pages: ['discover', 'requests', 'overview', 'forecast'],
    landingPage: 'overview',
    autoApprove: false,
  })
  const list = await get<{ requests: Array<{ status: string }> }>(page, '/requests?group=pending')
  const m = await signInAs(browser, baseURL, pella, { reducedMotion: 'reduce' })
  if (list.requests.length === 0) {
    const origin = new URL(m.url()).origin
    for (const tmdbId of [812009, 812012, 812014, 812016, 812018]) {
      const res = await m.request.post('/api/v1/requests', {
        headers: { Origin: origin, 'Content-Type': 'application/json' },
        data: JSON.stringify({ kind: 'film', tmdbId, source: 'web' }),
      })
      if (res.ok()) break
    }
  }
  return { member: m, pella }
}

test('v0.3.3 pictures: Home, Activity, Requests and the bridge', async ({
  page,
  context,
  browser,
  baseURL,
}) => {
  test.setTimeout(900_000)
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
  mkdirSync(out!, { recursive: true })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await login(page)
  await stuckImport(page)
  const { member, pella } = await pendingRequest(page, browser, baseURL)
  const artists = await get<Artist[]>(page, '/music/artists')
  const arc = artists.find((a) => a.name === 'The Northern Arc')!
  const detail = await get<{ albums: AlbumCard[] }>(page, `/music/artists/${arc.id}`)
  const album = detail.albums.find((a) => a.title === 'Tidewater') ?? detail.albums[0]!
  const users = await get<Array<{ id: number; displayName: string }>>(page, '/users')
  const sam = users.find((u) => u.displayName === 'Sam') ?? users[0]!

  // docs/design/f25/plan.md, this release's first check, and the reviewer's list.
  const hero = new Set(['home', 'artist', 'album'])
  const routes: Array<[string, string]> = [
    ['home', '/'],
    ['activity', '/activity'],
    ['requests', '/requests'],
    ['indexers', '/indexers'],
    ['indexer-settings', '/settings/indexers'],
    ['profiles', '/profiles'],
    ['settings-general', '/settings/general'],
    ['settings-files-and-naming', '/settings/media'],
    ['settings-connections', '/settings/connections'],
    ['settings-notifications', '/settings/notifications'],
    ['settings-people', '/settings/users'],
    ['settings-person', `/settings/users/${sam.id}`],
    ['system', '/system'],
    ['coming-up', '/forecast'],
    ['artist', `/music/${arc.id}`],
    ['album', `/music/${arc.id}?album=${album.id}`],
  ]
  try {
    for (const [width, height] of [
      [1440, 1000],
      [1000, 900],
      [390, 844],
    ] as const) {
      await page.setViewportSize({ width, height })
      await member.setViewportSize({ width, height })
      for (const [name, path] of routes) {
        // 1000 px is for the heroes (v0.3.0 found its hero bugs there).
        if (width === 1000 && !hero.has(name)) continue
        await open(page, path)
        await page.screenshot({ path: join(out!, `${name}-${width}.png`) })
        if (width !== 1000) {
          await page.screenshot({ path: join(out!, `${name}-${width}-full.png`), fullPage: true })
        }
      }
      if (width !== 1000) {
        // Requests and Home as a member sees them.
        for (const [name, path] of [
          ['member-requests', '/requests'],
          ['member-home', '/'],
        ] as const) {
          await open(member, path)
          await member.screenshot({ path: join(out!, `${name}-${width}.png`) })
          await member.screenshot({ path: join(out!, `${name}-${width}-full.png`), fullPage: true })
        }
      }
    }
  } finally {
    await member.context().close()
    void pella
  }
})

// The pieces that are new in v0.3.3, so they have no "before": the status
// tray open, one download in the five places it shows, "Approve with…",
// the Add indexer picker (empty, filtered, a cookie site, a site behind a
// browser challenge) and a failed test, and a settings page with a field
// that won't save. Nothing is saved. Tinplate Coble's held-up download is
// the one v033-flights.spec left for these pictures; this test removes it.
test('v0.3.3 pictures: the new pieces', async ({ page, context, browser, baseURL }) => {
  test.setTimeout(600_000)
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
  mkdirSync(out!, { recursive: true })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await login(page)
  const shot = (name: string) => page.screenshot({ path: join(out!, `${name}.png`) })
  const piece = (name: string) => join(out!, `${name}.png`)
  const coble = 'Tinplate Coble'
  const tray = page.getByRole('dialog', { name: 'Status tray' })
  try {
    // The tray, open (a computer's top bar: a phone has no status chip).
    await page.setViewportSize({ width: 1440, height: 1000 })
    await open(page, '/')
    await page.getByRole('button', { name: /^Status: / }).click()
    await expect(tray).toBeVisible()
    await page.waitForTimeout(400)
    await shot('tray-open-1440')
    await page.keyboard.press('Escape')
    await expect(tray).toBeHidden()

    // One download, five places: the same card and words.
    await open(page, '/')
    await page
      .getByRole('list', { name: 'Harbour board' })
      .locator('[data-flight]')
      .filter({ hasText: coble })
      .screenshot({ path: piece('one-download-1-home') })
    await page.getByRole('button', { name: /^Status: / }).click()
    await tray
      .getByRole('list', { name: 'At sea' })
      .locator('[data-flight]')
      .filter({ hasText: coble })
      .screenshot({ path: piece('one-download-2-tray') })
    await page.keyboard.press('Escape')
    await open(page, '/activity')
    await page
      .getByRole('region', { name: /^Needs you/ })
      .getByRole('article', { name: 'Sample only' })
      .filter({ hasText: coble })
      .screenshot({ path: piece('one-download-3-activity') })
    await open(page, '/requests')
    await page
      .getByRole('region', { name: /^On their way/ })
      .locator('[data-flight]')
      .filter({ hasText: coble })
      .screenshot({ path: piece('one-download-4-requests') })
    await open(page, '/title/film/812030')
    await page
      .getByRole('region', { name: 'Where it stands' })
      .screenshot({ path: piece('one-download-5-title') })

    // Approve ▾: "Approve with…", the Add dialog with the note.
    const { member } = await pendingRequest(page, browser, baseURL)
    await member.context().close()
    await open(page, '/requests')
    await page
      .getByRole('button', { name: /^Approve .+ with…$/ })
      .first()
      .click()
    const approve = page.getByRole('dialog', { name: /^Approve / })
    await expect(approve).toBeVisible()
    await page.waitForTimeout(400)
    await shot('approve-with-1440')
    await page.keyboard.press('Escape')
    await expect(approve).toBeHidden()

    // The Add indexer picker: empty, filtered, a cookie site, a challenge site.
    await open(page, '/indexers')
    await page.getByRole('button', { name: 'Add indexer' }).click()
    const add = page.getByRole('dialog', { name: 'Add indexer' })
    const box = add.getByRole('combobox', { name: 'Find a site' })
    await expect(box).toBeFocused()
    await page.waitForTimeout(400)
    await shot('picker-empty-1440')
    await add.getByRole('group', { name: 'What it has' }).getByRole('button', { name: 'TV' }).click()
    await box.fill('tor')
    await page.waitForTimeout(300)
    await shot('picker-filtered-1440')
    // Back to every site (the Clear button is only there when nothing matches).
    await add.getByRole('group', { name: 'What it has' }).getByRole('button', { name: 'TV' }).click()
    await box.fill('')
    const pick = async (search: string, option: string) => {
      await box.fill(search)
      await add.getByRole('option', { name: option, exact: true }).first().click()
      await expect(add.getByRole('heading', { level: 3 }).first()).toBeVisible()
      await page.waitForTimeout(400)
    }
    await pick('Pier', 'Pier needs Cookie')
    await shot('picker-cookie-site-1440')

    // A failed test: Pier at a closed port on this machine. Not saved.
    await add.getByRole('radio', { name: 'Another address' }).check()
    await add.getByLabel('Site address', { exact: true }).fill('http://127.0.0.1:1')
    await add.getByLabel('Name', { exact: true }).fill('Item 62 picture')
    await add.getByLabel('Cookie', { exact: true }).fill('uid=7; pass=abc123')
    await add.getByRole('button', { name: 'Test and save' }).click()
    const alert = add.getByRole('alert')
    await expect(alert.getByRole('heading', { name: "Couldn't reach the site" })).toBeVisible({
      timeout: 40_000,
    })
    await alert.scrollIntoViewIfNeeded()
    await page.waitForTimeout(300)
    await shot('indexer-test-failed-1440')
    await page.keyboard.press('Escape')
    await expect(add).toBeHidden()

    await page.getByRole('button', { name: 'Add indexer' }).click()
    await expect(box).toBeFocused()
    await pick('ext.to', 'EXT needs FlareSolverr')
    await shot('picker-challenge-site-1440')
    await page.keyboard.press('Escape')
    await page.keyboard.press('Escape')
    await expect(add).toBeHidden()

    // A settings page with a field that won't save, then the edit discarded.
    await open(page, '/settings/general')
    const url = page.getByLabel('Public URL', { exact: true })
    await url.fill('stayarr.home.lan')
    await page.getByRole('button', { name: 'Save settings' }).click()
    await expect(page.getByText(/Use a full address starting with http/).first()).toBeVisible()
    await url.scrollIntoViewIfNeeded()
    await page.mouse.move(0, 0)
    await page.waitForTimeout(300)
    await shot('settings-invalid-1440')
    await page.getByRole('button', { name: 'Discard changes' }).click()
  } finally {
    for (const q of (await get<{ items: QueueItem[] }>(page, '/queue')).items) {
      if (q.itemTitle === coble) await call(page, 'DELETE', `/queue/${q.id}?removeFromClient=true`)
    }
    for (const ix of await get<Array<{ id: number; name: string }>>(page, '/indexers')) {
      if (ix.name === 'Item 62 picture') await call(page, 'DELETE', `/indexers/${ix.id}`)
    }
  }
})
