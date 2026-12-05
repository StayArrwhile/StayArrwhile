import { expect, test } from '@playwright/test'
import { axe, login, showGrid, waitForJob } from './helpers'

test.describe.configure({ mode: 'serial' })

const fakes = process.env.E2E_FAKES_HOST ?? '127.0.0.1'
// The media folder as the server sees it (the fixture library lives there).
const media = (process.env.E2E_MEDIA_DIR ?? '').replace(/\\/g, '/')
const apps = ['Radarr', 'Sonarr', 'Lidarr', 'Prowlarr', 'Bazarr', 'Seerr']

test('import: scan the fixture *arr stack, settle conflicts, import, report', async ({ page }) => {
  // A full import of 412 films; file checks over a Docker bind mount are slow.
  test.setTimeout(300_000)
  await login(page)
  await page.goto('/import')
  await expect(page.getByRole('heading', { name: 'Bring your library' })).toBeVisible()
  await page.getByLabel('Host').fill(fakes)
  for (const [i, name] of apps.entries()) {
    await page.getByLabel(`${name} address`).fill(`http://${fakes}:${7710 + i}`)
    await page.getByLabel(`${name} API key`).fill(`fixture-${name.toLowerCase()}-key-0000000000000000`)
  }
  await page.getByRole('button', { name: 'Look for my apps' }).click()
  await expect(page.getByText('Connected', { exact: true })).toHaveCount(6)
  await axe(page, '/import sources')

  await page.getByRole('button', { name: 'Scan and plan a dry run' }).click()
  await expect(page.getByRole('heading', { name: 'Bring it over' })).toBeVisible({ timeout: 60_000 })
  // The fixture's folders are /media/...; point them at the server's media folder.
  for (const kind of ['films', 'tv', 'music']) {
    await page.getByLabel(`Where StayArrwhile sees /media/${kind}`).fill(`${media}/${kind}`)
  }
  if (media === '/media') {
    // In Docker the fixture's folders are the server's own: nothing to map.
    await expect(page.locator('section[aria-labelledby="rf-h"]').getByText('SAME PATH').first()).toBeVisible()
  } else {
    await page.getByRole('button', { name: 'Check these folders' }).click()
  }
  await expect(
    page.getByRole('heading', { name: '3 films point at files that no longer exist' }),
  ).toBeVisible()
  await expect(page.locator('section[aria-labelledby="con-h"] h3')).toHaveCount(4)

  // D2Import's numbers.
  const readout = page.locator('section[aria-labelledby="over-h"]')
  const want: Array<[string, string]> = [
    ['Films', '412'],
    ['Series', '86'],
    ['Artists', '57'],
    ['Indexers', '5'],
    ['Custom formats', '23'],
    ['Users', '3'],
    ['Requests', '41'],
  ]
  for (const [label, value] of want) {
    await expect(readout.locator('div', { hasText: label }).locator('dd').first()).toHaveText(value)
  }
  const summary = page.locator('aside[aria-labelledby="dry-h"]')
  const profiles = summary.locator('li', { hasText: 'Quality profiles' })
  await expect(profiles).toContainText('3')
  await axe(page, '/import review')

  // A decision changes the summary at once; the dial follows.
  await page.getByRole('button', { name: 'Keep separate' }).click()
  await expect(profiles).toContainText('HD-1080p kept as two')
  await expect(page.getByRole('button', { name: 'Keep separate' })).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('button', { name: /Merge into one/ }).click()
  await expect(profiles).toContainText('2 pairs combined')
  await page.getByRole('button', { name: 'Accept suggestions' }).click()
  await expect(page.getByText('All four decided by you. Clear to import.')).toBeVisible()
  await axe(page, '/import review, all decided')

  await page.getByRole('button', { name: 'Start import' }).click()
  await expect(page.getByRole('heading', { name: 'Moved in' })).toBeVisible({ timeout: 120_000 })
  const totals = page.locator('section[aria-labelledby="tot-h"]')
  await expect(totals.locator('tr', { hasText: 'Series' })).toContainText('86')
  await expect(page.getByRole('link', { name: 'Download report (JSON)' })).toHaveAttribute(
    'href',
    /\/api\/v1\/migrate\/runs\/\d+\/report$/,
  )
  await axe(page, '/import report')

  // The films are in the library.
  await page.getByRole('link', { name: 'Open Films' }).click()
  await expect(page).toHaveURL(/\/films$/)
  await showGrid(page)
  await page.getByPlaceholder('Filter by title').fill('Glass Harbour')
  await expect(page.getByText('Glass Harbour').first()).toBeVisible()

  // The carried series come in by a follow-on job after "Moved in" (item
  // 169: phase 4 looked for Undertow while it was still coming in).
  await waitForJob(page, 'migrate_series')
  // And the carried artists, which now come in after the series (phase 8
  // opens the Music grid on them).
  await waitForJob(page, 'migrate_artists')
})

test('phone layout (390 px): the import page fits the screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  await page.goto('/import')
  await expect(page.getByRole('heading', { name: 'Moved in' })).toBeVisible()
  const width = await page.evaluate(() => document.documentElement.scrollWidth)
  expect(width).toBeLessThanOrEqual(390)
  await axe(page, '/import at 390 px')
})
