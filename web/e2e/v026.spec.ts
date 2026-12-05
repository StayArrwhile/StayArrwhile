import { expect, test, type Page } from '@playwright/test'
import { bridgeNav, login, mainNav } from './helpers'

// v0.2.6: Play and Add look different (field notes 53), the stat tiles and
// info strips leave no empty cell on a phone (54), and every navigation
// entry has an icon with its status as a symbol and a word (57). Runs after the
// phase specs, so the library, the media servers and the queue exist.
test.describe.configure({ mode: 'serial' })

// The real plex.tv must never be reached from a test.
const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
test.beforeEach(async ({ context }) => {
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
})

/** The fixture media servers hold no title that Discover shows as in the
 * library, so these checks answer the play-links call themselves: every
 * title in the library plays on the fake Jellyfin (on 127.0.0.1). It only
 * decides whether Play shows; how it looks is the app's own. */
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

const bg = (sel: ReturnType<Page['locator']>) => sel.evaluate((el) => getComputedStyle(el).backgroundColor)

for (const width of [390, 1440]) {
  test(`discover at ${width} px: Play is cream, Add is the accent`, async ({ page }) => {
    await page.setViewportSize({ width, height: width < 600 ? 844 : 1000 })
    await everythingPlays(page)
    await login(page)
    for (const accent of ['house', 'teal', 'signal', 'mint']) {
      const paint = () =>
        page.evaluate((a) => {
          if (a === 'house') delete document.documentElement.dataset.accent
          else document.documentElement.dataset.accent = a
        }, accent)
      // Discover's spotlight offers Add (v0.3.0: the posters have no buttons).
      await page.goto('/discover')
      const add = page.locator('button[aria-label^="Add "]').first()
      await expect(add).toBeVisible({ timeout: 15_000 })
      await paint()
      const a = await bg(add)
      // Northlight is in the library, so its title page offers Play.
      await page.goto('/title/film/812001')
      await expect(page.getByRole('heading', { name: 'Northlight', level: 1 })).toBeVisible()
      const play = page.getByRole('link', { name: /^Play on (Plex|Jellyfin)$/ }).first()
      await expect(play).toBeVisible({ timeout: 15_000 })
      await paint()
      const [p, cream] = await Promise.all([
        bg(play),
        page.evaluate(() => {
          const probe = document.createElement('span')
          probe.style.color = 'var(--play)'
          document.body.append(probe)
          const c = getComputedStyle(probe).color
          probe.remove()
          return c
        }),
      ])
      expect(p, `Play's fill under ${accent}`).toBe(cream)
      expect(p, `Play and Add under ${accent}`).not.toBe(a)
      // The ▶ glyph is part of the button.
      await expect(play.locator('svg')).toHaveCount(1)
    }
  })
}

/** Every [data-tiles] strip: each row of cells reaches both edges, so the
 * hairline-coloured background never shows as an empty cell. */
async function gaps(page: Page) {
  return page.evaluate(() => {
    const out: string[] = []
    for (const box of document.querySelectorAll<HTMLElement>('[data-tiles]')) {
      const r = box.getBoundingClientRect()
      if (r.width === 0) continue
      const rows = new Map<number, { left: number; right: number }>()
      for (const c of Array.from(box.children) as HTMLElement[]) {
        const cr = c.getBoundingClientRect()
        const key = Math.round(cr.top)
        const row = rows.get(key) ?? { left: Infinity, right: -Infinity }
        row.left = Math.min(row.left, cr.left)
        row.right = Math.max(row.right, cr.right)
        rows.set(key, row)
      }
      for (const [top, row] of rows) {
        if (row.left > r.left + 2 || row.right < r.right - 2) {
          out.push(
            `${box.tagName.toLowerCase()} "${(box.textContent ?? '').slice(0, 40)}" row at ${top}: ${Math.round(row.left - r.left)} px in, ${Math.round(r.right - row.right)} px short`,
          )
        }
      }
    }
    return out
  })
}

