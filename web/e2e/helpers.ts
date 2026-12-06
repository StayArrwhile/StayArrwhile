import AxeBuilder from '@axe-core/playwright'
import { expect, type Locator, type Page } from '@playwright/test'
import { randomBytes } from 'node:crypto'

/** The owner's password for this run (one worker, so every spec shares it). */
export const password = process.env.E2E_OWNER_PASSWORD ?? `e2e-${randomBytes(12).toString('hex')}`

/** axe-core with WCAG 2.2 AA tags; fails on serious or critical issues. */
export async function axe(page: Page, label: string) {
  // Settle transitions so contrast is measured on final colours.
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.waitForTimeout(50)
  const res = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    .analyze()
  const bad = res.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical')
  const summary = bad.map(
    (v) =>
      `${v.id} (${v.impact}): ${v.nodes.map((n) => `${n.target.join(' ')} — ${n.failureSummary ?? ''}`).join(' | ')}`,
  )
  const mismatch = bad.find((v) => v.id === 'label-content-name-mismatch')
  if (mismatch)
    summary.push(
      ...(await whatAxeRead(
        page,
        mismatch.nodes.map((n) => n.target.join(' ')),
      )),
    )
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  expect(summary, `axe on ${label}`).toEqual([])
}

/**
 * For a label-in-name failure: the element's name and the text axe took as
 * visible, and each of its text nodes with what axe made of it, so the
 * failure says which part it left out and why.
 */
async function whatAxeRead(page: Page, selectors: string[]): Promise<string[]> {
  return page.evaluate((targets) => {
    // The axe-core AxeBuilder left in the page, as far as this reads it.
    type V = object
    type Axe = {
      setup(n: Node): void
      teardown(): void
      utils: { getNodeFromTree(n: Node): V | null }
      commons: {
        text: {
          accessibleTextVirtual(v: V): string
          visibleVirtual(v: V, sr: boolean, noRecurse: boolean, o: object): string
          isIconLigature(v: V): boolean
        }
        dom: { isVisibleOnScreen(v: V): boolean }
      }
    }
    const a = (window as unknown as { axe: Axe }).axe
    try {
      a.teardown()
    } catch {
      // not set up
    }
    a.setup(document.documentElement)
    try {
      return targets.map((sel) => {
        const el = document.querySelector(sel)
        if (!el) return `${sel}: gone from the page`
        const v = a.utils.getNodeFromTree(el)!
        const parts: string[] = []
        const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
        for (let n = walk.nextNode(); n; n = walk.nextNode()) {
          if (!n.nodeValue?.trim()) continue
          const p = n.parentElement!
          const r = p.getBoundingClientRect()
          const notes = [
            a.commons.dom.isVisibleOnScreen(a.utils.getNodeFromTree(p)!) ? '' : 'not on screen',
            a.commons.text.isIconLigature(a.utils.getNodeFromTree(n)!) ? 'icon ligature' : '',
          ].filter(Boolean)
          parts.push(
            `"${n.nodeValue.trim()}" ${Math.round(r.left)},${Math.round(r.top)} ${Math.round(r.width)}×${Math.round(r.height)}${notes.length ? ` (${notes.join(', ')})` : ''}`,
          )
        }
        const seen = a.commons.text.visibleVirtual(v, false, false, { ignoreIconLigature: true })
        return `${sel}: name "${a.commons.text.accessibleTextVirtual(v)}"; axe saw "${seen}"; ${parts.join(' · ')}`
      })
    } finally {
      a.teardown()
    }
  }, selectors)
}

export async function login(page: Page) {
  await page.goto('/login')
  if (!page.url().includes('/login')) return
  await page.getByLabel('Username').fill('owner')
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).toHaveURL(/\/$/)
}

/** Opens ⌘K. Right after a navigation the shell may not be listening for
 * the shortcut yet, so it presses again until the palette is open. */
export async function openPalette(page: Page) {
  const palette = page.getByRole('dialog', { name: 'Search, add or run a command' })
  await expect(async () => {
    if (!(await palette.isVisible())) await page.keyboard.press('Control+k')
    await expect(palette).toBeVisible({ timeout: 1000 })
  }).toPass({ timeout: 20_000 })
  return palette
}

type Profile = Record<string, unknown> & { id: number; name: string }

/**
 * A profile of the test's own (v0.2.6, field notes 55): `from`'s qualities
 * (or the first profile's), no custom formats, and `minSeeders`. Made once
 * and reused, so a spec doesn't depend on what earlier specs left behind.
 */
