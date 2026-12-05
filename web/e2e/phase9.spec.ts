import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Locator, type Page } from '@playwright/test'
import { spawn, spawnSync, type ChildProcess } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdirSync, mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { login } from './helpers'

// Phase 9: System (backups, restore, logs, dials), storm snooze, axe-core
// clean on every route, and a keyboard-only run of setup → add → approve →
// settings on a fresh server of its own.
test.describe.configure({ mode: 'serial' })

const external = !!process.env.E2E_BASE_URL

/** axe with WCAG 2.2 AA tags: every violation fails, whatever its impact. */
async function axeClean(page: Page, label: string) {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.waitForTimeout(80)
  const res = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    .analyze()
  const all = res.violations.map(
    (v) =>
      `${v.id} (${v.impact}): ${v.nodes
        .slice(0, 4)
        .map((n) => `${n.target.join(' ')} — ${n.failureSummary ?? ''}`)
        .join(' | ')}`,
  )
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  expect(all, `axe on ${label}`).toEqual([])
}

async function api<T>(page: Page, path: string): Promise<T> {
  const res = await page.request.get(`/api/v1${path}`)
  expect(res.status(), path).toBe(200)
  return (await res.json()) as T
}

test('System: dials are spoken, back up now, restore with a safety backup, logs', async ({ page }) => {
  test.setTimeout(180_000)
  await login(page)
  await page.goto('/system')
  await expect(page.getByRole('heading', { name: 'System', level: 1 })).toBeVisible()
  // v0.3.3: the resources are readings in words; dials stay only where
  // something is measured against a limit (Home's pressure and disk).
  const resources = page.getByRole('region', { name: /^Resources/ })
  for (const name of ['CPU', 'Memory', 'Database', 'Job queue']) {
    await expect(resources.getByText(name, { exact: true })).toBeVisible()
  }
  await expect(page.getByRole('meter')).toHaveCount(0)
  // Health checks come first.
  await expect(page.locator('main h2').first()).toHaveText('Health checks')
  await expect(page.getByRole('heading', { name: 'Health checks' })).toBeVisible()
  await expect(page.getByText('Root folders', { exact: true })).toBeVisible({ timeout: 20_000 })
  await axeClean(page, '/system')

  // Back up now: a manual backup appears in the table.
  await page.getByRole('button', { name: 'Back up now' }).click()
  await expect(page.getByText('● Written: it’s first in the Backups list')).toBeVisible({ timeout: 30_000 })
  const table = page.getByRole('region', { name: 'Backups' })
  await expect(table.getByText('Manual').first()).toBeVisible()
  const restoreBtn = table.getByRole('button', { name: /^Restore backup from / }).first()
  await expect(table.getByRole('link', { name: /^Download backup from / }).first()).toHaveAttribute(
    'href',
    /\/api\/v1\/system\/backups\/stayarrwhile-\d{8}-\d{6}-manual(-\d+)?\.zip\/download$/,
  )

  // The logs viewer filters by level and searches.
  const logs = page.getByRole('region', { name: /Log lines/ })
  await page.getByRole('button', { name: /^Warnings/ }).click()
  await expect(page.getByRole('button', { name: /^Warnings/ })).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('button', { name: /^All/ }).click()
  // e2e servers record warnings and up; the fixture clock's start-up warning is one.
  await page.getByLabel('Search logs').fill('development clock')
  await expect(logs.getByText(/development clock in use/).first()).toBeVisible({ timeout: 15_000 })
  await page.getByLabel('Search logs').fill('')

  // Restore: a confirmation, a safety backup first, a restart, and the
  // install comes back with the backup's data (this session included).
  await restoreBtn.click()
  const dlg = page.getByRole('alertdialog', { name: /Restore the backup from/ })
  await expect(dlg).toBeVisible()
  await axeClean(page, '/system restore dialog')
  const go = dlg.getByRole('button', { name: 'Restore and restart' })
  await expect(go).toHaveAttribute('aria-disabled', 'true')
  await dlg.getByLabel('I understand everything here is replaced by this backup').check()
  await go.click()
  await expect(page.getByRole('alertdialog', { name: 'Restarting' })).toBeVisible()
  await expect(page.getByText(/Safety backup first: stayarrwhile-.*-safety\.zip/)).toBeVisible()
  await expect(page).toHaveURL(/\/$/, { timeout: 90_000 })
  await login(page)
  const health = await api<Array<{ id: string; title: string }>>(page, '/system/health')
  expect(health.map((c) => c.id)).toContain('restored')
  const list = await api<{ items: Array<{ kind: string }> }>(page, '/system/backups')
  expect(list.items.map((b) => b.kind)).toEqual(expect.arrayContaining(['manual', 'safety']))
})

