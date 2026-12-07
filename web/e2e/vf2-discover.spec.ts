import { expect, test, type Browser, type Locator, type Page } from '@playwright/test'
import { axe, ensureProfile, login, mainNav } from './helpers'

// F2 (docs/field-notes.md): Discover, against the fake TMDB's lists. Runs
// after the phase specs (the file name sorts last), so the library has the
// earlier phases' films and series in it.
test.describe.configure({ mode: 'serial' })

// The real plex.tv must never be reached from a test.
const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
test.beforeEach(async ({ context }) => {
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
})

const doraPassword = 'a long local password for dora'
const pipPassword = 'a long local password for pip'

async function call(page: Page, method: string, path: string, body?: unknown) {
  const origin = new URL(page.url()).origin
  const res = await page.request.fetch(`/api/v1${path}`, {
    method,
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body === undefined ? undefined : JSON.stringify(body),
  })
  expect(res.ok(), `${method} ${path}: ${res.status()} ${await res.text()}`).toBe(true)
  return res.status() === 204 ? null : res.json()
}

async function signIn(
  browser: Browser,
  baseURL: string | undefined,
  username: string,
  password: string,
  width = 1440,
) {
  const ctx = await browser.newContext({ baseURL, viewport: { width, height: width < 600 ? 844 : 1000 } })
  await ctx.route(realPlex, (route) => route.abort('blockedbyclient'))
  const page = await ctx.newPage()
  await page.goto('/login')
  await page.getByLabel('Username', { exact: true }).fill(username)
  await page.getByLabel('Password', { exact: true }).fill(password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  // v0.3.0 (F25): everyone lands on Home.
  await expect(page).toHaveURL(/\/$/)
  return page
}

/** A row's rail (the list of posters) by the row's heading. */
const rail = (page: Page, name: string) => page.getByRole('list', { name })
/** The posters in a rail: each is one link, with its corner badge and caption. */
const posters = (list: Locator) => list.locator('a[data-poster]')
/** A poster's title (the first line of its caption). */
const titleOf = async (poster: Locator) =>
  ((await poster.locator('span.line-clamp-2').first().textContent()) ?? '').trim()
/** Opens a poster's preview card with the keyboard (focus opens it at once). */
async function preview(page: Page, poster: Locator) {
  await poster.scrollIntoViewIfNeeded()
  await poster.hover()
  const card = page.locator('[data-preview]')
  await expect(card).toBeVisible()
  return card
}

test('discover: a member browses the rows, asks from a preview, and the detail follows', async ({
  page,
  browser,
  baseURL,
}) => {
  test.setTimeout(120_000)
  await login(page)
  await call(page, 'POST', '/users', {
    displayName: 'Dora',
    username: 'dora',
    role: 'member',
    password: doraPassword,
  })
  await call(page, 'POST', '/users', {
    displayName: 'Pip',
    username: 'pip',
    role: 'kids',
    password: pipPassword,
  })

  // The owner adds: owners and admins approved at once see "Add".
  await page.goto('/discover')
  await expect(page.getByRole('heading', { name: 'Discover', level: 1 })).toBeAttached()
  // Rows past the first two load as they come near the screen: scroll to it.
  await page.getByRole('heading', { name: 'Popular films', level: 2 }).scrollIntoViewIfNeeded()
  const ownerRow = rail(page, 'Popular films')
  const free = posters(ownerRow).filter({ hasText: 'Not here' }).first()
  const ownerCard = await preview(page, free)
  // Add, and the arrow beside it for "Add with…" (v0.3.2, item 56).
  await expect(ownerCard.getByRole('button', { name: /^Add (?!.* with…$)/ })).toBeVisible()
  await expect(ownerCard.getByRole('button', { name: /^Add .* with…$/ })).toBeVisible()
  await expect(ownerCard.getByRole('button', { name: /^Ask for / })).toHaveCount(0)
  await page.mouse.move(5, 500)

  const dora = await signIn(browser, baseURL, 'dora', doraPassword)
  await mainNav(dora).getByRole('link', { name: 'Discover', exact: true }).click()
  await expect(dora.getByRole('heading', { name: 'Discover', level: 1 })).toBeAttached()
  await expect(dora.getByText(/3 films and 2 series left to ask for this week/).first()).toBeVisible()

  // The spotlight rotates through trending titles that aren't here yet.
  const spot = dora.getByRole('region', { name: 'Trending, not in the library yet' })
  await expect(spot).toBeVisible()
  await expect(spot.locator('[aria-roledescription="slide"]').first()).toHaveAttribute(
    'aria-label',
    /^1 of \d+: /,
  )

  // Every poster's state is a corner badge: a symbol and a word. No buttons.
  const trending = rail(dora, 'Trending this week')
  await expect(posters(trending).first()).toBeVisible()
  const tags = await posters(trending).evaluateAll((els) =>
    els.map((a) => (a.querySelector('span.rounded-chip')?.textContent ?? '').trim()),
  )
  expect(tags.length).toBeGreaterThan(4)
  for (const t of tags) expect(t).toMatch(/^[●◐○▲] ?(Here|Asked|Wanted|Not here|Out \d|At sea \d+%)/)
  await expect(trending.getByRole('button')).toHaveCount(0)
  await axe(dora, '/discover (member)')

  // Ask from a row: the first title free to ask for in Popular films, from
  // its preview card.
  await dora.getByRole('heading', { name: 'Popular films', level: 2 }).scrollIntoViewIfNeeded()
  const popular = rail(dora, 'Popular films')
  const wanted = posters(popular).filter({ hasText: 'Not here' }).first()
  const name = await titleOf(wanted)
  expect(name).not.toBe('')
  const card = await preview(dora, wanted)
  await card.getByRole('button', { name: `Ask for ${name}`, exact: true }).click()
  await expect(card.getByRole('button', { name: `Asked: cancel the request for ${name}` })).toBeVisible()
  await expect(dora.getByText(/2 films and 2 series left to ask for this week/).first()).toBeVisible()
  // The poster's badge follows.
  const asked = posters(popular).filter({ hasText: name }).first()
  await expect(asked).toContainText('Asked')

  // The detail: over the row, at its own address, with the request's steps;
  // Escape closes it.
  await asked.click()
  const dlg = dora.getByRole('dialog', { name: name, exact: true })
  await expect(dlg).toBeVisible()
  await expect(dora).toHaveURL(/\/title\/film\/\d+$/)
  await expect(dlg.getByRole('button', { name: `Asked: cancel the request for ${name}` })).toBeVisible()
  await expect(dlg.getByRole('img', { name: new RegExp(`${name}: step 1 of 4`) })).toBeVisible()
  await expect(dlg.getByRole('heading', { name: 'Cast and crew' })).toBeVisible()
  await expect(dlg.getByRole('heading', { name: /More like this/ })).toBeVisible()
  await axe(dora, '/discover detail (member)')
  await dora.keyboard.press('Escape')
  await expect(dlg).toBeHidden()
  await expect(dora).toHaveURL(/\/discover$/)

  // A series: the seasons are chosen in "Ask for … with…" (v0.3.2, item 56).
  const kinds = dora.getByRole('group', { name: 'Films or series' })
  await kinds.getByRole('button', { name: 'Series' }).click()
  await expect(dora).toHaveURL(/kind=series/)
  await dora.getByRole('heading', { name: 'Popular series', level: 2 }).scrollIntoViewIfNeeded()
  const series = rail(dora, 'Popular series')
  const freeShow = posters(series).filter({ hasText: 'Not here' }).first()
  const show = await titleOf(freeShow)
  await freeShow.click()
  const sdlg = dora.getByRole('dialog', { name: show, exact: true })
  await sdlg.getByRole('button', { name: `Ask for ${show} with…`, exact: true }).click()
  const askDlg = dora.getByRole('dialog', { name: `Ask for ${show}`, exact: true })
  const seasons = askDlg.getByRole('switch', { name: /^Season \d+/ })
  await expect(seasons.first()).toBeVisible()
  // Every season is on to start with; with none there is nothing to ask for.
  const count = await seasons.count()
  for (let i = 0; i < count; i++) {
    await expect(seasons.nth(i)).toHaveAttribute('aria-checked', 'true')
    await seasons.nth(i).click()
  }
  await expect(askDlg.getByText('Pick at least one season')).toBeVisible()
  await seasons.first().click()
  await expect(askDlg.getByRole('status')).toHaveText(
    /^You’re asking for \d+ episodes\. The owner or an admin says yes or no\.$/,
  )
  await axe(dora, 'the Ask dialog (member, a series)')
  await askDlg.getByRole('button', { name: /^Ask/ }).click()
  await expect(askDlg).toBeHidden()
  await expect(sdlg.getByRole('button', { name: `Asked: cancel the request for ${show}` })).toBeVisible()
  await dora.keyboard.press('Escape')
  await expect(sdlg).toBeHidden()

  // Browse by genre opens a genre's grid.
  await kinds.getByRole('button', { name: 'Films' }).click()
  await dora.getByRole('link', { name: 'Comedy', exact: true }).click()
  await expect(dora).toHaveURL(/\/discover\/genre\/film\/35/)
  await expect(dora.getByRole('heading', { name: 'Comedy films', level: 1 })).toBeVisible()
  await expect(dora.getByRole('list', { name: 'Comedy films' }).getByRole('listitem').first()).toBeVisible()
  await axe(dora, '/discover/genre (member)')

  // /ask (the old Ask page) lands on Discover with the one search ready.
  await dora.goto('/ask')
  await expect(dora).toHaveURL(/\/discover$/)
  const ask = dora.getByRole('dialog', { name: 'Search, add or run a command' })
  await expect(ask).toBeVisible()
  await ask.getByRole('combobox').fill('Saltmarsh')
  await expect(ask.getByText('Ask for it')).toBeVisible()
  await dora.context().close()
})

test('search: a member reads a title before asking for it, on a phone (item 122)', async ({
  browser,
  baseURL,
}) => {
  test.setTimeout(60_000)
  const dora = await signIn(browser, baseURL, 'dora', doraPassword, 390)
  const asks: string[] = []
  dora.on('request', (r) => {
    if (r.method() === 'POST' && /\/api\/v1\/requests$/.test(r.url())) asks.push(r.url())
  })
  await dora.goto('/ask')
  const pal = dora.getByRole('dialog', { name: 'Search, add or run a command' })
  await pal.getByRole('combobox').fill('Puffin Ledger')
  await expect(pal.getByText('Ask for it')).toBeVisible()
  // The count includes the Ask rows (the owner's review: it said "0 results" beside one).
  await expect(pal.getByText('1 result', { exact: true })).toBeVisible()
  const row = pal.getByRole('option', { name: /Puffin Ledger/ })

  // A tap opens the title's details in place of the list; nothing is asked.
  await row.click()
  await expect(pal.getByRole('heading', { name: 'Puffin Ledger', level: 2 })).toBeVisible()
  const ask = pal.getByRole('button', { name: 'Ask for Puffin Ledger', exact: true })
  await expect(ask).toBeVisible()
  expect(asks).toEqual([])
  await axe(dora, 'asking from search: the details (member, phone)')

  // Back returns to the results as they were.
  await pal.getByRole('button', { name: 'Back to the results' }).click()
  await expect(pal.getByRole('combobox')).toHaveValue('Puffin Ledger')
  await row.click()

  // Ask is the details' main button, and it follows: ✓ Asked, cancellable.
  await ask.click()
  await expect(pal.getByRole('button', { name: 'Asked: cancel the request for Puffin Ledger' })).toBeVisible()
  expect(asks).toHaveLength(1)
  await dora.keyboard.press('Escape')
  await dora.goto('/requests')
  await expect(dora.getByText('Puffin Ledger').first()).toBeVisible()
  await dora.context().close()
})

test('discover: kids see only titles within their limit, on a phone', async ({ browser, baseURL }) => {
  test.setTimeout(90_000)
  const pip = await signIn(browser, baseURL, 'pip', pipPassword, 390)
  const tabs = mainNav(pip)
  await tabs.getByRole('link', { name: 'Discover' }).click()
  await expect(pip.getByRole('heading', { name: 'Discover', level: 1 })).toBeAttached()
  await expect(tabs.getByRole('link', { name: 'Discover' })).toHaveAttribute('aria-current', 'page')
  // The fixtures within PG: Little Thunder (U), Kite Season (PG), Paper Boats (U).
  const allowed = /^(Little Thunder|Kite Season|Paper Boats)$/
  const trending = rail(pip, 'Trending this week')
  await expect(posters(trending).first()).toBeVisible()
  await pip.waitForLoadState('networkidle')
  const titles = await pip
    .locator('main a[data-poster]')
    .evaluateAll((els) => els.map((e) => e.querySelector('span.line-clamp-2')?.textContent?.trim() ?? ''))
  expect(titles.length).toBeGreaterThan(0)
  for (const t of titles.filter(Boolean))
    expect(t, 'a kids row shows only titles within the limit').toMatch(allowed)
  // The family genre rows.
  await expect(pip.getByRole('heading', { name: /^Family films/ })).toBeVisible()
  // Above the limit: the title's page isn't there (the old ?title= address lands on it).
  await pip.goto('/discover?title=film-812010')
  await expect(pip).toHaveURL(/\/title\/film\/812010$/)
  await expect(pip.getByRole('heading', { name: "Couldn't open this title", level: 1 })).toBeVisible()
  // The page fits the phone.
  await pip.goto('/discover')
  await expect(posters(trending).first()).toBeVisible()
  const w = await pip.evaluate(() => document.documentElement.scrollWidth)
  expect(w, '/discover fits 390 px').toBeLessThanOrEqual(390)
  await axe(pip, '/discover at 390 px (kids)')
  // A tap peeks; Details opens the title.
  await posters(trending).filter({ hasText: 'Kite Season' }).first().click()
  const peek = pip.getByRole('dialog', { name: 'Kite Season' })
  await expect(peek).toBeVisible()
  for (const h of await peek
    .locator('a, button')
    .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height))) {
    expect(h).toBeGreaterThanOrEqual(44)
  }
  await axe(pip, 'the peek sheet at 390 px (kids)')
  await peek.getByRole('link', { name: 'Details: Kite Season' }).click()
  await expect(pip).toHaveURL(/\/title\/film\/812013$/)
  await expect(pip.getByRole('dialog', { name: 'Kite Season' })).toBeVisible()
  await axe(pip, '/discover detail at 390 px (kids)')
  await pip.context().close()
})

