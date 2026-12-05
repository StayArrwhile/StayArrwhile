import { expect, test } from '@playwright/test'
import { axe, login, showGrid } from './helpers'

// v0.1.4: fixes from the owner's real-world testing (docs/field-notes.md,
// items 16 to 20).
test.describe.configure({ mode: 'serial' })

// Item 19: click a column heading to sort by it, again to reverse it. The
// heading is a button with aria-sort, a visible ▲/▼ and the direction in
// words; the Sort menu agrees, and the sort survives a reload.
test('films: column headings sort on the server, in step with the Sort menu and the address', async ({
  page,
}) => {
  await login(page)
  await page.goto('/films')
  await page.getByRole('button', { name: 'Dense table' }).click()
  const table = page.getByRole('table', { name: 'Films' })
  const heading = (name: string) => table.getByRole('columnheader', { name: new RegExp(`^${name}`) })
  const firstTitle = () => table.getByRole('row').nth(1).getByRole('link').first().textContent()

  await table.getByRole('button', { name: /^Title/ }).click()
  await expect(page).toHaveURL(/sort=title&dir=asc/)
  await expect(heading('Title')).toHaveAttribute('aria-sort', 'ascending')
  await expect(heading('Title')).toContainText('▲')
  await expect(page.getByLabel('Sort')).toHaveValue('title')
  await expect(page.getByRole('status').filter({ hasText: /sorted by title A–Z/ })).toBeVisible()
  const az = await firstTitle()

  await table.getByRole('button', { name: /^Title/ }).click()
  await expect(page).toHaveURL(/sort=title&dir=desc/)
  await expect(heading('Title')).toHaveAttribute('aria-sort', 'descending')
  await expect(heading('Title')).toContainText('▼')
  await expect.poll(firstTitle).not.toBe(az)
  const za = await firstTitle()

  // A reload keeps it.
  await page.reload()
  await expect(heading('Title')).toHaveAttribute('aria-sort', 'descending')
  await expect.poll(firstTitle).toBe(za)

  // The Sort menu moves the headings too; Size starts largest first.
  await page.getByLabel('Sort').selectOption('size')
  await expect(heading('Size')).toHaveAttribute('aria-sort', 'descending')
  await expect(heading('Title')).not.toHaveAttribute('aria-sort')
  // And the new columns sort: Status, Quality, Profile.
  for (const col of ['Status', 'Quality', 'Profile']) {
    await table.getByRole('button', { name: new RegExp(`^${col}`) }).click()
    await expect(heading(col)).toHaveAttribute('aria-sort', /ascending|descending/)
  }
  // Item 17: the Profile cell keeps to one line, with the full name on hover.
  const cell = table.getByRole('row').nth(1).getByRole('cell').nth(5).locator('span').first()
  await expect(cell).toHaveClass(/truncate/)
  await axe(page, '/films (table, sorted by a heading)')
  await page.getByRole('button', { name: 'Poster grid' }).click()
})

