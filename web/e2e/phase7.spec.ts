import { expect, test, type Page } from '@playwright/test'
import { axe, login, openTab, openTitle, titleMenu } from './helpers'

// Phase 7: subtitles through the UI, against the fake OpenSubtitles.com
// (7723) and fake ffprobe/alass. The phase 3 spec imported Bazarr's
// "English + Welsh" language profile, so it is the default subtitle profile.
// The flow needs the fake tools, so it runs against the local server only;
// against the Docker image (E2E_BASE_URL) the real ffprobe and alass are
// checked by the smoke script instead, and the pages still get axe.
test.describe.configure({ mode: 'serial' })

const external = !!process.env.E2E_BASE_URL
const fakeOS = `http://${process.env.E2E_FAKES_HOST === 'host.docker.internal' ? '127.0.0.1' : (process.env.E2E_FAKES_HOST ?? '127.0.0.1')}:7723`

/** A film's Subtitles tab (v0.3.2: the owner's tools are tabs on the title's page). */
async function openFilm(page: Page, title: string) {
  await openTitle(page, 'film', title)
  await openTab(page, 'Subtitles')
}

function subtitles(page: Page) {
  return page.getByRole('region', { name: 'Subtitles' })
}

test('subtitles: OpenSubtitles set up; embedded, downloaded, synced and failed per file', async ({
  page,
}) => {
  test.skip(external, 'uses the fake ffprobe and alass of the local server')
  test.setTimeout(180_000)
  await login(page)

  // Connections: the OpenSubtitles.com card and its form.
  await page.goto('/settings/connections')
  await expect(page.getByRole('heading', { name: 'Subtitle providers' })).toBeVisible()
  await page.getByRole('button', { name: 'Set up OpenSubtitles.com' }).click()
  const form = page.locator('#add-connection')
  await form.getByLabel('API key').fill('fake-opensubtitles-key')
  await form.getByLabel('Username').fill('harbourh')
  await form.getByLabel('Password').fill('fake-os-pass')
  await form.getByRole('button', { name: 'Save and test' }).click()
  const providers = page.getByRole('region', { name: 'Subtitle providers' })
  await expect(providers.getByText('Connected', { exact: true })).toBeVisible()
  await expect(providers.getByText('20 of 20')).toBeVisible()
  await expect(providers.getByText('••••-key')).toBeVisible()
  await axe(page, '/settings/connections with OpenSubtitles')

  // Profiles: Bazarr's profile is the default; quality profiles follow it.
  await page.goto('/profiles')
  const sp = page.getByRole('region', { name: /Subtitle profiles/ })
  await expect(sp.getByRole('listitem').filter({ hasText: '◆ default' })).toContainText('English + Welsh')
  await expect(sp.getByLabel('HD-1080p', { exact: true })).toHaveValue('inherit')
  await axe(page, '/profiles with subtitle profiles')
  await sp.getByRole('button', { name: 'Edit English + Welsh' }).click()
  const dlg = page.getByRole('dialog', { name: 'Edit English + Welsh' })
  await expect(dlg.getByText('Welsh', { exact: false }).first()).toBeVisible()
  await axe(page, 'subtitle profile editor')
  await dlg.getByRole('button', { name: 'Cancel' }).click()

  // Media management: the sync and the tools found.
  await page.goto('/settings/media')
  const opts = page.getByRole('region', { name: 'Subtitles' })
  await expect(opts.getByText('ffprobe 6.1.2-fake')).toBeVisible()
  await expect(opts.getByText('alass 2.0.0-fake')).toBeVisible()
  await axe(page, '/settings/media with subtitles')

  // Ferryman has an embedded English track: ● have, nothing downloaded.
  await openFilm(page, 'Ferryman')
  await subtitles(page).getByRole('button', { name: 'Search subtitles now' }).click()
  const fEnglish = subtitles(page).getByRole('listitem').filter({ hasText: 'English' })
  await expect(fEnglish.getByText(/inside the file/)).toBeVisible({ timeout: 30_000 })
  await expect(fEnglish.getByText('have', { exact: true })).toBeVisible()
  const fWelsh = subtitles(page).getByRole('listitem').filter({ hasText: 'Welsh' })
  await expect(fWelsh.getByText(/No Welsh subtitle found yet/)).toBeVisible({ timeout: 30_000 })
  await expect(fWelsh.getByText('wanted', { exact: true })).toBeVisible()
  await axe(page, 'a film’s Subtitles tab')

  // Little Thunder: English fetched (the release group's) and synced (−0.42 s).
  await openFilm(page, 'Little Thunder')
  await subtitles(page).getByRole('button', { name: 'Search subtitles now' }).click()
  const lEnglish = subtitles(page).getByRole('listitem').filter({ hasText: 'English' })
  await expect(lEnglish.getByText(/synced, offset −0\.42 s/)).toBeVisible({ timeout: 30_000 })
  await expect(lEnglish.getByText('have', { exact: true })).toBeVisible()
  await expect(lEnglish.getByText(/score 85/)).toBeVisible()
  // The manual choice lists every candidate with its score and what matched.
  await lEnglish.getByRole('button', { name: 'Choose a subtitle: English' }).click()
  const choose = page.getByRole('dialog', { name: 'Choose a English subtitle' })
  await expect(choose.getByText('Little.Thunder.2017.720p.HDTV.x264-FGT')).toBeVisible()
  await expect(choose.getByText(/release group NTb · source WEB · 1080p · title/)).toBeVisible()
  await axe(page, 'choose a subtitle dialog')
  await choose.getByRole('button', { name: 'Close' }).click()

  // Undertow (the fixture Sonarr's season 1): "Search subtitles" fetches
  // English for every episode; the sync of S01E04 fails, so that file keeps
  // its unsynced subtitle (▲ failed); Welsh isn't found (○ wanted).
  await openTitle(page, 'series', 'Undertow')
  await titleMenu(page, 'Undertow', 'Edit')
  const edit = page.getByRole('dialog', { name: 'Edit Undertow' })
  await expect(edit.getByLabel('Subtitles')).toHaveValue('inherit')
  await axe(page, 'edit series dialog with subtitles')
  await edit.getByRole('button', { name: 'Cancel' }).click()
  await titleMenu(page, 'Undertow', 'Search subtitles')
  await expect(page.getByRole('status').filter({ hasText: 'The subtitle search is queued.' })).toBeVisible()
  // The Subtitles tab has each episode's file with its languages.
  await openTab(page, 'Subtitles')
  const track = (episode: number, language: string) =>
    subtitles(page)
      .getByRole('group', { name: new RegExp(`S01E0${episode}`, 'i') })
      .getByRole('listitem')
      .filter({ hasText: language })
  await expect(track(4, 'English').getByText('failed', { exact: true })).toBeVisible({ timeout: 60_000 })
  await expect(track(1, 'English').getByText('have', { exact: true })).toBeVisible()
  await expect(track(6, 'English').getByText('have', { exact: true })).toBeVisible({ timeout: 30_000 })
  await expect(track(1, 'Welsh').getByText('wanted', { exact: true })).toBeVisible()
  await axe(page, 'a series’ Subtitles tab with states')
  // The sum is with the series' other settings.
  await openTab(page, 'Cast and details')
  await expect(page.getByText(/English \+ Welsh · ● 5 have · ○ 6 wanted · ▲ 1 failed/)).toBeVisible()
  await axe(page, 'a series’ Cast and details with the subtitle sum')

  // Activity: the Needs-you card (v0.3.3: Needs you is first, and the
  // pipeline band with its Subtitles stage is gone).
  await page.goto('/activity')
  const needs = page.getByRole('region', { name: /^Needs you/ })
  const card = needs.getByRole('article', { name: 'Subtitle kept unsynced · English' })
  await expect(card.getByText(/no audio stream found/)).toBeVisible()
  await expect(card.getByRole('link', { name: 'Undertow · S01E04' })).toBeVisible()
  await axe(page, '/activity with a subtitle card')
  await card.getByRole('button', { name: 'Keep it unsynced' }).click()
  await expect(card).toHaveCount(0)

  // Quota used up: System health warns with the reset time.
  const used = await page.request.post(`${fakeOS}/_fake/used?n=20`)
  expect(used.status()).toBe(204)
  await openFilm(page, 'Halcyon Road')
  await subtitles(page).getByRole('button', { name: 'Search subtitles now' }).click()
  await expect(
    subtitles(page)
      .getByRole('listitem')
      .filter({ hasText: 'English' })
      .getByText(/download quota to reset/),
  ).toBeVisible({ timeout: 30_000 })
  await page.goto('/system')
  const warn = page.getByRole('listitem').filter({ hasText: 'OpenSubtitles.com download quota used up' })
  await expect(warn).toBeVisible({ timeout: 30_000 })
  await expect(warn.getByText(/▲ Quota used until \d\d:\d\d/)).toBeVisible()
  await expect(warn.getByText(/subtitle downloads resume at \d\d:\d\d/)).toBeVisible()
  await axe(page, '/system with the quota warning')
  await page.goto('/settings/connections')
  await expect(providers.getByText(/Quota used up · until/)).toBeVisible()
})

test('subtitles pages pass axe and fit at 390 px', async ({ page }) => {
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
  await page.goto('/activity')
  await expect(page.getByRole('heading', { name: 'Activity', level: 1 })).toBeVisible()
  await fits('/activity')
  await page.goto('/settings/connections')
  await expect(page.getByRole('heading', { name: 'Subtitle providers' })).toBeVisible()
  await fits('/settings/connections')
  await page.goto('/settings/media')
  await expect(page.getByRole('heading', { name: 'Subtitles' })).toBeVisible()
  await fits('/settings/media')
  await page.goto('/profiles')
  await expect(page.getByRole('heading', { name: /Subtitle profiles/ })).toBeVisible()
  await fits('/profiles')
  await openFilm(page, 'Little Thunder')
  await expect(subtitles(page)).toBeVisible()
  await fits('a film’s Subtitles tab')
  await openTitle(page, 'series', 'Undertow')
  await fits('a series’ page')
  await openTab(page, 'Subtitles')
  await expect(subtitles(page)).toBeVisible()
  await fits('a series’ Subtitles tab')
  await page.goto('/system')
  await fits('/system')
})