export async function ensureProfile(page: Page, name: string, from: string, minSeeders = 0) {
  if (!page.url().startsWith('http')) await page.goto('/')
  const origin = new URL(page.url()).origin
  const headers = { Origin: origin, 'Content-Type': 'application/json' }
  const list = await page.request.get('/api/v1/profiles', { headers })
  expect(list.ok(), `GET /profiles: ${list.status()}`).toBe(true)
  const profiles = (await list.json()) as Profile[]
  const have = profiles.find((p) => p.name === name)
  if (have) return have
  const base = profiles.find((p) => p.name === from) ?? profiles[0]!
  const res = await page.request.post('/api/v1/profiles', {
    headers,
    data: JSON.stringify({
      ...base,
      id: 0,
      name,
      formatScores: {},
      requiredFormats: [],
      minFormatScore: 0,
      cutoffFormatScore: 0,
      minUpgradeFormatScore: 0,
      minSeeders,
    }),
  })
  expect(res.ok(), `POST /profiles: ${res.status()} ${await res.text()}`).toBe(true)
  return (await res.json()) as Profile
}

const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i

/** Calls the API as the page's signed-in user and returns the JSON. */
export async function call<T = unknown>(page: Page, method: string, path: string, body?: unknown) {
  if (!page.url().startsWith('http')) await page.goto('/')
  const origin = new URL(page.url()).origin
  const res = await page.request.fetch(`/api/v1${path}`, {
    method,
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body === undefined ? undefined : JSON.stringify(body),
  })
  expect(res.ok(), `${method} ${path}: ${res.status()} ${await res.text()}`).toBe(true)
  return (res.status() === 204 ? null : await res.json()) as T
}

/**
 * A household account of the test's own, made through the API (so it has
 * today's defaults whatever earlier specs did), or found if it exists.
 */
export async function ensureUser(
  page: Page,
  name: string,
  role: 'member' | 'kids' | 'admin' = 'member',
  extra: Record<string, unknown> = {},
) {
  const username = name.toLowerCase()
  const users = await call<Array<{ id: number; username?: string; displayName: string }>>(
    page,
    'GET',
    '/users',
  )
  const have = users.find((u) => u.displayName === name)
  const password = `a long local password for ${username}`
  if (have) return { id: have.id, username, password }
  const made = await call<{ id: number }>(page, 'POST', '/users', {
    displayName: name,
    username,
    email: `${username}@home.lan`,
    role,
    password,
    ...extra,
  })
  return { id: made.id, username, password }
}

/** Signs someone in, in a browser context of their own. */
export async function signInAs(
  browser: import('@playwright/test').Browser,
  baseURL: string | undefined,
  who: { username: string; password: string },
  opts: { width?: number; height?: number; reducedMotion?: 'reduce' | 'no-preference' } = {},
) {
  const width = opts.width ?? 1440
  const ctx = await browser.newContext({
    baseURL,
    viewport: { width, height: opts.height ?? (width < 600 ? 844 : 1000) },
    reducedMotion: opts.reducedMotion,
  })
  await ctx.route(realPlex, (route) => route.abort('blockedbyclient'))
  const page = await ctx.newPage()
  await page.goto('/login')
  await page.getByLabel('Username', { exact: true }).fill(who.username)
  await page.getByLabel('Password', { exact: true }).fill(who.password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).not.toHaveURL(/\/login/)
  return page
}

/**
 * The new shell (v0.3.0). The top bar's page links by name, from 640 px;
 * the phone's tabs below that. Both are the navigation called "Main".
 */
export function mainNav(page: Page) {
  return page.getByRole('navigation', { name: 'Main' })
}

/** The names in the Main navigation, in order (links, and the More button on a phone). */
export async function mainNavNames(page: Page) {
  await expect(mainNav(page)).toBeVisible()
  return mainNav(page)
    .locator('a, button')
    .evaluateAll((els) =>
      els.map((e) => {
        const text = Array.from(e.childNodes)
          .filter((n) => n.nodeType === Node.TEXT_NODE)
          .map((n) => n.textContent ?? '')
          .join('')
          .trim()
        return text || (e.textContent ?? '').trim()
      }),
    )
}

/** The bridge's side list (owners and admins, from 900 px). */
export function bridgeNav(page: Page) {
  return page.getByRole('navigation', { name: 'The bridge' })
}

/** The bar's search button. Its name is its words: "Search", with the shortcut from 1120 px. */
export function searchButton(page: Page) {
  return page.getByRole('banner').getByRole('button', { name: /^Search/ })
}

/**
 * Shows a library page's poster (or cover) grid. Films, Series and Music
 * open in Rows since v0.3.0; the grid is the A to Z view behind the switch.
 */
export async function showGrid(page: Page) {
  await page.getByRole('group', { name: 'View' }).getByRole('button', { name: /grid$/ }).click()
}

/**
 * Opens one of a title's tabs (v0.3.2): Overview or Episodes, Cast and
 * details, and for owners and admins Releases, Subtitles and History. They
 * are links in the title's own nav, each with its own address.
 */
export async function openTab(page: Page, name: string) {
  const tab = page.getByRole('navigation', { name: /: sections$/ }).getByRole('link', { name, exact: true })
  await tab.click()
  await expect(tab).toHaveAttribute('aria-current', 'page')
}

/** Picks an item from a title's More menu (owners and admins). */
export async function titleMenu(page: Page, title: string, item: string) {
  await page.getByRole('button', { name: `More for ${title}`, exact: true }).click()
  await page.getByRole('menuitem', { name: item }).click()
}

