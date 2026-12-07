import { expect, test } from '@playwright/test'
import { ensureUser, login, openPalette, signInAs } from './helpers'

// v0.3.3 (docs/design/f25/plan.md, its server work): ⌘K finds a setting by its
// group's heading or its field's label and opens that group on its page.
test('the palette finds a setting by its field or its group, and opens the group', async ({ page }) => {
  await login(page)
  await page.goto('/')
  let palette = await openPalette(page)
  await palette.getByRole('combobox').fill('hardlink')
  const bridge = palette.getByRole('group', { name: 'On the bridge' })
  const hardlinks = bridge.getByRole('option', { name: /^Hardlinks/ })
  await expect(hardlinks).toContainText('Files and naming · Import behaviour')
  await hardlinks.click()
  await expect(palette).toBeHidden()
  await expect(page).toHaveURL(/\/settings\/media#import-behaviour$/)
  await expect(page.locator('#import-behaviour')).toBeInViewport()

  // A group by its heading, on a page that isn't under Settings.
  palette = await openPalette(page)
  await palette.getByRole('combobox').fill('flaresolverr')
  await bridge.getByRole('option', { name: /^Search and FlareSolverr/ }).click()
  await expect(page).toHaveURL(/\/indexers#search-settings$/)
  await expect(page.locator('#search-settings')).toBeInViewport()
})

test('a member’s palette has no bridge settings', async ({ browser, baseURL }) => {
  const ctx = await browser.newContext({ baseURL })
  const owner = await ctx.newPage()
  await login(owner)
  // Pella: an account the v0.3.3 specs make with a password (v033-flights asks as her).
  const pella = await ensureUser(owner, 'Pella', 'member')
  const m = await signInAs(browser, baseURL, pella)
  try {
    const palette = await openPalette(m)
    await palette.getByRole('combobox').fill('port')
    await expect(palette.getByRole('group', { name: 'On the bridge' })).toHaveCount(0)
  } finally {
    await m.context().close()
    await ctx.close()
  }
})