test('storm warnings: snooze, then show it again', async ({ page }) => {
  await login(page)
  await page.goto('/forecast')
  const card = page.getByRole('article').filter({ hasText: '▲ Storm warning' }).first()
  await expect(card).toBeVisible()
  await card.getByRole('button', { name: /Snooze or dismiss/ }).click()
  await axeClean(page, '/forecast snooze menu')
  await page.getByRole('menuitem', { name: 'Snooze a day' }).click()
  const snoozed = page.getByRole('article').filter({ hasText: '○ Snoozed' }).first()
  await expect(snoozed).toBeVisible()
  await expect(snoozed.getByRole('status')).toContainText(/Back on .* if it still applies/)
  await snoozed.getByRole('button', { name: 'Show it again' }).click()
  await expect(page.getByRole('article').filter({ hasText: '○ Snoozed' })).toHaveCount(0)
})

test('axe-core is clean on every route (WCAG 2.2 AA, any impact)', async ({ page, browser, baseURL }) => {
  test.setTimeout(300_000)
  await login(page)
  const films = await api<{ items: Array<{ id: number }> }>(page, '/films?limit=1&sort=added')
  const series = await api<{ items: Array<{ id: number }> }>(page, '/series')
  const artists = await api<Array<{ id: number }>>(page, '/music/artists')
  const users = await api<Array<{ id: number; role: string }>>(page, '/users')
  const routes = [
    '/',
    '/films',
    `/films/${films.items[0]!.id}`,
    '/series',
    `/series/${series.items[0]!.id}`,
    '/music',
    ...(artists.length ? [`/music/${artists[0]!.id}`] : []),
    '/forecast',
    '/activity',
    '/requests',
    '/ask',
    '/discover',
    '/account',
    '/indexers',
    '/profiles',
    '/settings/profiles',
    '/settings/general',
    '/settings/media',
    '/settings/connections',
    '/settings/indexers',
    '/settings/notifications',
    '/settings/users',
    `/settings/users/${users.find((u) => u.role !== 'owner')?.id ?? users[0]!.id}`,
    '/settings/subtitles',
    '/system',
    '/import',
  ]
  for (const r of routes) {
    await page.goto(r)
    await expect(page.locator('main, [role="main"]').first()).toBeVisible()
    await page.waitForLoadState('networkidle').catch(() => {})
    await axeClean(page, r)
  }
  // A household member's view and the phone layout.
  await page.setViewportSize({ width: 390, height: 844 })
  for (const r of ['/', '/films', '/system', '/requests']) {
    await page.goto(r)
    await page.waitForLoadState('networkidle').catch(() => {})
    await axeClean(page, `${r} at 390 px`)
  }
  // Signed out: the sign-in page.
  const ctx = await browser.newContext({ baseURL })
  const anon = await ctx.newPage()
  await anon.goto('/login')
  await axeClean(anon, '/login')
  await ctx.close()
})

// ---- keyboard only --------------------------------------------------

