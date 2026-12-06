import { expect, test, type Browser, type Page } from '@playwright/test'
import { mkdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { login } from './helpers'
import { layoutProblems, type LayoutReport } from './layout'

// v0.2.4, the phone pass: every route at phone width has no sideways
// scroll, no two controls on top of each other, and 44 px targets. Runs
// after the phase specs (the file name sorts after v022), so the library,
// the household and the requests are the suite's fixture data.

const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
test.beforeEach(async ({ context }) => {
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
})

const ruthPassword = 'a long local password for ruth'

async function api<T>(page: Page, path: string): Promise<T> {
  const res = await page.request.get(`/api/v1${path}`)
  expect(res.ok(), `${path}: ${res.status()}`).toBe(true)
  return (await res.json()) as T
}

/** Every route the owner can open, with real ids from the fixture library. */
async function ownerRoutes(page: Page): Promise<string[]> {
  const films = await api<{ items: Array<{ id: number; title: string }> }>(
    page,
    '/films?limit=50&sort=title&search=Northlight',
  )
  const series = await api<{ items: Array<{ id: number; title: string }> }>(page, '/series')
  const artists = await api<Array<{ id: number; name: string }>>(page, '/music/artists')
  const users = await api<Array<{ id: number; role: string }>>(page, '/users')
  const film = films.items.find((f) => f.title === 'Northlight') ?? films.items[0]!
  const show = series.items.find((s) => s.title === 'Undertow') ?? series.items[0]!
  const artist = artists.find((a) => a.name === 'The Northern Arc') ?? artists[0]!
  const member = users.find((u) => u.role !== 'owner') ?? users[0]!
  const index = await api<{ studios: Array<{ id: number; kind: string }> }>(page, '/discover?kind=film')
  const studio = index.studios[0]?.id ?? 9001
  return [
    '/',
    // v0.3.0: the new routes.
    '/overview',
    '/library',
    // v0.3.2: one page per title, its tabs, a person and a collection.
    '/title/film/812001',
    '/title/film/812001/releases',
    '/title/film/812001/subtitles',
    '/title/film/812001/history',
    '/title/film/812020', // a 40-character title
    '/title/series/91001',
    '/title/series/91020', // fifteen seasons and specials
    '/person/7900001',
    '/collection/5001',
    `/discover/studio/${studio}`,
    '/films?state=wanted',
    '/series?state=wanted',
    '/music?missing=1',
    '/discover',
    '/discover/genre/film/18',
    '/requests',
    '/forecast',
    '/films',
    `/films/${film.id}`,
    '/series',
    `/series/${show.id}`,
    '/music',
    `/music/${artist.id}`,
    '/music/inbox',
    '/activity',
    '/indexers',
    '/profiles',
    '/system',
    '/import',
    '/account',
    '/settings/general',
    '/settings/media',
    '/settings/connections',
    '/settings/autopilot', // v0.4.0
    '/settings/indexers',
    '/settings/profiles',
    '/settings/notifications',
    '/settings/users',
    `/settings/users/${member.id}`,
  ]
}

const memberRoutes = [
  '/',
  '/overview',
  '/discover',
  '/title/film/812001',
  '/title/series/91001',
  '/person/7000000',
  '/collection/5001',
  '/requests',
  '/account',
]

/** Opens a route and waits until its heading and data are on screen. */
async function open(page: Page, path: string) {
  await page.goto(path)
  await page.waitForLoadState('networkidle')
  // Every page has a heading (the import report's is an h2).
  await expect(page.locator('h1, h2').first()).toBeVisible()
}

/** A screenshot of the page, down to at most 6000 px (some pages are very long). */
async function longShot(page: Page, path: string) {
  const h = await page.evaluate(() => document.documentElement.scrollHeight)
  const w = page.viewportSize()!.width
  if (h > 6000) await page.screenshot({ path, fullPage: true, clip: { x: 0, y: 0, width: w, height: 6000 } })
  else await page.screenshot({ path, fullPage: true })
  return h
}

async function signIn(browser: Browser, baseURL: string | undefined, width: number, height: number) {
  const ctx = await browser.newContext({ baseURL, viewport: { width, height }, reducedMotion: 'reduce' })
  await ctx.route(realPlex, (route) => route.abort('blockedbyclient'))
  const page = await ctx.newPage()
  await page.goto('/login')
  await page.getByLabel('Username', { exact: true }).fill('ruth')
  await page.getByLabel('Password', { exact: true }).fill(ruthPassword)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).not.toHaveURL(/\/login/)
  return page
}

function problems(path: string, r: LayoutReport): string[] {
  return [
    ...r.overflow.map((o) => `${path}: overflow: ${o}`),
    ...r.overlaps.map((o) => `${path}: overlap: ${o}`),
    ...r.small.map((o) => `${path}: small target: ${o}`),
    ...r.close.map((o) => `${path}: too close: ${o}`),
  ]
}

for (const width of [360, 390]) {
  test(`phone guards (${width} px): no sideways scroll, no overlapping controls, 44 px targets`, async ({
    page,
    browser,
    baseURL,
  }) => {
    test.setTimeout(180_000)
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await page.setViewportSize({ width, height: 844 })
    await login(page)
    const found: string[] = []
    for (const path of await ownerRoutes(page)) {
      await open(page, path)
      found.push(...problems(path, await layoutProblems(page)))
    }
    const ruth = await signIn(browser, baseURL, width, 844)
    for (const path of memberRoutes) {
      await open(ruth, path)
      found.push(...problems(`${path} (member)`, await layoutProblems(ruth)))
    }
    await ruth.context().close()
    expect(found).toEqual([])
  })
}

