import { expect, test, type Page, type Route } from '@playwright/test'
import { axe, call, login } from './helpers'

// v0.4.3 (deck): the UI halves of items 104 and 105. The server's answers
// for a move, an artist folder and a media server's copy are stand-ins
// (page.route), so nothing is moved, added or asked of a server; the
// screens, their words, the keyboard and axe are what's checked here. The
// server halves have their own Go tests.

const MB = 1e6

interface Root {
  id: number
  path: string
  kind: string
  exists: boolean
  freeBytes: number
}

/** The lane's root folders plus a second films disk, /mnt/films2. */
async function secondFilmsRoot(page: Page) {
  await page.route('**/api/v1/root-folders', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback()
    const res = await route.fetch()
    const roots = (await res.json()) as Root[]
    const films = roots.find((r) => r.kind === 'film')!
    await route.fulfill({
      response: res,
      json: [...roots, { ...films, id: 9901, path: '/mnt/films2', freeBytes: 1_800_000 * MB, itemCount: 0 }],
    })
  })
}

/** A plan for moving `n` films to /mnt/films2, as the server words it. */
function movePlan(n: number) {
  const noun = n === 1 ? '1 film' : `${n} films`
  return {
    kind: 'film',
    action: 'rootFolder',
    count: n,
    changes: n,
    skipped: [],
    question: `Move ${noun} to /mnt/films2?`,
    detail:
      'Their folders are copied to the other disk, then deleted here. Each film points at its new folder once its files are all there; imports wait, and Plex and Jellyfin look again.',
    cost: 'Copies 1.2 TB to another disk: about 3.4 hours at 100 MB/s.',
    size: 1_200_000 * MB,
    sample: ['Northlight (2024)'],
    more: Math.max(n - 1, 0),
    confirmLabel: `Move ${noun}`,
    typeToConfirm: n > 1 ? String(n) : '',
    summary: `Moving ${noun} to /mnt/films2`,
    undoToken: '',
    undoUntil: 0,
    jobId: 0,
  }
}