test('discover: the spotlight holds on focus and stays still under reduced motion', async ({ page }) => {
  test.setTimeout(60_000)
  await login(page)
  await page.goto('/discover')
  const spot = page.getByRole('region', { name: 'Trending, not in the library yet' })
  await expect(spot).toBeVisible()
  // v0.3.0: the spotlight says which slide it is on ("2 of 6"); the dots are gone.
  const counter = spot.locator('p').filter({ hasText: /^\d+ of \d+$/ })
  const read = async () => /^(\d+) of (\d+)$/.exec(((await counter.textContent()) ?? '').trim())
  const n = Number((await read())?.[2] ?? 0)
  expect(n).toBeGreaterThan(1)
  const current = async () => Number((await read())?.[1] ?? 0) - 1
  await spot.getByRole('button', { name: 'Next slide' }).focus()
  const start = await current()
  await page.keyboard.press('Enter')
  await expect.poll(current).toBe((start + 1) % n)
  // Focus holds it: no advance while focused.
  await page.waitForTimeout(8000)
  expect(await current()).toBe((start + 1) % n)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.reload()
  await expect(spot).toBeVisible()
  await expect(spot.getByRole('button', { name: 'Pause' })).toHaveCount(0)
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await axe(page, '/discover (owner)')
})

// v0.2.1 (field notes item 24): a title added from Discover whose torrents
// all have too few seeders isn't grabbed, and its detail says why. New
// films get the default profile (here the test's own, 20+ seeders); Wren's torrent has 15. Usenet has no
// seeders and is exempt, and the Gull indexer has Wren on Usenet, so the
// Usenet indexers are off for this check (and back on afterwards).
test('discover: a title added with too few seeders says why nothing was grabbed', async ({ page }) => {
  // v0.2.6 (field notes 55): the test sets up its own profile, so it no
  // longer leans on phase 2's 10,000-film seed. (Without that seed the
  // *arr import replaces the unused HD-1080p with the fixture Radarr
  // profile, whose No-RlsGroup format rejects Wren on score first.) Its
  // own profile has HD-1080p's qualities, no custom formats and 20+
  // seeders, and is the film default for this test only.
  test.setTimeout(90_000)
  await page.setViewportSize({ width: 1440, height: 1000 })
  await login(page)
  const defaults = await call(page, 'GET', '/profiles/defaults')
  const own = await ensureProfile(page, 'E2E seeders 20+', 'HD-1080p', 20)
  await call(page, 'PUT', '/profiles/defaults', { ...defaults, filmProfileId: own.id })

  const indexers: Array<{ id: number; protocol: string; enabled: boolean }> = await call(
    page,
    'GET',
    '/indexers',
  )
  const usenet = indexers.filter((i) => i.protocol === 'usenet' && i.enabled)
  for (const i of usenet) await call(page, 'PUT', `/indexers/${i.id}/enabled`, { enabled: false })
  try {
    // The title's own page (the addresses before v0.3.2 land here too).
    await page.goto('/title/film/812007')
    const dlg = page.getByRole('main')
    await expect(dlg.getByRole('heading', { name: 'Wren', level: 1 })).toBeVisible()
    // The Add is answered before the page reloads. The reload below came
    // the moment the click returned, and a reload drops a request the
    // browser hasn't sent yet: a page still loading its artwork and rows
    // can hold every connection the browser keeps to the server, so the
    // Add may wait for one. Then nothing was asked for and nothing was
    // searched (CI once said "title: missing; requests: none").
    const added = page.waitForResponse(
      (r) => r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith('/api/v1/requests'),
    )
    await dlg.getByRole('button', { name: 'Add Wren', exact: true }).click()
    const answer = await added
    expect(answer.status(), `the Add: ${answer.status()} ${await answer.text()}`).toBe(201)
    // The indexer's own minimum counts too, so the number is at least 20.
    // Breakwater rests until 14:20 in the fixtures, and since v0.2.5 the
    // note says so (and when it searches again, if it has queued that).
    const note = dlg
      .getByText(
        /Nothing grabbed yet: needs \d+\+ seeders · the best had 15 · searched 1 of 2 indexers · Breakwater resting until 14:20( · searching again at \d\d:\d\d)?\./,
      )
      .first()
    await expect(async () => {
      await page.reload()
      const shown = await note
        .waitFor({ state: 'visible', timeout: 2_000 })
        .then(() => true)
        .catch(() => false)
      if (!shown) {
        // Say where it stands, so a failure says why (field notes item 109):
        // the film's search note, each indexer's status, and the jobs
        // running or waiting.
        const t = (await call(page, 'GET', '/titles/film/812007')) as { state?: string; searchNote?: string }
        const ixs = (await call(page, 'GET', '/indexers')) as Array<{
          name: string
          enabled: boolean
          status?: { state?: string; reason?: string; disabledUntil?: number; lastError?: string }
        }>
        const jobs = (await call(page, 'GET', '/system/jobs?limit=40')) as Array<{
          kind: string
          status: string
          message: string
        }>
        const states = ixs.map((i) => {
          const s = i.status ?? {}
          const until = s.disabledUntil
            ? ` until ${new Date(s.disabledUntil).toISOString().slice(11, 16)}`
            : ''
          return `${i.name} ${i.enabled ? (s.state ?? '?') : 'off'}${s.reason ? ` ${s.reason}` : ''}${until}${s.lastError ? ` (${s.lastError})` : ''}`
        })
        const busy = jobs
          .filter((j) => j.status === 'running' || j.status === 'queued')
          .map((j) => `${j.kind} ${j.status}${j.message ? ` (${j.message})` : ''}`)
        // Item 109 (v0.4.3): CI's repeats had no film search at all, so say
        // what became of the Add itself: Wren's requests, with their status
        // and reason, and the server's latest warnings (an auto-approve that
        // failed says why there). CI keeps no server log of its own.
        const reqs = (await call(page, 'GET', '/requests?group=all')) as {
          requests: Array<{ tmdbId: number; status: string; reason?: string; user: { name: string } }>
        }
        const asks = reqs.requests
          .filter((r) => r.tmdbId === 812007)
          .map((r) => `${r.user.name} ${r.status}${r.reason ? ` (${r.reason})` : ''}`)
        const logs = (await call(page, 'GET', '/system/logs?level=warn&limit=8')) as {
          entries: Array<{ time: string; message: string; attrs?: Record<string, string> }>
        }
        const warns = logs.entries.map(
          (e) =>
            `${e.time.slice(11, 19)} ${e.message}${e.attrs?.err ? `: ${e.attrs.err}` : ''}${e.attrs?.request_id ? ` (request ${e.attrs.request_id})` : ''}`,
        )
        expect(
          false,
          `Wren's note (title: ${t.state}; note: ${t.searchNote || 'none'}; indexers: ${states.join(', ')}; ` +
            `jobs: ${busy.join(', ') || 'none'}; requests: ${asks.join(', ') || 'none'}; ` +
            `warnings: ${warns.join(' | ') || 'none'})`,
        ).toBe(true)
      }
    }).toPass({ timeout: 60_000 })
    await expect(dlg.getByText(/use Override on the/)).toBeVisible()
    await expect(dlg.getByRole('link', { name: 'Releases tab' })).toBeVisible()
    await axe(page, '/discover detail with a search note')

    await page.setViewportSize({ width: 390, height: 844 })
    await expect(note).toBeVisible()
    await axe(page, '/discover detail with a search note at 390 px')
  } finally {
    for (const i of usenet) await call(page, 'PUT', `/indexers/${i.id}/enabled`, { enabled: true })
    await call(page, 'PUT', '/profiles/defaults', defaults)
  }
})