test('the stat-tile strip is gone: a sentence on every page that had one', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  // Films and Series have a sentence in place of their tiles since v0.3.0,
  // a film's or a series' own page has none since v0.3.2, and Coming up,
  // Activity and System none since v0.3.3 (the strip is retired; gaps()
  // stays for any strip a later page brings back).
  for (const width of [360, 1440]) {
    await page.setViewportSize({ width, height: 844 })
    for (const r of ['/forecast', '/activity', '/system']) {
      await page.goto(r)
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
      await expect(page.locator('[data-tiles]'), r).toHaveCount(0)
      expect(await gaps(page), r).toEqual([])
    }
  }
  // Films and Series: one sentence, no tiles, at either size (field notes 54, by v0.3.0's route).
  for (const [path, sentence] of [
    ['/films', /^[\d,]+ films\. /],
    ['/series', /^[\d,]+ series, /],
  ] as const) {
    for (const width of [390, 1440]) {
      await page.setViewportSize({ width, height: 900 })
      await page.goto(path)
      await expect(page.getByText(sentence)).toBeVisible()
      await expect(page.locator('[data-tiles]')).toHaveCount(0)
    }
  }
  await page.goto('/title/film/812001')
  await expect(page.getByRole('heading', { name: 'Northlight', level: 1 })).toBeVisible()
  await expect(page.locator('[data-tiles]')).toHaveCount(0)
})

// v0.3.0 (F25): the sidebar is gone; its icons live on in The bridge's
// list, the phone's tabs and the More sheet (field notes 57).
test('every bridge entry and phone tab has its icon, and statuses are words', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  await login(page)
  await page.goto('/indexers')
  const side = bridgeNav(page)
  const links = side.getByRole('link')
  await expect(links.first()).toBeVisible()
  const n = await links.count()
  expect(n).toBe(11) // v0.4.0: Autopilot
  for (let i = 0; i < n; i++) {
    const link = links.nth(i)
    await expect(link.locator('svg'), (await link.textContent()) ?? '').toHaveCount(1)
  }
  // The current page's icon is brass.
  const indexers = side.getByRole('link', { name: /^Indexers/ })
  await expect(indexers).toHaveAttribute('aria-current', 'page')
  const [icon, brass] = await Promise.all([
    indexers.locator('svg').evaluate((el) => getComputedStyle(el).color),
    page.evaluate(() => {
      const probe = document.createElement('span')
      probe.style.color = 'var(--brass)'
      document.body.append(probe)
      const c = getComputedStyle(probe).color
      probe.remove()
      return c
    }),
  ])
  expect(icon).toBe(brass)
  // A status is spoken in words (v0.3.3: "Indexers (1 indexer failing, 2 resting)",
  // "Indexers (3 indexers resting)"), or there is none.
  await expect(indexers).toHaveAccessibleName(
    /^Indexers( \((\d+ indexers? (failing(, \d+ resting)?|resting)|no indexers set up)\))?$/,
  )
  // The page header carries the same icon.
  await expect(
    page
      .locator('header')
      .filter({ has: page.getByRole('heading', { name: 'Indexers', level: 1 }) })
      .locator('svg')
      .first(),
  ).toBeVisible()
  // The phone's tabs and the More sheet have theirs too.
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/')
  const tabs = mainNav(page).locator('a, button')
  await expect(tabs).toHaveCount(5)
  for (let i = 0; i < 5; i++) await expect(tabs.nth(i).locator('svg')).toHaveCount(1)
  await mainNav(page).getByRole('button', { name: /^More/ }).click()
  const more = page.getByRole('dialog', { name: 'More' })
  const rows = more.getByRole('group', { name: 'The bridge' }).getByRole('link')
  expect(await rows.count()).toBe(9) // v0.4.0: Autopilot
  for (let i = 0; i < 9; i++) await expect(rows.nth(i).locator('svg')).toHaveCount(1)
})