/** Presses Tab until target has focus; fails if it can't be reached. */
async function tabTo(page: Page, target: Locator, max = 250) {
  await expect(target).toBeVisible()
  for (let i = 0; i < max; i++) {
    if (await target.evaluate((el) => el === document.activeElement).catch(() => false)) return
    await page.keyboard.press('Tab')
  }
  throw new Error(`Tab never reached ${target.toString()}`)
}

async function typeInto(page: Page, field: Locator, text: string) {
  await tabTo(page, field)
  await page.keyboard.press('Control+a')
  await page.keyboard.type(text)
}

async function activate(page: Page, target: Locator, key = 'Enter') {
  await tabTo(page, target)
  await page.keyboard.press(key)
}

let server: ChildProcess | undefined

test.afterAll(() => {
  server?.kill()
})

test('keyboard only: setup → add → approve → settings', async ({ browser }) => {
  test.skip(external, 'runs its own fresh server; the image is covered by the rest of the suite')
  test.setTimeout(300_000)
  const dir = mkdtempSync(join(tmpdir(), 'stayarr-e2e-kbd-'))
  mkdirSync(join(dir, 'media'), { recursive: true })
  const port = 6399
  // On this lane's own address, with this lane's fakes (e2e/lanes.ts).
  const host = process.env.E2E_LANE_HOST ?? '127.0.0.1'
  const fakes = process.env.E2E_FAKES_HOST ?? '127.0.0.1'
  const base = `http://${host}:${port}`
  // A binary, not `go run` (killing that would leave its child running):
  // the one e2e/global-setup.ts built, or one of its own.
  let bin = process.env.E2E_BIN ?? ''
  if (!bin) {
    bin = join(dir, process.platform === 'win32' ? 'stayarrwhile.exe' : 'stayarrwhile')
    const built = spawnSync('go', ['build', '-tags', 'webembed', '-o', bin, './cmd/stayarrwhile'], {
      cwd: '..',
      stdio: 'inherit',
    })
    expect(built.status, 'go build').toBe(0)
  }
  server = spawn(bin, [], {
    cwd: '..',
    stdio: 'ignore',
    env: {
      ...process.env,
      STAYARR_CONFIG: dir,
      STAYARR_MEDIA: join(dir, 'media'),
      STAYARR_PORT: String(port),
      STAYARR_BIND: host,
      STAYARR_LOG_LEVEL: 'warn',
      STAYARR_TMDB_URL: `http://${fakes}:7701/3`,
      STAYARR_TMDB_IMAGE_URL: `http://${fakes}:7702`,
      STAYARR_PLEX_TV_URL: `http://${fakes}:7721`,
      STAYARR_PLEX_DISCOVER_URL: `http://${fakes}:7721`,
      STAYARR_PLEX_AUTH_URL: `http://${fakes}:7721/auth`,
      STAYARR_PLEX_WEB_URL: `http://${fakes}:7721/web`,
      STAYARR_OPENSUBTITLES_URL: `http://${fakes}:7723/api/v1`,
      STAYARR_MUSICBRAINZ_URL: `http://${fakes}:7727`,
      STAYARR_COVERART_URL: `http://${fakes}:7728`,
      TZ: 'Europe/London',
      STAYARR_DEV: '1',
      STAYARR_FAKE_NOW: process.env.E2E_FIXTURE_NOW ?? '2026-11-20T10:58:00Z',
    },
  })
  await expect(async () => {
    const r = await fetch(`${base}/api/v1/health`)
    expect(r.ok).toBe(true)
  }).toPass({ timeout: 180_000 })

  const ctx = await browser.newContext({ baseURL: base })
  const page = await ctx.newPage()
  const pass = `kbd-${randomBytes(9).toString('hex')}`

  // 1. Setup, by keyboard.
  await page.goto('/setup')
  const shots = process.env.E2E_SCREENSHOTS
  if (shots) await page.screenshot({ path: join(shots, 'D2Setup.png'), fullPage: true })
  await typeInto(page, page.getByLabel('Display name'), 'H')
  await typeInto(page, page.getByLabel('Password', { exact: true }), pass)
  await typeInto(page, page.getByLabel('Repeat password'), pass)
  await activate(page, page.getByRole('button', { name: 'Create account & continue' }))
  await expect(page.getByRole('heading', { name: 'Where it plays' })).toBeVisible()
  await activate(page, page.getByRole('button', { name: 'Continue' }))
  await expect(page.getByRole('heading', { name: 'How it arrives' })).toBeVisible()
  await activate(page, page.getByRole('button', { name: 'Continue' }))
  await expect(page.getByRole('heading', { name: 'What comes with you' })).toBeVisible()
  await activate(page, page.getByRole('button', { name: 'Decide later' }))
  await expect(page.getByRole('heading', { name: 'Where it lives' })).toBeVisible()
  await activate(page, page.getByRole('button', { name: 'Save & continue' }))
  const create = page.getByRole('button', { name: 'Create missing folders' })
  await expect(create.or(page.getByRole('heading', { name: 'Fair weather ahead' }))).toBeVisible()
  if (await create.isVisible()) await activate(page, create)
  await expect(page.getByRole('heading', { name: 'Fair weather ahead' })).toBeVisible()
  await activate(page, page.getByRole('button', { name: 'Open an empty library' }))
  await expect(page.getByRole('heading', { name: 'Clear skies' })).toBeVisible()
  if (shots) await page.screenshot({ path: join(shots, 'D2Empty.png'), fullPage: true })

  // The TMDB key (Settings · General), so films can be added.
  await page.goto('/settings/general')
  await typeInto(page, page.getByLabel('TMDB API key'), 'fake-tmdb-key-0000000000000000')
  await page.keyboard.press('Enter')
  await expect(page.getByText('TMDB connected')).toBeVisible()

  // 2. Add a film from ⌘K.
  await page.keyboard.press('Control+k')
  const palette = page.getByRole('dialog', { name: 'Search, add or run a command' })
  await expect(palette).toBeVisible()
  await page.keyboard.type('Halcyon Road')
  const option = palette.getByRole('option', { name: /Halcyon Road.*Not in library/ })
  await expect(option).toBeVisible()
  for (let i = 0; i < 20 && (await option.getAttribute('aria-selected')) !== 'true'; i++) {
    await page.keyboard.press('ArrowDown')
  }
  await page.keyboard.press('Enter')
  await activate(page, palette.getByRole('button', { name: 'Add Halcyon Road', exact: true }))
  await expect(page).toHaveURL(/\/title\/film\/\d+$/)
  await expect(page.getByRole('heading', { name: 'Halcyon Road', level: 1 })).toBeVisible()

  // 3. A household member asks for something; the owner approves it.
  // (People has Invite since v0.3.3; it was on Requests.)
  await page.goto('/settings/users')
  await activate(page, page.getByRole('button', { name: 'Invite user' }))
  const dlg = page.getByRole('dialog', { name: 'Invite someone' })
  const memberPass = `kbd-m-${randomBytes(9).toString('hex')}`
  await typeInto(page, dlg.getByLabel('Name', { exact: true }), 'Nell')
  await typeInto(page, dlg.getByLabel('Username', { exact: true }), 'nell')
  await typeInto(page, dlg.getByLabel('Password', { exact: true }), memberPass)
  await activate(page, dlg.getByRole('button', { name: 'Invite' }))
  await expect(page.getByRole('heading', { name: 'Nell', level: 1 })).toBeVisible()
  const nell = await browser.newContext({ baseURL: base })
  const nellPage = await nell.newPage()
  await nellPage.goto('/login')
  await nellPage.getByLabel('Username').fill('nell')
  await nellPage.getByLabel('Password').fill(memberPass)
  await nellPage.getByRole('button', { name: 'Sign in', exact: true }).click()
  // v0.3.0: everyone lands on Home.
  await expect(nellPage).toHaveURL(/^https?:\/\/[^/]+\/$/)
  const asked = await nellPage.request.post('/api/v1/requests', {
    data: { kind: 'film', tmdbId: 812008 },
    headers: { Origin: base },
  })
  expect(asked.status()).toBeLessThan(300)
  await nell.close()
  await page.goto('/requests')
  const card = page.getByRole('article', { name: 'Request for Fathom' })
  await expect(card).toContainText('Asked by Nell')
  await activate(page, card.getByRole('button', { name: 'Approve: Fathom' }))
  await expect(card).toContainText(/Approved/i)

  // 4. Settings: switch the 12-hour clock on with Space and save with Enter.
  await page.goto('/settings/general')
  const clock = page.getByRole('switch', { name: /24-hour clock/ })
  await expect(clock).toHaveAttribute('aria-checked', 'true')
  await activate(page, clock, 'Space')
  await expect(clock).toHaveAttribute('aria-checked', 'false')
  await activate(page, page.getByRole('button', { name: 'Save settings' }))
  await expect(page.getByText(/Saved [0-9]+:[0-9]+/)).toBeVisible()
  await page.reload()
  await expect(page.getByRole('switch', { name: /24-hour clock/ })).toHaveAttribute('aria-checked', 'false')
  await ctx.close()
})