// Item 17: search one wanted film, or all the wanted films shown, from
// the list; Detail says when it was searched instead of "searching".
test('films: search one wanted film or all wanted films shown', async ({ page }) => {
  // The wanted "Thunder Harbour" films are phase 2's seed, which never
  // grab. The README's run (E2E_MEDIA) leaves the seed out, so the one left
  // is a fixture film whose search grabs a release, and it leaves the
  // wanted list before "Search all wanted" is pressed (v0.4.0).
  test.skip(!!process.env.E2E_MEDIA, 'needs phase 2’s seed (not in the README run)')
  await login(page)
  await page.goto('/films?state=wanted')
  await page.getByLabel('Title', { exact: true }).fill('Thunder Harbour')
  const all = page.getByRole('button', { name: /^Search all wanted \(\d+\)$/ })
  // The title filter applies after a short pause: wait until the count is
  // the filtered one (tens, not the thousands of demo films).
  await expect(all).toHaveText(/^Search all wanted \(\d{1,2}\)$/, { timeout: 15_000 })
  await expect(
    page.getByRole('status').filter({ hasText: /^Showing \d{1,2} of \d{1,2} · wanted/ }),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Dense table' }).click()
  const table = page.getByRole('table', { name: 'Films' })
  const row = table.getByRole('row').nth(1)
  await expect(row).toContainText(/not searched yet|searched (just now|.* ago)/)
  await expect(table).not.toContainText('searching')
  const one = row.getByRole('button', { name: /^Search for / })
  await one.click()
  await expect(row.getByRole('button', { name: /^Queued: search for / })).toBeVisible()
  await all.click()
  await expect(page.getByRole('status').filter({ hasText: '✓ Queued' })).toBeVisible()
  await axe(page, '/films?state=wanted (table)')
  await page.getByRole('button', { name: 'Poster grid' }).click()
})

// Item 19 on the DataTable lists: Activity's history and Settings · Users.
test('tables: Activity history and Users sort by their headings', async ({ page }) => {
  await login(page)
  await page.goto('/activity')
  const hist = page.getByRole('table', { name: 'Recent history' })
  await hist.getByRole('button', { name: /^Time/ }).click()
  await expect(hist.getByRole('columnheader', { name: /^Time/ })).toHaveAttribute('aria-sort', 'descending')
  await expect(page).toHaveURL(/sort=time&dir=desc/)
  await page.goto('/settings/users')
  const users = page.getByRole('table', { name: 'Users' })
  await users.getByRole('button', { name: /^User/ }).click()
  await expect(users.getByRole('columnheader', { name: /^User/ })).toHaveAttribute('aria-sort', 'ascending')
  await page.reload()
  await expect(users.getByRole('columnheader', { name: /^User/ })).toHaveAttribute('aria-sort', 'ascending')
  await axe(page, '/settings/users (sorted)')
})

// Item 18: "Missing albums" lists the albums themselves, each with Search
// and Manual search; the artist badge says how many are on disk.
test('music: Missing albums is an album grid with Search and Manual search', async ({ page }) => {
  await login(page)
  await page.goto('/music')
  await showGrid(page)
  // The badge says how many are on disk, as a symbol and words.
  await expect(page.getByRole('list', { name: 'Artists' })).toContainText(/Here|Partly here|Wanted|on disk/)
  await page.getByRole('button', { name: /^Missing albums/ }).click()
  await expect(page).toHaveURL(/missing=true/)
  const grid = page.getByRole('list', { name: 'Missing albums' })
  await expect(grid).toBeVisible()
  const first = grid.getByRole('listitem').first()
  await expect(first.getByRole('button', { name: /^Search for / })).toBeVisible()
  await expect(page.getByRole('button', { name: /^Search all missing \(\d+\)$/ })).toBeVisible()
  await axe(page, '/music?missing=true')
  await first.getByRole('button', { name: /^Search for / }).click()
  await expect(first.getByRole('button', { name: /^Queued: search for / })).toBeVisible()
  await first.getByRole('link', { name: /^Manual search for / }).click()
  await expect(page).toHaveURL(/\/music\/\d+\?album=\d+&manual=true/)
  await expect(page.locator('#album-search-h')).toBeVisible({ timeout: 30_000 })
})

// Item 16: an artist's profile, metadata profile and discography setting
// can be changed after adding; "Profile · …" opens the same form.
test('music: Edit artist changes the profile and allows discography packs', async ({ page }) => {
  await login(page)
  await page.goto('/music')
  await showGrid(page)
  await page.getByRole('list', { name: 'Artists' }).getByRole('link').first().click()
  await page.getByRole('button', { name: /^Profile · / }).click()
  const dialog = page.getByRole('dialog', { name: /^Edit / })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByLabel('Quality profile', { exact: true })).toHaveValue(/\d+/)
  await expect(dialog.getByLabel('Metadata profile', { exact: true })).toHaveValue(/\d+/)
  const packs = dialog.getByRole('switch', { name: /Allow discography packs/ })
  await expect(packs).toHaveAttribute('aria-checked', 'false')
  await axe(page, 'Edit artist')
  await packs.click()
  await dialog.getByLabel('Quality profile', { exact: true }).selectOption({ label: 'MP3 and AAC' })
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('button', { name: 'Profile · MP3 and AAC' })).toBeVisible()
  await page.getByRole('button', { name: 'Edit', exact: true }).click()
  await expect(
    page.getByRole('dialog', { name: /^Edit / }).getByRole('switch', { name: /Allow discography packs/ }),
  ).toHaveAttribute('aria-checked', 'true')
  await page.keyboard.press('Escape')
})

// Item 20: every root folder kind has its default profile.
test('media management: TV and Music roots take a default profile', async ({ page }) => {
  await login(page)
  await page.goto('/settings/media')
  // v0.3.3: a SettingsGroup, its anchor the On this page link's.
  const roots = page.locator('#root-folders')
  await expect(roots).toBeVisible()
  const selects = roots.getByLabel('Default profile')
  expect(await selects.count()).toBeGreaterThanOrEqual(3)
  await axe(page, '/settings/media')
})
