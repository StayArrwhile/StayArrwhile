import { expect, test } from '@playwright/test'
import { axe, ensureProfile, login, openPalette, openTab, showGrid, titleMenu } from './helpers'

// Phase 4: series and the Forecast through the UI, against the fakes and on
// the fixtures' clock (Fri 20 Nov 2026, 10:58 London), with axe on every
// new route. The phase 3 spec has imported the fixture Sonarr series.
test.describe.configure({ mode: 'serial' })

test('series: the grid, an anime series added with ⌘K, manual search, grab and import', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  // v0.2.6 (field notes 55): its own profile, so the grab doesn't depend
  // on which profiles earlier specs left (on a fresh server the phase 3
  // import replaces the unused HD-1080p with the fixture Radarr one, whose
  // "No-RlsGroup" format scores nearly every title at -10000; with phase
  // 2's 10k seed first it's kept). Any's qualities, no formats, no seeders.
  await ensureProfile(page, 'E2E series', 'Any')
  await page.goto('/series')
  await expect(page.getByRole('heading', { name: 'Series', level: 1 })).toBeVisible()
  await axe(page, '/series (rows)')
  await showGrid(page)
  // The series the importer carried from Sonarr are in the library now.
  await expect(
    page.getByRole('list', { name: 'Series' }).getByText('Undertow', { exact: true }),
  ).toBeVisible()
  await axe(page, '/series')

  const palette = await openPalette(page)
  await palette.getByRole('combobox').fill('Kite Runner')
  await palette.getByRole('option', { name: /Kite Runner Hana.*Not in library/ }).click()
  await axe(page, '⌘K add series preview')
  // v0.3.2 (item 56): "Add with…" picks the profile; every season is
  // switched on to start with.
  await palette.getByRole('button', { name: 'Add Kite Runner Hana with…' }).click()
  const add = page.getByRole('dialog', { name: 'Add Kite Runner Hana' })
  await add.getByLabel('Quality profile', { exact: true }).selectOption({ label: 'E2E series' })
  await expect(add.getByRole('switch', { name: 'Season 2', exact: true })).toHaveAttribute(
    'aria-checked',
    'true',
  )
  await axe(page, 'Add with… (a series)')
  await add.getByRole('button', { name: 'Add', exact: true }).click()

  await expect(page).toHaveURL(/\/title\/series\/91008$/)
  await expect(page.getByRole('heading', { name: 'Kite Runner Hana', level: 1 })).toBeVisible()
  const seasons = page.getByRole('tablist', { name: 'Season' })
  await expect(seasons.getByRole('tab')).toHaveCount(2)
  await axe(page, 'a series’ page')

  // Season 2, episode 7 is absolute 19: a manual search finds the
  // SubsPlease release by its absolute number.
  await seasons.getByRole('tab', { name: /^Season 2/ }).click()
  const eps = page.getByRole('tabpanel')
  await expect(eps.getByText('#19')).toBeVisible()
  await page.getByRole('button', { name: 'Search releases for episode 7, Episode 7' }).click()
  await expect(page).toHaveURL(/\/title\/series\/91008\/releases$/)
  const table = page.getByRole('region', { name: 'Releases' })
  const release = '[SubsPlease] Kite Runner Hana - 19 (1080p) [ABCD1234].mkv'
  await expect(table.getByText(release)).toBeVisible({ timeout: 30_000 })
  await axe(page, 'a series’ Releases tab')
  await table.getByRole('button', { name: `Grab now: ${release}` }).click()
  await expect(page.getByText('Grabbed', { exact: true })).toBeVisible()
  // Grabbed → downloaded → imported, live over SSE.
  await openTab(page, 'Episodes')
  await seasons.getByRole('tab', { name: /^Season 2/ }).click()
  const row = page.locator('[data-episode="7"]')
  await expect(row.getByText('Here', { exact: true })).toBeVisible({ timeout: 60_000 })
  // Item 103: what the file is, is in the opened row (the season says what
  // its files share once, above the list).
  await row.getByRole('button').first().click()
  await expect(row.getByText('1080p TV (HDTV-1080p)')).toBeVisible()
  await openTab(page, 'History')
  await expect(page.getByRole('region', { name: 'History' }).getByText('Docked').first()).toBeVisible()

  // Edit: monitoring, type and season packs are all on the dialog.
  await titleMenu(page, 'Kite Runner Hana', 'Edit')
  const edit = page.getByRole('dialog', { name: 'Edit Kite Runner Hana' })
  await expect(edit.getByLabel('Series type')).toHaveValue('anime')
  await axe(page, 'edit series dialog')
  await edit.getByRole('button', { name: 'Cancel' }).click()
})