/**
 * Opens a library title's page by its name, through the address it had
 * before v0.3.2 (/films/12, /series/7), which goes on to its own
 * (/title/film/<TMDB id>).
 */
export async function openTitle(page: Page, kind: 'film' | 'series', title: string) {
  let id: number
  if (kind === 'film') {
    // By exact title: the local 10k seed adds films such as "Kestrel Harbour 2".
    const res = await page.request.get(`/api/v1/films?search=${encodeURIComponent(title)}&limit=50`)
    const body = (await res.json()) as { items: Array<{ id: number; title: string }> }
    id = body.items.find((f) => f.title === title)?.id ?? 0
  } else {
    const res = await page.request.get('/api/v1/series')
    const body = (await res.json()) as { items: Array<{ id: number; title: string }> }
    id = body.items.find((s) => s.title === title)?.id ?? 0
  }
  expect(id, `${title} is in the library`).toBeGreaterThan(0)
  await page.goto(`/${kind === 'film' ? 'films' : 'series'}/${id}`)
  await expect(page).toHaveURL(new RegExp(`/title/${kind}/\\d+$`))
  await expect(page.getByRole('heading', { name: title, level: 1 })).toBeVisible()
}

/**
 * The worst contrast between an element's text colour and what is behind
 * it, measured on the screen: the words are made transparent, the element's
 * box is photographed, and every pixel is compared with the text colour.
 */
export async function worstContrast(page: Page, el: Locator): Promise<number> {
  await el.scrollIntoViewIfNeeded()
  const color = await el.evaluate((e) => getComputedStyle(e).color)
  await el.evaluate((e) => ((e as HTMLElement).style.color = 'transparent'))
  // Its own children's colours too (a symbol in a status colour).
  await el.evaluate((e) =>
    e.querySelectorAll<HTMLElement>('*').forEach((c) => {
      c.dataset.was = c.style.color
      c.style.color = 'transparent'
    }),
  )
  const clip = await el.evaluate((e) => {
    const range = document.createRange()
    range.selectNodeContents(e)
    const r = range.getBoundingClientRect()
    const box = e.getBoundingClientRect()
    // The words, kept inside the element's own box (less a border).
    const x = Math.max(r.left, box.left + 2)
    const y = Math.max(r.top, box.top + 2)
    return {
      x,
      y,
      width: Math.max(1, Math.min(r.right, box.right - 2) - x),
      height: Math.max(1, Math.min(r.bottom, box.bottom - 2) - y),
    }
  })
  const shot = await page.screenshot({ clip, animations: 'disabled' })
  await el.evaluate((e) => {
    ;(e as HTMLElement).style.color = ''
    e.querySelectorAll<HTMLElement>('*').forEach((c) => (c.style.color = c.dataset.was ?? ''))
  })
  return page.evaluate(
    async ({ b64, fg }) => {
      const img = new Image()
      img.src = `data:image/png;base64,${b64}`
      await img.decode()
      const c = document.createElement('canvas')
      c.width = img.naturalWidth
      c.height = img.naturalHeight
      const g = c.getContext('2d')!
      g.drawImage(img, 0, 0)
      const px = g.getImageData(0, 0, c.width, c.height).data
      const lum = (r: number, gr: number, b: number) => {
        const ch = (v: number) => {
          const s = v / 255
          return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
        }
        return 0.2126 * ch(r) + 0.7152 * ch(gr) + 0.0722 * ch(b)
      }
      const m = /(\d+)[, ]+(\d+)[, ]+(\d+)/.exec(fg)!
      const text = lum(Number(m[1]), Number(m[2]), Number(m[3]))
      let worst = 21
      for (let i = 0; i < px.length; i += 4) {
        const bg = lum(px[i]!, px[i + 1]!, px[i + 2]!)
        worst = Math.min(worst, (Math.max(text, bg) + 0.05) / (Math.min(text, bg) + 0.05))
      }
      return worst
    },
    { b64: shot.toString('base64'), fg: color },
  )
}

/**
 * Waits for the newest job of a kind to end well, and fails as soon as it
 * fails (item 169: the import's "Moved in" comes before the follow-on jobs
 * that bring the carried series and artists in, one at a time, so a spec
 * that counts on them waits for the job, not for a guess).
 */
export async function waitForJob(page: Page, kind: string, timeout = 120_000) {
  await expect
    .poll(
      async () => {
        const res = await page.request.get('/api/v1/system/jobs?limit=200')
        if (!res.ok()) return `GET /system/jobs: ${res.status()}`
        const jobs = (await res.json()) as Array<{ kind: string; status: string; message?: string }>
        const job = jobs.find((j) => j.kind === kind) // newest first
        if (!job) return 'not queued'
        return job.status === 'failed' || job.status === 'cancelled'
          ? `${job.status}: ${job.message}`
          : job.status
      },
      { message: `the ${kind} job`, timeout },
    )
    .toBe('done')
}