// The audit behind v0.2.4: with E2E_AUDIT=<folder>, every route at every
// size as a screenshot, plus a report of what the guards would find.
// Skipped otherwise.
test('layout audit screenshots', async ({ page, browser, baseURL }) => {
  const out = process.env.E2E_AUDIT
  test.skip(!out, 'set E2E_AUDIT to a folder')
  test.setTimeout(1_200_000)
  mkdirSync(out!, { recursive: true })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await login(page)
  const routes = await ownerRoutes(page)
  const sizes: Array<[number, number]> = [
    [360, 780],
    [390, 844],
    [430, 932],
    [844, 390],
    [768, 1024],
    [1024, 768],
  ]
  const report: Record<string, string[]> = {}
  const name = (p: string) => p.replace(/^\//, '').replace(/[/?=&]/g, '_') || 'home'
  for (const [w, h] of sizes) {
    await page.setViewportSize({ width: w, height: h })
    for (const path of routes) {
      await open(page, path).catch(() => {})
      report[`${w}x${h} ${path}`] = problems(path, await layoutProblems(page, w < 640 ? 44 : 40))
      const tall = await longShot(page, join(out!, `${w}x${h}`, `${name(path)}.png`))
      if (tall > 20000) report[`${w}x${h} ${path}`]!.push(`${path}: page is ${tall} px tall`)
    }
    const ruth = await signIn(browser, baseURL, w, h)
    for (const path of memberRoutes) {
      await open(ruth, path).catch(() => {})
      report[`${w}x${h} member ${path}`] = problems(path, await layoutProblems(ruth, w < 640 ? 44 : 40))
      await longShot(ruth, join(out!, `${w}x${h}`, `member-${name(path)}.png`))
    }
    await ruth.context().close()
  }
  writeFileSync(join(out!, 'report.json'), JSON.stringify(report, null, 2))
})

/**
 * Encodes a PNG screenshot as WebP in the browser (no image library
 * needed), with rounded corners (GitHub drops a README's CSS).
 */
async function saveWebp(page: Page, png: Buffer, file: string, quality = 0.8, radius = 14) {
  const data = await page.evaluate(
    async ({ b64, q, r }) => {
      const img = new Image()
      img.src = `data:image/png;base64,${b64}`
      await img.decode()
      const c = document.createElement('canvas')
      c.width = img.naturalWidth
      c.height = img.naturalHeight
      const g = c.getContext('2d')!
      g.beginPath()
      g.roundRect(0, 0, c.width, c.height, r)
      g.clip()
      g.drawImage(img, 0, 0)
      return c.toDataURL('image/webp', q)
    },
    { b64: png.toString('base64'), q: quality, r: radius },
  )
  writeFileSync(file, Buffer.from(data.split(',')[1]!, 'base64'))
}

// The README's "A look around" (field notes F5, first piece): with
// E2E_MEDIA=<folder> (tools\media.ps1 or `make media`), the screens on the
// suite's invented fixture data, at fixed sizes, as WebP. Skipped otherwise.
test('README screenshots', async ({ page, browser }) => {
  const out = process.env.E2E_MEDIA
  test.skip(!out, 'set E2E_MEDIA to a folder')
  test.setTimeout(300_000)
  mkdirSync(out!, { recursive: true })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.setViewportSize({ width: 1440, height: 900 })
  await login(page)
  const films = await api<{ items: Array<{ id: number; title: string }> }>(
    page,
    '/films?limit=50&sort=title&search=Northlight',
  )
  const film = films.items.find((f) => f.title === 'Northlight') ?? films.items[0]!
  const encoder = await browser.newPage()
  const shoot = async (p: Page, path: string) => {
    await open(p, path)
    // Posters and backdrops come from the fake TMDB: let the ones on screen
    // arrive (lazy images below, beside or hidden don't load until shown).
    await p.waitForFunction(() =>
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
    )
    return p.screenshot()
  }
  const desktop: Array<[string, string]> = [
    ['overview', '/'],
    ['discover', '/discover'],
    ['forecast', '/forecast'],
    ['film', `/films/${film.id}`],
  ]
  for (const [name, path] of desktop) {
    // The Overview is taller, so the harbour board is in the picture.
    await page.setViewportSize({ width: 1440, height: name === 'overview' ? 1500 : 900 })
    await saveWebp(encoder, await shoot(page, path), join(out!, `${name}.webp`))
  }
  // A strip of three phone screens, side by side.
  await page.setViewportSize({ width: 390, height: 844 })
  const phones: string[] = []
  for (const path of ['/', '/discover', '/forecast']) {
    phones.push((await shoot(page, path)).toString('base64'))
  }
  await encoder.setViewportSize({ width: 1290, height: 924 })
  await encoder.setContent(
    `<body style="margin:0;background:#070B0A;display:flex;gap:40px;padding:40px;box-sizing:border-box">${phones
      .map(
        (b) =>
          `<img src="data:image/png;base64,${b}" width="390" height="844" style="border-radius:28px;outline:1px solid #2a3330">`,
      )
      .join('')}</body>`,
  )
  await encoder.waitForFunction(() => Array.from(document.images).every((i) => i.complete))
  await saveWebp(encoder, await encoder.screenshot(), join(out!, 'phone.webp'))
  await encoder.close()
})
