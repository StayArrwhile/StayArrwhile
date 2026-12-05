import { expect, test, type Page } from '@playwright/test'
import { createHash } from 'node:crypto'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { axe, login, openPalette, showGrid } from './helpers'

// Phase 8: music through the UI, against the fake MusicBrainz (7727, one
// request a second or 503) and Cover Art Archive (7728), the phase 2 fake
// Torznab (7703, which carries synthetic FLAC albums) and fake qBittorrent.
// The phase 3 import brought the fixture Lidarr's 57 artists, among them
// The Northern Arc and Brightwater; this spec removes The Northern Arc
// (its files stay) and adds it again from MusicBrainz through ⌘K.
test.describe.configure({ mode: 'serial' })

const fakesHost =
  process.env.E2E_FAKES_HOST === 'host.docker.internal'
    ? '127.0.0.1'
    : (process.env.E2E_FAKES_HOST ?? '127.0.0.1')
const fakeMB = `http://${fakesHost}:7727`

type Artist = { id: number; name: string }
type AlbumCard = { id: number; title: string; state: string; cover: boolean }

async function artistId(page: Page, name: string) {
  const res = await page.request.get('/api/v1/music/artists')
  expect(res.ok()).toBe(true)
  return ((await res.json()) as Artist[]).find((a) => a.name === name)?.id
}

async function openArtist(page: Page, name: string) {
  const id = await artistId(page, name)
  expect(id, `${name} is in the library`).toBeTruthy()
  await page.goto(`/music/${id}`)
  await expect(page.getByRole('heading', { name, level: 1 })).toBeVisible()
  return id!
}

function albums(page: Page) {
  return page.locator('section[aria-labelledby="alb-h"]')
}

/** The fake MusicBrainz's own counter: every request it saw, and how many
 * came less than a second after the one before. */
async function mbCounter(page: Page) {
  const res = await page.request.get(`${fakeMB}/_fake/requests`)
  expect(res.ok()).toBe(true)
  return (await res.json()) as { requests: number; violations: number; minGapMs: number }
}

/** Hashes of the .flac files under dir (recursively), sorted. */
function flacHashes(dir: string): string[] {
  const out: string[] = []
  const walk = (d: string) => {
    for (const name of readdirSync(d)) {
      const p = join(d, name)
      if (statSync(p).isDirectory()) walk(p)
      else if (name.endsWith('.flac')) out.push(createHash('sha256').update(readFileSync(p)).digest('hex'))
    }
  }
  walk(dir)
  return out.sort()
}

