import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { axe, call, login } from './helpers'

// v0.4.1 (v041-core): Found on disk (item 97).

interface FoundList {
  mode: string
  newCount: number
  items: Array<{ id: number; name: string; status: string; matchTmdbId: number }>
}

async function lookNow(page: Page) {
  const job = await call<{ id: number }>(page, 'POST', '/library/found/scan')
  await expect
    .poll(async () => (await call<{ status: string }>(page, 'GET', `/system/jobs/${job.id}`)).status, {
      timeout: 30_000,
    })
    .toBe('done')
}

async function setMode(page: Page, mode: 'off' | 'ask' | 'automatic') {
  const mm = await call<{ settings: Record<string, unknown> }>(page, 'GET', '/settings/media-management')
  await call(page, 'PUT', '/settings/media-management', { ...mm.settings, foundOnDisk: mode })
}

test('Found on disk: a loose film in the films root, added from the page', async ({ page }) => {
  test.setTimeout(90_000)
  await login(page)
  // The e2e servers start it off (global-setup): on for this test only.
  await setMode(page, 'ask')
  const roots = await call<Array<{ kind: string; path: string }>>(page, 'GET', '/root-folders')
  const films = roots.find((r) => r.kind === 'film')!.path
  // A fixture film that isn't in this lane's library yet.
  let pick: { tmdbId: number; title: string; year: number } | undefined
  for (const name of ['Little Thunder', 'Ferryman', 'Saltmarsh', 'Wren', 'Copper Moon', 'The Quiet Year']) {
    const hits = await call<Array<{ tmdbId: number; title: string; year: number; filmId?: number }>>(
      page,
      'GET',
      `/films/lookup?term=${encodeURIComponent(name)}`,
    )
    const h = hits.find((x) => x.title === name && !x.filmId && x.year)
    if (h) {
      pick = h
      break
    }
  }
  expect(pick, 'a fixture film not in the library').toBeTruthy()
  const file = `${pick!.title.replaceAll(' ', '.')}.${pick!.year}.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv`
  const where = join(films, file)
  mkdirSync(films, { recursive: true })
  writeFileSync(where, Buffer.alloc(4096))
  try {
    await lookNow(page)
    await page.goto('/library/found')
    await expect(page.getByRole('heading', { name: 'Found on disk', level: 1 })).toBeVisible()
    const row = page.getByRole('article', { name: file })
    await expect(row).toBeVisible()
    await expect(row.getByText('Sure match')).toBeVisible()
    await expect(row.getByText('loose in the root folder')).toBeVisible()
    await axe(page, '/library/found')

    // Ignore, then bring it back.
    await row.getByRole('button', { name: 'Ignore' }).click()
    await expect(row).toBeHidden()
    await page.getByText(/^Ignored \(\d+\)$/).click()
    await page.getByRole('button', { name: `Bring back ${file}` }).click()
    await expect(page.getByRole('article', { name: file })).toBeVisible()

    // On a phone it fits.
    await page.setViewportSize({ width: 390, height: 844 })
    const scroll = await page.evaluate(() => document.documentElement.scrollWidth)
    expect(scroll, '/library/found fits 390 px').toBeLessThanOrEqual(390)
    await axe(page, '/library/found at 390 px')
    await page.setViewportSize({ width: 1440, height: 1000 })

    // Add all sure matches asks first, saying how many it adds and leaves;
    // Not now leaves everything as it was.
    const filmsSection = page.getByRole('region', { name: 'Films' })
    await filmsSection.getByRole('button', { name: /^Add all sure matches \(\d+\)$/ }).click()
    const confirm = page.getByRole('dialog', { name: /^Add \d+ sure films?\?$/ })
    await expect(confirm.getByText(/added as its own Add would/)).toBeVisible()
    await axe(page, '/library/found, Add all')
    await confirm.getByRole('button', { name: 'Not now' }).click()
    await expect(confirm).toBeHidden()

    // Add it, where it is.
    const name = `${pick!.title} (${pick!.year})`
    await page
      .getByRole('article', { name: file })
      .getByRole('button', { name: `Add as ${name}` })
      .click()
    await expect(page.getByRole('status').filter({ hasText: `Added ${name} from disk` })).toBeVisible()
    await expect(page.getByRole('article', { name: file })).toBeHidden()
    const lookup = await call<Array<{ tmdbId: number; filmId?: number }>>(
      page,
      'GET',
      `/films/lookup?term=tmdb:${pick!.tmdbId}`,
    )
    const filmId = lookup[0]?.filmId
    expect(filmId, 'the film is in the library').toBeTruthy()
    // Leave the lane as it was: the film out of the library (its file stays,
    // then goes), and anything else the look found ignored, so later specs
    // count the same Needs you.
    await call(page, 'DELETE', `/films/${filmId}`)
  } finally {
    rmSync(where, { force: true })
    const left = await call<FoundList>(page, 'GET', '/library/found')
    for (const it of left.items.filter((x) => x.status === 'new')) {
      await call(page, 'POST', `/library/found/${it.id}/ignore`, { ignore: true })
    }
    await setMode(page, 'off')
  }
})

