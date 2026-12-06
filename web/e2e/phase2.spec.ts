import { expect, test } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import { axe, call, login, openPalette, openTab, showGrid, titleMenu, waitForJob } from './helpers'

// Phase 2: films end to end through the UI against the fakes (TMDB,
// Torznab, qBittorrent), plus axe-core on every new route.
test.describe.configure({ mode: 'serial' })

const fakes = process.env.E2E_FAKES_HOST ?? '127.0.0.1'

test('connect TMDB, an indexer and a download client', async ({ page }) => {
  await login(page)

  await page.goto('/settings/general')
  await page.getByLabel('TMDB API key').fill('not-the-key')
  await page.getByRole('button', { name: 'Check and save' }).click()
  await expect(page.getByText(/TMDB didn't accept this key/)).toBeVisible()
  await page.getByLabel('TMDB API key').fill('fake-tmdb-key-0000000000000000')
  await page.getByRole('button', { name: 'Check and save' }).click()
  await expect(page.getByText('TMDB connected')).toBeVisible()

  // Phase 5 moved indexers to their own screen (D2Indexers) with an add panel.
  await page.goto('/indexers')
  await expect(page.getByText(/^No indexers yet\./)).toBeVisible()
  await axe(page, '/indexers (empty)')
  await page.getByRole('button', { name: 'Add indexer' }).click()
  const ix = page.getByRole('dialog', { name: 'Add indexer' })
  await ix.getByRole('button', { name: 'Or connect by address (Newznab / Torznab)' }).click()
  await ix.getByLabel('Type', { exact: true }).selectOption('torznab')
  await ix.getByLabel('Name', { exact: true }).fill('Lighthouse')
  await ix.getByLabel('API URL', { exact: true }).fill(`http://${fakes}:7703`)
  await ix.getByLabel('API key', { exact: true }).fill('fake-torznab-key')
  await axe(page, 'add indexer panel')
  await ix.getByRole('button', { name: 'Test and save' }).click()
  await expect(page.getByText('Torznab · torrents · priority 25')).toBeVisible()
  await axe(page, '/indexers')

  await page.goto('/settings/connections')
  await axe(page, '/settings/connections (empty)')
  await page.getByRole('button', { name: 'Add qBittorrent' }).click()
  const cl = page.getByRole('dialog', { name: 'Add qBittorrent' })
  await cl.getByLabel('Host', { exact: true }).fill(fakes)
  await cl.getByLabel('Port', { exact: true }).fill('7705')
  await cl.getByLabel('Password', { exact: true }).fill('wrong')
  await cl.getByRole('button', { name: 'Save' }).click()
  await expect(cl.getByText(/The connection test failed/).first()).toBeVisible()
  await cl.getByLabel('Password', { exact: true }).fill('fake-qbit-pass')
  await cl.getByRole('button', { name: 'Test' }).click()
  await expect(cl.getByText('Connected · v5.1.0')).toBeVisible()
  await cl.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('qBittorrent · torrents')).toBeVisible()
  // Against the container, the fakes report host paths the server sees
  // elsewhere: map them, as an owner with a remote client would.
  const serverDownloads = process.env.E2E_SERVER_DOWNLOADS
  if (serverDownloads) {
    await page.getByLabel('Client host', { exact: true }).fill(fakes)
    await page.getByLabel('Remote path', { exact: true }).fill(process.env.E2E_FAKES_DOWNLOADS!)
    await page.getByLabel('Local path', { exact: true }).fill(serverDownloads)
    await page.getByRole('button', { name: 'Add mapping' }).click()
    await expect(page.getByRole('button', { name: /^Remove mapping / })).toBeVisible()
  }
  await axe(page, '/settings/connections')

  await page.goto('/settings/media')
  await expect(page.getByRole('heading', { name: 'Root folders' })).toBeVisible()
  await axe(page, '/settings/media')
  // The fakes write small files; treat anything over 1 MB as a real film.
  await page.getByLabel('Sample size (MB)').fill('1')
  // Their releases are tens of GB on paper (sparse files, no room taken),
  // but the free-space floor (100 GB) and Save disk space (below three and
  // two times it) measure the real disk under the run's folder. A machine
  // with less room than that refused every grab: a GitHub runner has about
  // 87 GB free once the image is built. At 0, the machine's disk never
  // decides what the suite grabs.
  await page.getByLabel('Free-space floor (GB)').fill('0')
  await page.getByRole('button', { name: 'Save settings' }).click()
  await expect(page.getByRole('status').filter({ hasText: /^\W*Saved$/ })).toBeVisible()
})

test('add Northlight with ⌘K: grabbed, downloaded and imported', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  await page.goto('/films')
  await expect(page.getByText('No films yet')).toBeVisible()
  await axe(page, '/films (empty)')

  const palette = await openPalette(page)
  await palette.getByRole('combobox').fill('Northlight')
  await palette.getByRole('option', { name: /Northlight.*Not in library/ }).click()
  await axe(page, '⌘K add preview')
  // v0.3.2 (item 56): the arrow beside Add opens "Add with…", the one
  // dialog for adding a title wherever Add appears.
  await palette.getByRole('button', { name: 'Add Northlight with…' }).click()
  const add = page.getByRole('dialog', { name: 'Add Northlight' })
  // v0.2.1: the remux is in Best Quality (UHD-2160p is WEB and Blu-ray only).
  await add.getByLabel('Quality profile').selectOption({ label: 'Best Quality' })
  await axe(page, 'Add with… (a film)')
  await add.getByRole('button', { name: 'Add', exact: true }).click()

  // The title's own page (v0.3.2: one page per title, by its TMDB id).
  await expect(page).toHaveURL(/\/title\/film\/812001$/)
  await expect(page.getByRole('heading', { name: 'Northlight', level: 1 })).toBeVisible()
  // Grabbed → downloading → imported, live over SSE.
  await expect(page.getByText('In your library · cutoff met')).toBeVisible({ timeout: 90_000 })
  const copy = page.locator('[data-copy-panel]')
  await expect(copy.getByText('Remux-2160p').first()).toBeVisible()
  await expect(copy.getByText('Cutoff met')).toBeVisible()
  await axe(page, 'a film’s page')

  // The owner's tools are tabs: Releases, from More.
  await titleMenu(page, 'Northlight', 'Search releases')
  await expect(page).toHaveURL(/\/title\/film\/812001\/releases$/)
  await page.getByRole('button', { name: 'Search now' }).click()
  const table = page.getByRole('region', { name: 'Releases' })
  await expect(table.getByText(/isn't allowed in profile Best Quality/).first()).toBeVisible()
  await expect(table.getByText(/Wrong language: German, profile wants English/)).toBeVisible()
  await axe(page, 'a film’s Releases tab')

  await openTab(page, 'History')
  const history = page.getByRole('region', { name: 'History' })
  await expect(history.getByText('Docked').first()).toBeVisible()
  await axe(page, 'a film’s History tab')

  await page.goto('/activity')
  await expect(page.getByRole('heading', { name: 'Activity', level: 1 })).toBeVisible()
  await expect(page.getByRole('heading', { name: /Needs you/ })).toBeVisible()
  await expect(
    page.getByRole('region', { name: 'Recent history' }).getByText('Northlight').first(),
  ).toBeVisible()
  await axe(page, '/activity')
})

test('films grid stays virtualised with 10,000 films', async ({ page }) => {
  test.skip(!!process.env.E2E_BASE_URL, 'seeds the database directly; local server only')
  // The README's screens (E2E_MEDIA) show the fixture library, not 10,000 made-up films.
  test.skip(!!process.env.E2E_MEDIA, 'not while taking the README screenshots')
  // The binary e2e/global-setup.ts built (or `go run`, without it).
  const bin = process.env.E2E_BIN
  execFileSync(
    bin ?? 'go',
    [
      ...(bin ? [] : ['run', './cmd/stayarrwhile']),
      'seed',
      '--fixtures',
      'testdata/fixtures/fixtures.json',
      '--demo-films',
      '10000',
    ],
    {
      cwd: '..',
      env: {
        ...process.env,
        STAYARR_CONFIG: process.env.E2E_CONFIG_DIR!,
        STAYARR_MEDIA: process.env.E2E_MEDIA_DIR!,
        STAYARR_LOG_LEVEL: 'warn',
        // Seed on the fixtures' clock, like the server (playwright.config.ts).
        STAYARR_DEV: '1',
        STAYARR_FAKE_NOW: process.env.E2E_FIXTURE_NOW!,
      },
      stdio: 'pipe',
    },
  )
  await login(page)
  // The seed's files are made up: one minute after a fresh install starts,
  // its first disk scan takes them off disk (about ten seconds for these
  // 10,000), and the newest of these films becomes the first wanted card on
  // Films. Depending on the runner, that landed in the middle of the tests
  // below or not. The scan runs here instead, so every test after this one
  // sees what it leaves.
  test.setTimeout(120_000)
  await call(page, 'POST', '/system/schedules/disk_scan/run')
  await waitForJob(page, 'disk_scan')
  const started = Date.now()
  await page.goto('/films')
  // Films opens in Rows (v0.3.0); the grid is one click away.
  await showGrid(page)
  await expect(page.getByText(/Showing 120 of 10001/)).toBeVisible()
  const firstPageMs = Date.now() - started
  expect(firstPageMs).toBeLessThan(5_000)
  const grid = page.getByRole('list', { name: /Films, 10001/ })
  // Only the rows near the viewport exist in the DOM.
  expect(await grid.getByRole('listitem').count()).toBeLessThan(200)
  await axe(page, '/films (10k, grid)')

  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
  // Jumping to the end loads only the last page, not the 80 before it.
  await expect(grid.getByRole('link', { name: /Thunder Harbour 9999/ })).toBeVisible({ timeout: 20_000 })
  expect(await grid.getByRole('listitem').count()).toBeLessThan(200)

  await page.evaluate(() => window.scrollTo(0, 0))
  await page.getByRole('button', { name: 'Dense table' }).click()
  const table = page.getByRole('table', { name: 'Films' })
  await expect(table.getByRole('row').nth(1)).toBeVisible()
  expect(await table.getByRole('row').count()).toBeLessThan(120)
  await axe(page, '/films (10k, table)')
  await page.getByRole('button', { name: 'Poster grid' }).click()
})

test('profiles: the score preview follows unsaved edits', async ({ page }) => {
  await login(page)
  await page.goto('/profiles')
  // v0.2.1: the remux sample is allowed in Best Quality (UHD-2160p is WEB and Blu-ray).
  await page.getByRole('button', { name: /^Best Quality/ }).click()
  await page.getByRole('button', { name: 'UHD remux' }).click()
  await expect(page.getByText('● Would grab')).toBeVisible()
  await axe(page, '/profiles')
  await page.getByLabel('Minimum score').fill('500')
  await expect(page.getByText('✕ Would reject')).toBeVisible()
  await expect(page.getByText(/below the profile minimum of 500/)).toBeVisible()
  await page.getByRole('button', { name: 'Discard changes' }).click()
  await expect(page.getByText('● Would grab')).toBeVisible()
})

test('phone layout (390 px): phase 2 pages fit the screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  const fits = async (what: string) => {
    // Wide tables scroll inside their own region; the page itself never does.
    const { sw, vw } = await page.evaluate(() => ({
      sw: document.documentElement.scrollWidth,
      vw: document.documentElement.clientWidth,
    }))
    expect(sw, `${what} is wider than the screen`).toBeLessThanOrEqual(vw)
    await axe(page, `${what} at 390 px`)
  }
  await page.goto('/films')
  await expect(page.getByRole('heading', { name: 'Films', level: 1 })).toBeVisible()
  await fits('/films (rows)')
  await showGrid(page)
  await expect(
    page
      .getByRole('list', { name: /^Films, / })
      .getByRole('listitem')
      .first(),
  ).toBeVisible()
  await fits('/films')
  // v0.2.4: on a phone the filters live in a sheet behind one button.
  await page.getByRole('button', { name: 'Filters', exact: true }).click()
  const sheet = page.getByRole('dialog', { name: 'Filters' })
  await sheet.getByLabel('Title', { exact: true }).fill('Northlight')
  await axe(page, '/films filter sheet at 390 px')
  await sheet.getByRole('button', { name: /^Show \d+ films?$/ }).click()
  await expect(sheet).toBeHidden()
  await expect(page.getByRole('button', { name: 'Filters, 1 on' })).toBeFocused()
  await page
    .getByRole('link', { name: /Northlight/ })
    .first()
    .click()
  // The film opens over the grid, at its own address (v0.3.2).
  await expect(page).toHaveURL(/\/title\/film\/812001$/)
  await expect(
    page
      .getByRole('dialog', { name: 'Northlight' })
      .getByRole('heading', { name: 'Northlight', level: 2 })
      .first(),
  ).toBeVisible()
  await fits('a film over the grid')
  // Opened directly, it is a page.
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Northlight', level: 1 })).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await fits('a film’s page')
  for (const [path, heading] of [
    ['/activity', 'Activity'],
    ['/profiles', 'Profiles'],
    ['/settings/media', 'Files and naming'],
    ['/settings/connections', 'Connections'],
    ['/indexers', 'Indexers'],
  ] as const) {
    await page.goto(path)
    await expect(page.getByRole('heading', { name: heading, level: 1 })).toBeVisible()
    await page.waitForTimeout(500) // let late data settle (SSE keeps the network busy)
    await fits(path)
  }
})