// Design review aid (phase 9): with E2E_SCREENSHOTS=<folder>, saves a
// full-page screenshot of every reference screen's route at 1440 px (and
// the phone view at 390 px) on the suite's fixture data, to compare with
// the references (tools/design-viewer). Skipped otherwise.
test('design review screenshots', async ({ page }) => {
  const out = process.env.E2E_SCREENSHOTS
  test.skip(!out, 'set E2E_SCREENSHOTS to a folder')
  test.setTimeout(300_000)
  await login(page)
  const films = await api<{ items: Array<{ id: number; title: string }> }>(
    page,
    '/films?limit=200&sort=title',
  )
  const series = await api<{ items: Array<{ id: number; title: string }> }>(page, '/series')
  const artists = await api<Array<{ id: number; name: string }>>(page, '/music/artists')
  const users = await api<Array<{ id: number; role: string; displayName?: string }>>(page, '/users')
  const film = films.items.find((f) => f.title === 'Northlight') ?? films.items[0]!
  const show = series.items.find((s) => s.title === 'Undertow') ?? series.items[0]!
  const artist = artists.find((a) => a.name === 'The Northern Arc') ?? artists[0]!
  const member = users.find((u) => u.role !== 'owner') ?? users[0]!
  const shots: Array<[string, string]> = [
    ['D2Overview', '/'],
    ['D2Films', '/films'],
    ['D2Film', `/films/${film.id}`],
    ['D2Series', `/series/${show.id}`],
    ['D2Artist', `/music/${artist.id}`],
    ['D2Forecast', '/forecast'],
    ['D2Activity', '/activity'],
    ['D2Requests', '/requests'],
    ['D2Indexers', '/indexers'],
    ['D2Profiles', '/profiles'],
    ['D2Settings', '/settings/media'],
    ['D2Connections', '/settings/connections'],
    ['D2Notifications', '/settings/notifications'],
    ['D2User', `/settings/users/${member.id}`],
    ['D2General', '/settings/general'],
    ['D2System', '/system'],
    ['D2Import', '/import'],
  ]
  for (const [name, path] of shots) {
    await page.goto(path)
    await page.waitForLoadState('networkidle').catch(() => {})
    await page.waitForTimeout(400)
    await page.screenshot({ path: join(out!, `${name}.png`) })
  }
  await page.goto('/')
  await page.keyboard.press('Control+k')
  await page.keyboard.type('Halcyon')
  await page.waitForTimeout(800)
  await page.screenshot({ path: join(out!, 'D2Search.png') })
  await page.keyboard.press('Escape')
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/')
  await page.waitForLoadState('networkidle').catch(() => {})
  await page.screenshot({ path: join(out!, 'D2Phone.png'), fullPage: true })
})