test('item 104: moving films to another root folder, in bulk and from Edit', async ({ page }) => {
  test.setTimeout(90_000)
  await login(page)
  await secondFilmsRoot(page)
  const runs: unknown[] = []
  await page.route('**/api/v1/films/bulk', async (route: Route) => {
    const body = route.request().postDataJSON() as {
      ids?: number[]
      filter?: unknown
      change: { action: string; rootFolderId?: number }
      dryRun?: boolean
      confirm?: string
    }
    if (body.change.action !== 'rootFolder') return route.fallback()
    const n = body.ids?.length ?? 0
    if (!body.dryRun) runs.push(body)
    await route.fulfill({ json: { ...movePlan(n), jobId: body.dryRun ? 0 : 4242 } })
  })

  // Bulk: two films, Root folder…, the plan's words, the count typed.
  await page.goto('/films')
  await expect(page.getByRole('heading', { name: 'Films', level: 1 })).toBeVisible()
  await page.getByRole('button', { name: 'Poster grid' }).click()
  await page.getByRole('button', { name: 'Select', exact: true }).click()
  const bar = page.getByRole('region', { name: 'Selected titles' })
  const boxes = page.getByRole('checkbox', { name: /^Select / })
  await boxes.nth(0).check()
  await boxes.nth(1).check()
  await expect(bar.getByRole('status')).toHaveText('2 films selected')
  await bar.getByRole('button', { name: 'Root folder…' }).click()
  const ask = page.getByRole('dialog', { name: 'Move them to another root folder' })
  await expect(ask.getByRole('button', { name: 'Cancel' })).toBeFocused()
  await expect(ask.getByText('Pick a root folder to see what moving them takes.')).toBeVisible()
  const to = ask.getByRole('combobox', { name: 'Move them to' })
  await expect(to.getByRole('option', { name: /^\/mnt\/films2 · .* free$/ })).toBeAttached()
  await expect(to.getByRole('option', { name: /\/series/ })).toHaveCount(0)
  await to.selectOption({ label: (await to.getByRole('option', { name: /^\/mnt\/films2/ }).textContent())! })
  await expect(ask.getByRole('heading', { name: 'Move 2 films to /mnt/films2?' })).toBeVisible()
  await expect(ask.getByText('Copies 1.2 TB to another disk: about 3.4 hours at 100 MB/s.')).toBeVisible()
  const move = ask.getByRole('button', { name: 'Move 2 films' })
  await expect(move).toBeDisabled()
  await axe(page, 'moving films: the bulk confirm')
  await ask.getByRole('textbox', { name: 'Type 2 to move them and their files' }).fill('2')
  await move.click()
  await expect(ask).toBeHidden()
  await expect(page.getByRole('status').filter({ hasText: 'Moving 2 films to /mnt/films2' })).toBeVisible()
  expect(runs).toHaveLength(1)
  expect(runs[0]).toMatchObject({ change: { action: 'rootFolder', rootFolderId: 9901 }, confirm: '2' })
  await page.keyboard.press('Escape')

  // One film: Edit says what the move takes before Save, then "Moving to".
  const films = await call<{ items: Array<{ id: number; title: string }> }>(page, 'GET', '/films?limit=1')
  const film = films.items[0]!
  let puts: Array<Record<string, unknown>> = []
  await page.route(`**/api/v1/films/${film.id}`, async (route) => {
    const method = route.request().method()
    if (method === 'GET' && puts.some((p) => p.rootFolderId)) {
      const res = await route.fetch()
      return route.fulfill({ response: res, json: { ...(await res.json()), movingTo: '/mnt/films2' } })
    }
    if (method !== 'PUT') return route.fallback()
    const body = route.request().postDataJSON() as Record<string, unknown>
    puts = [...puts, body]
    // Everything but the move goes to the server; the move is the stand-in's.
    const { rootFolderId, ...rest } = body
    const res = await route.fetch({ postData: JSON.stringify(rest) })
    const detail = await res.json()
    await route.fulfill({
      response: res,
      json: rootFolderId ? { ...detail, movingTo: '/mnt/films2' } : detail,
    })
  })
  await page.goto(`/films/${film.id}`)
  await page.getByRole('button', { name: `Edit ${film.title}` }).click()
  const edit = page.getByRole('dialog', { name: `Edit ${film.title}` })
  const root = edit.getByRole('combobox', { name: /Root folder/ })
  await root.selectOption({
    label: (await root.getByRole('option', { name: /^\/mnt\/films2/ }).textContent())!,
  })
  await expect(edit.getByText('Move 1 film to /mnt/films2?')).toBeVisible()
  await expect(edit.getByText(/Saving starts the move; it can't be undone/)).toBeVisible()
  await axe(page, 'moving a film: Edit')
  await edit.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(edit).toBeHidden()
  expect(puts.at(-1)).toMatchObject({ rootFolderId: 9901 })
  await expect(page.getByText(/◐ Moving to\s*\/mnt\/films2/).first()).toBeVisible()
  // Edit again: where it's going, and no other folder offered meanwhile.
  await page.getByRole('button', { name: `Edit ${film.title}` }).click()
  await expect(edit.getByRole('status')).toContainText('Moving to /mnt/films2')
  await expect(edit.getByRole('combobox', { name: /Root folder/ })).toHaveCount(0)
  // Saving other settings sends no folder.
  await edit.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(edit).toBeHidden()
  expect(puts.at(-1)).not.toHaveProperty('rootFolderId')
})

const artistFolder = {
  id: 9700,
  kind: 'music',
  path: '/media/music/The Northern Arc',
  loose: false,
  name: 'The Northern Arc',
  title: 'The Northern Arc',
  year: 0,
  quality: '',
  size: 900 * MB,
  files: 28,
  status: 'new',
  note: '',
  foundAt: 1,
  matchTmdbId: 0,
  matchTitle: '',
  matchYear: 0,
  matchPoster: '',
  confidence: 0,
  canAdd: true,
}

test('item 105: an artist folder on Found on disk, and "On Plex" on a title page', async ({ page }) => {
  test.setTimeout(90_000)
  await login(page)
  const adds: unknown[] = []
  await page.route('**/api/v1/library/found', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback()
    await route.fulfill({ json: { mode: 'ask', newCount: 1, items: [artistFolder] } })
  })
  await page.route(`**/api/v1/library/found/${artistFolder.id}/add`, async (route) => {
    adds.push(route.request().postDataJSON())
    await route.fulfill({
      json: {
        kind: 'artist',
        id: 1,
        title: 'The Northern Arc',
        path: artistFolder.path,
        linked: 18,
        unlinked: 10,
        moved: false,
        summary:
          'Added The Northern Arc from disk · 2 album folders matched (18 files) · 1 folder didn’t match an album',
      },
    })
  })
  await page.route(
    (u) => u.pathname === '/api/v1/music/lookup',
    async (route) => {
      await route.fulfill({
        json: [
          {
            mbid: 'mb-arc-bristol',
            name: 'The Northern Arc',
            sortName: 'Northern Arc, The',
            type: 'Group',
            country: 'GB',
            disambiguation: 'Bristol band',
            begin: '1998',
            genres: [],
            score: 100,
          },
        ],
      })
    },
  )

  await page.goto('/library/found')
  const row = page.getByRole('article', { name: 'The Northern Arc' })
  await expect(row).toContainText('Matched by name when added')
  await expect(row).not.toContainText('added from Music')
  await expect(row.getByRole('combobox', { name: 'Follow' })).toHaveValue('existing')
  await axe(page, 'Found on disk: an artist folder')
  // Match to… searches MusicBrainz; Escape closes it and gives focus back.
  const match = row.getByRole('button', { name: 'Match to…' })
  await match.click()
  const sheet = page.getByRole('dialog', { name: 'Match The Northern Arc' })
  await expect(sheet.getByText('Group · GB · since 1998 · Bristol band')).toBeVisible()
  await axe(page, 'Found on disk: Match to… for an artist')
  await page.keyboard.press('Escape')
  await expect(sheet).toBeHidden()
  await expect(match).toBeFocused()
  await row.getByRole('combobox', { name: 'Follow' }).selectOption('all')
  await row.getByRole('button', { name: 'Add The Northern Arc' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Added The Northern Arc from disk' })).toBeVisible()
  expect(adds).toEqual([{ monitor: 'all' }])
  await expect(page.getByRole('link', { name: 'Open The Northern Arc' })).toHaveAttribute(
    'href',
    /\/music\/1$/,
  )

  // A film on disk, not in the library, that Plex already has: Oyster Almanac,
  // a quiet film of this spec's own in TMDB's fakes (Saltmarsh is phase 6's).
  await page.route(
    (u) => u.pathname === '/api/v1/library/found/title',
    async (route) => {
      await route.fulfill({
        json: {
          ...artistFolder,
          id: 9701,
          kind: 'film',
          path: '/media/films/Oyster Almanac (2026)',
          name: 'Oyster Almanac (2026)',
          title: 'Oyster Almanac',
          year: 2026,
          matchTmdbId: 812032,
          matchTitle: 'Oyster Almanac',
          matchYear: 2026,
          confidence: 96,
        },
      })
    },
  )
  let asked = ''
  await page.route(
    (u) => u.pathname === '/api/v1/play/title',
    async (route) => {
      asked = route.request().url()
      await route.fulfill({
        json: {
          prefer: 'jellyfin',
          links: [
            { serverId: 1, kind: 'plex', server: 'Harbour House', url: 'http://plex.test/web/index.html' },
          ],
        },
      })
    },
  )
  await page.goto('/title/film/812032')
  await expect(page.getByText('On disk, not in the library')).toBeVisible()
  const onPlex = page.getByRole('link', { name: /^On Plex/ })
  await expect(onPlex).toBeVisible()
  await expect(onPlex).toHaveAttribute('href', 'http://plex.test/web/index.html')
  await expect(onPlex).toContainText('●')
  expect(asked).toMatch(/kind=film/)
  expect(asked).toMatch(/tmdbId=812032/)
  await axe(page, 'a title on disk that Plex has')
})
