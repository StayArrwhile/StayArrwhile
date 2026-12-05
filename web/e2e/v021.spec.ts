import { expect, test } from '@playwright/test'
import { axe, login } from './helpers'

// v0.2.1: minimum seeders per profile and the default profiles
// (docs/field-notes.md, items 23 and 24).
test.describe.configure({ mode: 'serial' })

test('profiles: cards and the editor show the minimum seeders; defaults are picked here', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await login(page)
  await page.goto('/profiles')
  const cards = page.getByRole('group', { name: 'Quality profile' })
  const hd = cards.getByRole('button', { name: /^HD-1080p/ })
  await expect(hd).toContainText('20+ seeders')
  await expect(hd).toContainText('default for films')
  await expect(cards.getByRole('button', { name: /^TV HD-1080p/ })).toContainText('default for series')
  await expect(cards.getByRole('button', { name: /^Any\b/ })).toContainText('5+ seeders')
  for (const name of ['HD Space Saver', 'Best Quality', 'TV Space Saver', 'TV UHD-2160p', 'Anime 1080p']) {
    await expect(cards.getByRole('button', { name: new RegExp(`^${name}`) })).toBeVisible()
  }

  // The editor: a labelled number field with the rule in plain words.
  await cards.getByRole('button', { name: /^TV HD-1080p/ }).click()
  const field = page.getByLabel('Minimum seeders')
  await expect(field).toHaveValue('20')
  await expect(page.getByText(/fewer than 20 seeders aren't grabbed automatically/)).toBeVisible()
  await field.fill('0')
  await expect(page.getByText(/only the indexer's and Files and naming's minimums apply/)).toBeVisible()
  await expect(page.getByText('Unsaved changes')).toBeVisible()
  await axe(page, '/profiles (minimum seeders)')
  await page.getByRole('button', { name: 'Discard changes' }).click()
  await expect(field).toHaveValue('20')

  // Defaults: change the film default and put it back.
  const films = page.getByLabel('New films get')
  await expect(films).toHaveValue(/\d+/)
  const before = await films.inputValue()
  await films.selectOption({ label: 'Best Quality · 20+ seeders' })
  await expect(cards.getByRole('button', { name: /^Best Quality/ })).toContainText('default for films')
  await films.selectOption(before)
  await expect(hd).toContainText('default for films')
  await expect(page.getByLabel('New series get')).toHaveValue(/\d+/)
  await axe(page, '/profiles (defaults)')
})

test('profiles at 390 px: the minimum seeders and defaults fit', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  await page.goto('/profiles')
  await page
    .getByRole('group', { name: 'Quality profile' })
    .getByRole('button', { name: /^HD-1080p/ })
    .click()
  await expect(page.getByLabel('Minimum seeders')).toHaveValue('20')
  await expect(page.getByLabel('New films get')).toBeVisible()
  const box = await page.getByLabel('Minimum seeders').boundingBox()
  expect(box?.height ?? 0, 'a 44 px target on a phone').toBeGreaterThanOrEqual(44)
  const w = await page.evaluate(() => document.documentElement.scrollWidth)
  expect(w, '/profiles fits 390 px').toBeLessThanOrEqual(390)
  await axe(page, '/profiles at 390 px')
})