// F29: select mode on Films, with the keyboard; a change confirms, then Undo.
test('F29: select films with the keyboard, stop monitoring two, and Undo', async ({ page }) => {
  test.setTimeout(90_000)
  await login(page)
  const monitored = async (id: number) =>
    (await call<{ monitored: boolean }>(page, 'GET', `/films/${id}`)).monitored
  const picked: number[] = []
  try {
    // The grid's first page, in its order: which film each box is.
    const first = page.waitForResponse(
      (r) =>
        r.request().method() === 'GET' && /\/api\/v1\/films\?/.test(r.url()) && /offset=0(&|$)/.test(r.url()),
    )
    await page.goto('/films')
    await expect(page.getByRole('heading', { name: 'Films', level: 1 })).toBeVisible()
    // Select mode is in the grid and the table (Rows is the default view).
    await page.getByRole('button', { name: 'Poster grid' }).click()
    const shown = ((await (await first).json()) as { items: Array<{ id: number; monitored: boolean }> }).items
    await page.getByRole('button', { name: 'Select', exact: true }).click()
    const bar = page.getByRole('region', { name: 'Selected titles' })
    await expect(bar.getByRole('status')).toHaveText('None selected')
    const boxes = page.getByRole('checkbox', { name: /^Select / })
    await expect(boxes.first()).toBeVisible()
    await axe(page, '/films in select mode')

    // Space ticks the focused box.
    await boxes.first().focus()
    await page.keyboard.press('Space')
    await expect(bar.getByRole('status')).toHaveText('1 film selected')
    // Ctrl+A picks every match; Clear empties it.
    const all = bar.getByRole('button', { name: /^Select all \d+$/ })
    const total = Number((await all.textContent())!.replace(/\D/g, ''))
    await page.keyboard.press('Control+a')
    await expect(bar.getByRole('status')).toHaveText(`${total} films selected`)
    await expect(all).toBeHidden()
    await bar.getByRole('button', { name: 'Clear' }).click()
    await expect(bar.getByRole('status')).toHaveText('None selected')

    // Two monitored films, then Monitoring… asks first.
    for (let i = 0; picked.length < 2 && i < shown.length; i++) {
      if (!shown[i]!.monitored) continue
      await boxes.nth(i).check()
      picked.push(shown[i]!.id)
    }
    expect(picked, 'two monitored films on the first page').toHaveLength(2)
    await expect(bar.getByRole('status')).toHaveText('2 films selected')
    await bar.getByRole('button', { name: 'Monitoring…' }).click()
    const ask = page.getByRole('dialog', { name: 'Change monitoring' })
    await expect(ask.getByRole('button', { name: 'Cancel' })).toBeFocused()
    await ask.getByRole('radio', { name: 'Stop monitoring them' }).check()
    await expect(ask.getByRole('heading', { name: 'Stop monitoring 2 films?' })).toBeVisible()
    await axe(page, 'the bulk confirm')
    await ask.getByRole('button', { name: 'Stop monitoring 2 films' }).click()
    await expect(ask).toBeHidden()
    await expect(page.getByRole('status').filter({ hasText: 'Stopped monitoring 2 films' })).toBeVisible()
    for (const id of picked) expect(await monitored(id), `film ${id} after the change`).toBe(false)

    // Undo puts them back.
    await page.getByRole('button', { name: 'Undo' }).click()
    await expect(page.getByRole('status').filter({ hasText: /Undone: / })).toBeVisible()
    for (const id of picked) expect(await monitored(id), `film ${id} after Undo`).toBe(true)

    // On a phone the bar fits above the tabs; Escape leaves select mode.
    await page.setViewportSize({ width: 390, height: 844 })
    await expect(bar).toBeVisible()
    const scroll = await page.evaluate(() => document.documentElement.scrollWidth)
    expect(scroll, '/films in select mode fits 390 px').toBeLessThanOrEqual(390)
    await axe(page, '/films in select mode at 390 px')
    await page.setViewportSize({ width: 1440, height: 1000 })
    await page.keyboard.press('Escape')
    await expect(bar).toBeHidden()
    await expect(boxes).toHaveCount(0)
  } finally {
    // Whatever happened, leave the lane's films monitored as they were.
    const off: number[] = []
    for (const id of picked) if (!(await monitored(id))) off.push(id)
    if (off.length) {
      await call(page, 'POST', '/films/bulk', { ids: off, change: { action: 'monitored', monitored: true } })
    }
  }
})

