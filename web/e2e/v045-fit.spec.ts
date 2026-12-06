import { expect, test } from '@playwright/test'
import { axe, login } from './helpers'

// v0.4.5 · Files that don't fit their profile (#195): the Films filter and
// its chip, the Filters sheet's toggle, and the autopilot's Off / Ask me.
// It needs only the foundation: it counts on no particular film not
// fitting, so it reads the count the page gives.

test('Films: the Doesn’t fit filter, from the address and the Filters sheet', async ({ page }) => {
  await login(page)
  await page.goto('/films?fit=misfit')
  await expect(page.getByRole('button', { name: "Remove the filter: Doesn't fit" })).toBeVisible()
  await expect(page.getByRole('status').filter({ hasText: /Showing \d+ of \d+/ })).toBeVisible()
  await axe(page, '/films?fit=misfit at 1440 px')

  await page.getByRole('button', { name: /^Filters/ }).click()
  const sheet = page.getByRole('dialog', { name: 'Filters' })
  const toggle = sheet
    .getByRole('group', { name: 'Fits its profile' })
    .getByRole('button', { name: /Doesn't fit/ })
  await expect(toggle).toHaveAttribute('aria-pressed', 'true')
  await axe(page, 'the Filters sheet with Doesn’t fit at 1440 px')
  // Off again: the address forgets it.
  await toggle.click()
  await expect(toggle).toHaveAttribute('aria-pressed', 'false')
  await expect(page).not.toHaveURL(/fit=misfit/)
})

test('Settings · Autopilot: Files that don’t fit is Off or Ask me, Ask me first', async ({ page }) => {
  await login(page)
  await page.goto('/settings/autopilot')
  const group = page.getByRole('region', { name: "Files that don't fit" })
  await expect(group).toBeVisible()
  await expect(group.getByRole('button', { name: 'Ask me' })).toHaveAttribute('aria-pressed', 'true')
  await expect(group.getByRole('button', { name: 'Off' })).toBeVisible()
  await expect(group.getByRole('button', { name: 'Automatic' })).toHaveCount(0)
  await expect(group).toContainText('Replacing many at once, or by itself, comes in a later release.')
  await axe(page, '/settings/autopilot with Files that don’t fit at 1440 px')
})