test('music: ⌘K adds The Northern Arc from MusicBrainz, 6 albums with covers, inside the rate limit', async ({
  page,
}) => {
  test.setTimeout(180_000)
  await login(page)
  const origin = new URL(page.url()).origin

  // The grid has the fixture Lidarr's artists.
  await page.goto('/music')
  await expect(page.getByRole('heading', { name: 'Music', level: 1 })).toBeVisible()
  await axe(page, '/music (rows)')
  await showGrid(page)
  await expect(
    page.getByRole('list', { name: 'Artists' }).getByText('Brightwater', { exact: true }),
  ).toBeVisible()
  await axe(page, '/music')

  // Remove The Northern Arc (files stay on disk), then add it from MusicBrainz.
  const old = await artistId(page, 'The Northern Arc')
  if (old) {
    const del = await page.request.delete(`/api/v1/music/artists/${old}`, { headers: { Origin: origin } })
    expect(del.status()).toBe(204)
  }
  // Let the background refreshes of the imported artists drain first, so
  // the timing below is the add alone.
  await expect
    .poll(
      async () => {
        const a = await mbCounter(page)
        await page.waitForTimeout(2500)
        return (await mbCounter(page)).requests - a.requests
      },
      { timeout: 120_000, intervals: [0] },
    )
    .toBe(0)

  await page.goto('/music')
  const palette = await openPalette(page)
  await palette.getByRole('combobox').fill('Northern Arc')
  await palette.getByRole('option', { name: 'Find the artist “Northern Arc” on MusicBrainz' }).click()
  const add = page.getByRole('dialog', { name: 'Add an artist' })
  const results = add.getByRole('list', { name: 'MusicBrainz results' })
  await expect(results.getByRole('button', { name: /The Northern Line Band/ })).toBeVisible({
    timeout: 15_000,
  })
  await results.getByRole('button', { name: /^The Northern Arc/ }).click()
  await expect(add.getByLabel('Quality profile', { exact: true })).toHaveValue(/\d+/)
  await expect(add.getByLabel('Metadata profile', { exact: true }).locator('option:checked')).toHaveText(
    /Albums \+ EPs/,
  )
  await axe(page, 'add an artist dialog')
  // No search now: the albums' states stay as MusicBrainz left them.
  await add.getByRole('switch', { name: 'Search for missing albums once the track lists are in' }).click()
  const started = Date.now()
  await add.getByRole('button', { name: 'Add to library' }).click()

  await expect(page).toHaveURL(/\/music\/\d+$/)
  await expect(page.getByRole('heading', { name: 'The Northern Arc', level: 1 })).toBeVisible()
  // Six albums (Albums + EPs), each with its cover from the Cover Art Archive.
  const covers = albums(page).locator('img')
  await expect(albums(page).getByRole('button')).toHaveCount(6, { timeout: 10_000 })
  await expect(covers).toHaveCount(6, { timeout: 10_000 })
  await expect
    .poll(
      () => covers.evaluateAll((imgs) => imgs.filter((i) => (i as HTMLImageElement).naturalWidth > 0).length),
      {
        timeout: 10_000,
      },
    )
    .toBe(6)
  const took = Date.now() - started
  expect(took, '6 albums with covers in under 10 s').toBeLessThan(10_000)
  console.log(`The Northern Arc: 6 albums with covers in ${(took / 1000).toFixed(1)} s`)

  // The counter over the whole run: the phase 3 import refreshed all 57
  // fixture artists (the re-add above is answered from that 6 h cache; the
  // cold add is timed in TestNorthernArcAdded), and no two requests ever
  // came within a second of each other.
  const counter = await mbCounter(page)
  expect(counter.requests).toBeGreaterThanOrEqual(57)
  expect(counter.violations, 'requests less than 1 s apart').toBe(0)
  expect(counter.minGapMs).toBeGreaterThanOrEqual(1000)
  console.log(
    `MusicBrainz fake: ${counter.requests} requests, smallest gap ${counter.minGapMs} ms, ${counter.violations} too soon`,
  )
  const status = await (await page.request.get('/api/v1/music/status')).json()
  expect(status.intervalMs).toBe(1000)
  expect(status.backOffs).toBe(0)
  expect(status.userAgent).toMatch(/^StayArrwhile\/\S+ \( .+ \)$/)

  // The artist screen: hero, readout, coverage dial, album grid, tracks.
  await expect(page.getByText(/Nightswimmer.*Wednesday 25 November/)).toBeVisible()
  // v0.1.4 (field-notes item 16): "Profile · Lossless" opens Edit artist, so it is a button.
  await expect(page.getByRole('button', { name: 'Profile · Lossless' })).toBeVisible()
  await albums(page).getByRole('button').filter({ hasText: 'Glass Weather' }).click()
  const selected = page.getByRole('region', { name: 'Selected album' })
  await expect(selected.getByRole('heading', { name: 'Glass Weather' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Glass Weather tracks' }).getByRole('row')).toHaveCount(9)
  await expect(selected.getByLabel('Edition')).toBeVisible()
  await axe(page, '/music/:id')

  // General settings shows the same counter.
  await page.goto('/settings/general')
  await expect(page.getByText('Within the rate limit')).toBeVisible()
  await expect(page.getByText(/\d+ requests since start · 1 s between requests/)).toBeVisible()
  await axe(page, '/settings/general with the MusicBrainz counter')
})

test('music: a doubtful Glass Weather lands in Needs you with the tracks side by side', async ({ page }) => {
  test.setTimeout(180_000)
  await login(page)
  await openArtist(page, 'The Northern Arc')
  await albums(page).getByRole('button').filter({ hasText: 'Glass Weather' }).click()
  const selected = page.getByRole('region', { name: 'Selected album' })
  await selected.getByRole('button', { name: 'Manual search' }).click()
  const table = page.getByRole('region', { name: 'Releases' })
  // The discography pack is rejected by default.
  const pack = table.getByRole('row').filter({ hasText: 'The Northern Arc - Discography 2016-2024' })
  await expect(pack.getByText(/A discography pack, not this album/)).toBeVisible({ timeout: 30_000 })
  await axe(page, '/music/:id manual search')
  // This release's files are Tidewater's tracks: the import can't match them.
  await table
    .getByRole('button', {
      name: /^(Grab now|Grab|Override): The Northern Arc - Glass Weather \(2022\) \[FLAC\]$/,
    })
    .click()
  await expect(table.getByRole('button', { name: /^Grabbed: / })).toBeVisible()

  await page.goto('/activity')
  // v0.3.3: in Needs you (the queue's flight cards are articles too).
  const card = page
    .getByRole('region', { name: /^Needs you/ })
    .getByRole('article')
    .filter({ hasText: 'album · Glass Weather (2022)' })
  await expect(card).toBeVisible({ timeout: 90_000 })
  await expect(card.getByText(/^✕ \d+% confident$/)).toBeVisible()
  const compare = card.getByRole('region', { name: 'The Northern Arc: tracks and files side by side' })
  await expect(compare.getByRole('row')).toHaveCount(9)
  await expect(compare.getByRole('row').nth(1)).toContainText('Barometer Falling')
  await expect(compare.getByRole('row').nth(1)).toContainText('Tideline')
  await axe(page, '/activity with a track comparison')
  await card.getByRole('button', { name: 'Block and search again' }).click()
  await expect(card).toHaveCount(0)
})

test('music: Brightwater downloads, matches 11 of 11 tracks and imports untouched', async ({ page }) => {
  test.setTimeout(180_000)
  await login(page)
  const release = 'Brightwater-Brightwater-24BIT-96KHZ-WEB-FLAC-2026-GRP'
  const id = await openArtist(page, 'Brightwater')
  // v0.3.3: a cover is named by its title first ("Brightwater, Wanted, 2026 · …").
  const card = albums(page).getByRole('button', { name: /^Brightwater,/ })
  await card.click()
  const selected = page.getByRole('region', { name: 'Selected album' })
  await expect(selected.getByRole('heading', { name: 'Brightwater' })).toBeVisible()
  // Out today, so the release-day search may have fetched it already.
  const detail = (await (await page.request.get(`/api/v1/music/artists/${id}`)).json()) as {
    albums: AlbumCard[]
  }
  const album = detail.albums.find((a) => a.title === 'Brightwater')!
  if (album.state !== 'ondisk' && album.state !== 'downloading') {
    const follow = selected.getByRole('switch', { name: 'Follow this album' })
    if ((await follow.getAttribute('aria-checked')) !== 'true') await follow.click()
    await selected.getByRole('button', { name: 'Manual search' }).click()
    const table = page.getByRole('region', { name: 'Releases' })
    await table.getByRole('button', { name: new RegExp(`^(Grab now|Grab|Override): ${release}$`) }).click()
    await expect(table.getByRole('button', { name: `Grabbed: ${release}` })).toBeVisible()
    // v0.3.3: the search is the Releases tab; the tracks are on Albums.
    await page
      .getByRole('navigation', { name: 'Brightwater: sections' })
      .getByRole('link', { name: 'Albums', exact: true })
      .click()
  }
  const tracks = page.getByRole('region', { name: 'Brightwater tracks' })
  await expect(tracks.getByRole('row').filter({ hasText: 'FLAC 24/96' })).toHaveCount(11, { timeout: 90_000 })
  await expect(selected.getByRole('progressbar', { name: 'Tracks on disk' })).toHaveAttribute(
    'aria-valuetext',
    '11 of 11 tracks on disk',
  )
  await axe(page, '/music/:id with Brightwater imported')

  // The artist's history: the import, 11 of 11 tracks matched.
  const hist = (await (await page.request.get(`/api/v1/music/artists/${id}/history`)).json()) as Array<{
    event: string
    itemTitle: string
    data?: { tracks?: number; of?: number; confidence?: number }
  }>
  const imp = hist.find((h) => h.event === 'imported' && h.itemTitle === 'Brightwater · Brightwater')
  expect(imp, 'the import is in the artist history').toBeTruthy()
  expect(imp!.data).toMatchObject({ tracks: 11, of: 11 })
  expect(imp!.data!.confidence).toBeGreaterThanOrEqual(80)

  // The files carry the template's names and exactly the bytes the indexer
  // served (tags untouched), read through the host's view of the media folder.
  const media = process.env.E2E_FAKES_MEDIA ?? process.env.E2E_MEDIA_DIR!
  const dest = join(media, 'music', 'Brightwater', 'Brightwater (2026)')
  const names = readdirSync(dest)
    .filter((n) => n.endsWith('.flac'))
    .sort()
  expect(names).toHaveLength(11)
  expect(names[0]).toBe('01 - Brightwater.flac')
  for (const [i, n] of names.entries())
    expect(n).toMatch(new RegExp(`^${String(i + 1).padStart(2, '0')} - .+[.]flac$`))
  const served = (await (
    await page.request.get(`http://${fakesHost}:7703/_fake/files?title=${encodeURIComponent(release)}`)
  ).json()) as Array<{ path: string; sha256: string }>
  const want = served
    .filter((f) => f.path.endsWith('.flac'))
    .map((f) => f.sha256)
    .sort()
  expect(want).toHaveLength(11)
  expect(flacHashes(dest)).toEqual(want)
})

test('music: Nightswimmer in the Forecast music lane on Wednesday 25 November', async ({ page }) => {
  await login(page)
  await page.goto('/forecast')
  await expect(page.getByRole('heading', { name: 'Coming up', level: 1 })).toBeVisible()
  const cal = page.getByRole('region', { name: /^The week, day by day/ })
  const night = cal.getByRole('link', { name: /Nightswimmer/ })
  await expect(night).toBeVisible()
  // Five days out it is monitored; within a day of release it reads “○ searched on release”.
  await expect(night).toContainText('The Northern Arc')
  await expect(night).toContainText('○ followed')
  const fc = (await (await page.request.get('/api/v1/forecast')).json()) as {
    days: Array<{ date: string; music: Array<{ title: string }> }>
  }
  const day = fc.days.find((d) => d.music.some((m) => m.title === 'Nightswimmer'))
  expect(day?.date).toBe('2026-11-25')
  await axe(page, '/forecast with the music lane')

  // Music profiles and metadata profiles.
  await page.goto('/profiles?kind=music')
  await expect(page.getByRole('button', { name: 'Music', exact: true })).toHaveAttribute(
    'aria-pressed',
    'true',
  )
  await expect(
    page.getByRole('group', { name: 'Quality profile' }).getByText('Lossless', { exact: true }),
  ).toBeVisible()
  const meta = page.getByRole('region', { name: /Metadata profiles/ })
  await expect(meta.getByText('Albums + EPs')).toBeVisible()
  await axe(page, '/profiles music')
})

test('music pages pass axe and fit at 390 px', async ({ page }) => {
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
  await page.goto('/music')
  await expect(page.locator('a[data-poster]').first()).toBeVisible()
  await fits('/music (rows)')
  await showGrid(page)
  await expect(page.getByRole('list', { name: 'Artists' })).toBeVisible()
  await fits('/music')
  await openArtist(page, 'The Northern Arc')
  await expect(albums(page).getByRole('button')).toHaveCount(6)
  await fits('/music/:id')
  await page.goto('/forecast')
  await expect(page.getByRole('heading', { name: 'Coming up', level: 1 })).toBeVisible()
  await fits('/forecast')
  await page.goto('/profiles?kind=music')
  await expect(page.getByRole('region', { name: /Metadata profiles/ })).toBeVisible()
  await fits('/profiles music')
  await page.goto('/activity')
  await expect(page.getByRole('heading', { name: 'Activity', level: 1 })).toBeVisible()
  await fits('/activity')
})