// In Select mode each poster's checkbox sat on its status badge, so
// "Wanted" read "nted". The class: every grid with Select (Films, Series,
// Music), at a desktop and a phone width. No box may touch a badge.
test('select mode: no checkbox covers a poster badge, on any grid or width', async ({ page }) => {
  test.setTimeout(90_000)
  await login(page)
  const grids: Array<[path: string, heading: string, grid: string]> = [
    ['/films', 'Films', 'Poster grid'],
    ['/series', 'Series', 'Poster grid'],
    ['/music', 'Music', 'Cover grid'],
  ]
  try {
    for (const [width, height] of [
      [1440, 1000],
      [390, 844],
    ] as const) {
      await page.setViewportSize({ width, height })
      for (const [path, heading, grid] of grids) {
        const where = `${path} at ${width} px`
        await page.goto(path)
        await expect(page.getByRole('heading', { name: heading, level: 1 })).toBeVisible()
        // The page remembers its view: put it back as it was afterwards.
        const rows = page.getByRole('button', { name: 'Rows', exact: true })
        const wasRows = (await rows.getAttribute('aria-pressed')) === 'true'
        await page.getByRole('button', { name: grid }).click()
        await page.getByRole('button', { name: 'Select', exact: true }).click()
        await expect(page.getByRole('checkbox', { name: /^Select / }).first(), where).toBeVisible()
        const seen = await page.evaluate(() => {
          const covered: string[] = []
          let cards = 0
          for (const cell of document.querySelectorAll('[data-selecting]')) {
            const box = cell
              .querySelector('input[type="checkbox"]')
              ?.closest('label')
              ?.getBoundingClientRect()
            const badge = cell.querySelector('[data-badge]')?.getBoundingClientRect()
            if (!box || !badge || badge.width === 0) continue
            cards++
            if (
              box.left < badge.right &&
              badge.left < box.right &&
              box.top < badge.bottom &&
              badge.top < box.bottom
            ) {
              covered.push(cell.querySelector('[data-badge]')!.textContent ?? '')
            }
          }
          return { cards, covered }
        })
        expect(seen.cards, `${where}: posters with a badge in select mode`).toBeGreaterThan(0)
        expect(seen.covered, `${where}: badges under a checkbox`).toEqual([])
        await page.keyboard.press('Escape')
        await expect(page.getByRole('checkbox', { name: /^Select / })).toHaveCount(0)
        if (wasRows) await rows.click()
      }
    }
  } finally {
    await page.setViewportSize({ width: 1440, height: 1000 })
  }
})