test('forecast: three lanes, a storm warning fixed and undone, the iCal feed', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  // A daily show and a 4K-only film released digitally next Tuesday.
  for (const [term, option, profile] of [
    ['Evening Tide', /The Evening Tide.*Not in library/, 'HD-1080p'],
    ['Halcyon', /Halcyon Road.*Not in library/, 'UHD-2160p'],
  ] as const) {
    await page.goto('/')
    const palette = await openPalette(page)
    await palette.getByRole('combobox').fill(term)
    await palette.getByRole('option', { name: option }).click()
    const name = term === 'Evening Tide' ? 'The Evening Tide' : 'Halcyon Road'
    await palette.getByRole('button', { name: `Add ${name} with…` }).click()
    const add = page.getByRole('dialog', { name: `Add ${name}` })
    await add.getByLabel('Quality profile').selectOption({ label: profile })
    if (term === 'Evening Tide') {
      // Future episodes only: its one season switched off, Future seasons left on.
      await add.getByRole('switch', { name: /^Season 2026/ }).click()
      await expect(add.getByText('Only episodes that haven’t aired yet will be followed.')).toBeVisible()
    }
    await add.getByRole('button', { name: 'Add', exact: true }).click()
    await expect(page).toHaveURL(/\/title\/(series|film)\/\d+$/)
  }

  await page.goto('/forecast')
  await expect(page.getByRole('heading', { name: 'Coming up', level: 1 })).toBeVisible()
  await expect(page.getByText('Fri 20 – Thu 26 November 2026')).toBeVisible()
  // v0.3.3: the days with something due, as columns; the lanes are a filter.
  const cal = page.getByRole('region', { name: /^The week, day by day/ })
  for (const lane of ['All', 'Series', 'Films', 'Music'])
    await expect(page.getByRole('group', { name: 'Show' }).getByRole('button', { name: lane })).toBeVisible()
  await expect(cal.getByText('The Evening Tide').first()).toBeVisible()
  await expect(cal.getByRole('link', { name: /Halcyon Road.*4K unlikely day one/ })).toBeVisible()

  const storm = page.getByRole('article', { name: 'Halcyon Road' })
  await expect(storm.getByText('▲ Storm warning')).toBeVisible({ timeout: 30_000 })
  await expect(storm.getByText(/day-one digital releases are usually 1080p/)).toBeVisible()
  await axe(page, '/forecast')
  await storm.getByRole('button', { name: 'Accept 1080p, upgrade to 4K later' }).click()
  await expect(storm.getByRole('status')).toContainText(
    'Fixed · Halcyon Road will take WEBDL-1080p on Tuesday',
  )
  await expect(cal.getByRole('link', { name: /Halcyon Road.*1080p first, upgrade later/ })).toBeVisible()
  await axe(page, '/forecast (fixed)')
  await storm.getByRole('button', { name: 'Undo' }).click()
  await expect(storm.getByRole('button', { name: 'Accept 1080p, upgrade to 4K later' })).toBeVisible()

  // Next week and back.
  await page.getByRole('button', { name: 'Next week' }).click()
  await expect(page.getByText('Fri 27 November – Thu 3 December 2026')).toBeVisible()
  await page.getByRole('button', { name: 'This week' }).click()
  await expect(page.getByText('Fri 20 – Thu 26 November 2026')).toBeVisible()

  // The calendar feed: its address carries the API key; it's RFC 5545.
  await page.getByRole('button', { name: 'Calendar feed (iCal)' }).click()
  const addr = page.getByLabel('Subscribe from a calendar app')
  await expect(addr).toHaveValue(/\/feeds\/calendar\.ics\?apikey=/)
  const url = new URL(await addr.inputValue())
  const res = await page.request.get(url.pathname + url.search)
  expect(res.status()).toBe(200)
  const ics = await res.text()
  expect(ics.startsWith('BEGIN:VCALENDAR\r\nVERSION:2.0\r\n')).toBe(true)
  expect(ics).toContain('SUMMARY:Halcyon Road (digital release)')
  for (const line of ics.split('\r\n')) expect(new TextEncoder().encode(line).length).toBeLessThanOrEqual(75)

  // The owner's Home shows the same week, with the warning.
  await page.goto('/')
  // (v0.3.3: "Tonight and this week", days with something due.)
  const strip = page.getByRole('region', { name: 'Tonight and this week' })
  await expect(strip.getByText('Halcyon Road')).toBeVisible()
  await expect(strip.getByText('▲ 4K unlikely day one')).toBeVisible()
  await expect(page.getByRole('heading', { name: /^Harbour board/ })).toBeVisible()
  await axe(page, '/ (overview with titles)')
})

test('phone layout (390 px): series and forecast pages fit the screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  const fits = async (what: string) => {
    const { sw, vw } = await page.evaluate(() => ({
      sw: document.documentElement.scrollWidth,
      vw: document.documentElement.clientWidth,
    }))
    expect(sw, `${what} is wider than the screen`).toBeLessThanOrEqual(vw)
    await axe(page, `${what} at 390 px`)
  }
  await page.goto('/series')
  await expect(page.getByRole('heading', { name: 'Series', level: 1 })).toBeVisible()
  await fits('/series')
  await showGrid(page)
  await page.getByRole('list', { name: 'Series' }).getByRole('link').first().click()
  // The series opens over the grid, at its own address (v0.3.2).
  await expect(page).toHaveURL(/\/title\/series\/\d+$/)
  await expect(page.getByRole('dialog').getByRole('heading', { level: 2 }).first()).toBeVisible()
  await fits('a series over the grid')
  // Opened directly, it is a page.
  await page.reload()
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await fits('a series’ page')
  await page.goto('/forecast')
  await expect(page.getByRole('heading', { name: 'Coming up', level: 1 })).toBeVisible()
  await fits('/forecast')
  await page.goto('/')
  await expect(page.getByRole('region', { name: 'Tonight and this week' })).toBeVisible()
  await fits('/ (Home)')
})