// Item 102: a digest that's on but routed nowhere says so, and offers a channel.
test('the weekly digest routed nowhere says so, and Send it to… routes it', async ({ page }) => {
  await login(page)
  // A live Discord channel with nothing routed to the digest, shown through
  // a stand-in for the page's two calls (nothing is set up or sent).
  let routes: Array<{ event: string; channelId: number }> | null = null
  await page.route('**/api/v1/notifications', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback()
    const res = await route.fetch()
    const body = await res.json()
    const discord = body.channels.find((c: { kind: string }) => c.kind === 'discord')
    body.channels = [
      { ...discord, id: 9001, enabled: true, state: 'live' },
      ...body.channels.filter((c: { kind: string }) => c.kind !== 'discord'),
    ]
    body.routes = routes ?? body.routes.filter((r: { event: string }) => r.event !== 'digest')
    body.settings = { ...body.settings, digest: { ...body.settings.digest, enabled: true } }
    await route.fulfill({ response: res, json: body })
  })
  await page.route('**/api/v1/notifications/routes', async (route) => {
    if (route.request().method() !== 'PUT') return route.fallback()
    routes = (route.request().postDataJSON() as { routes: typeof routes }).routes
    await route.fulfill({ json: routes })
  })
  await page.goto('/settings/notifications')
  const digest = page.locator('#weekly-digest')
  await expect(digest.getByText('Not sent: no channel gets the digest')).toBeVisible()
  await expect(digest.getByText('Send it to a channel to start getting it.')).toBeVisible()
  // Item 106: the hour is a dropdown.
  await expect(digest.getByRole('combobox', { name: 'Time' })).toBeVisible()
  await axe(page, '/settings/notifications, the digest routed nowhere')
  await digest.getByRole('button', { name: 'Send it to Discord' }).click()
  await expect(digest.getByRole('status').filter({ hasText: 'Goes to Discord' })).toBeVisible()
  expect(routes).toContainEqual({ event: 'digest', channelId: 9001 })
})

// The music inbox (#93): off says so; in Ask me a look reads the empty
// inbox and says what it found; the page passes axe and fits a phone.
test('the music inbox: off, then a look in Ask me', async ({ page }) => {
  test.setTimeout(90_000)
  await login(page)
  const mm = await call<{ settings: Record<string, unknown> }>(page, 'GET', '/settings/media-management')
  try {
    await page.goto('/music/inbox')
    await expect(page.getByRole('heading', { name: 'Music inbox', level: 1 })).toBeVisible()
    await expect(page.getByText(/The music inbox is off/)).toBeVisible()
    await expect(page.getByRole('button', { name: 'Look now' })).toBeDisabled()
    await axe(page, '/music/inbox, off')

    await call(page, 'PUT', '/settings/media-management', { ...mm.settings, musicInbox: 'ask' })
    await page.reload()
    await page.getByRole('button', { name: 'Look now' }).click()
    await expect(page.getByRole('status').filter({ hasText: /in the inbox|No music inbox/ })).toBeVisible({
      timeout: 30_000,
    })
    await axe(page, '/music/inbox, Ask me')

    await page.setViewportSize({ width: 390, height: 844 })
    const scroll = await page.evaluate(() => document.documentElement.scrollWidth)
    expect(scroll, '/music/inbox fits 390 px').toBeLessThanOrEqual(390)
    await page.setViewportSize({ width: 1440, height: 1000 })
  } finally {
    await call(page, 'PUT', '/settings/media-management', { ...mm.settings, musicInbox: 'off' })
  }
})
