import { expect, test } from '@playwright/test'
import { axe, bridgeNav, login } from './helpers'

// v0.1.3: fixes from the owner's real-world testing (docs/field-notes.md).
test.describe.configure({ mode: 'serial' })

// Field notes item 4: the settings tab bar vanished on Profiles, so you
// couldn't move on from there. Since v0.3.0 (F25) the tab bar is gone and
// The bridge's side list does its job: it is on every settings page, marks
// the page you are on, and takes you to each of the others.
test("the bridge's list is on every settings page", async ({ page }) => {
  await login(page)
  await page.goto('/settings/media')
  const pages = [
    ['Connections', /\/settings\/connections$/],
    ['Notifications', /\/settings\/notifications$/],
    ['Profiles', /\/profiles$/],
    ['Indexers', /\/indexers$/],
    ['People', /\/settings\/users$/],
    ['General', /\/settings\/general$/],
    ['Files and naming', /\/settings\/media$/],
  ] as const
  for (const [label, url] of pages) {
    const side = bridgeNav(page)
    await expect(side, `the list before ${label}`).toBeVisible()
    await side.getByRole('link', { name: new RegExp(`^${label}`) }).click()
    await expect(page).toHaveURL(url)
    await expect(bridgeNav(page).locator('[aria-current="page"]'), `the list on ${label}`).toContainText(
      label,
    )
  }
  // /settings/profiles (the old tab's address) opens the same Profiles page.
  await page.goto('/settings/profiles')
  await expect(page.getByRole('heading', { name: 'Profiles', level: 1 })).toBeVisible()
  await expect(bridgeNav(page).locator('[aria-current="page"]')).toContainText('Profiles')
  await axe(page, '/profiles on the bridge')
})

// Field notes item 5: the Wanted rail mixed films and series but only said
// "Open films", which opened the whole library. It counts each kind, opens
// each page already filtered, and "Search all missing" is back.
test("the owner's Home: what is missing opens each kind filtered and searches all missing", async ({
  page,
}) => {
  // The last step allows a minute for "Search all missing" to report, but
  // the test's own 30 s ran out first (v0.4.0: CI on a busy build PC, twice);
  // the test's time now covers the wait it asks for.
  test.setTimeout(120_000)
  // v0.3.3: the Wanted rail left Home; its links and its search sit under
  // the library pressure reading in the instrument strip.
  await login(page)
  await page.goto('/')
  await expect(page.getByText('Library pressure', { exact: true })).toBeVisible()
  await expect(page.getByText(/^\d+ wanted$/)).toBeVisible()
  const open = page.getByRole('navigation', { name: "Open what's missing" })
  await open.getByRole('link', { name: /^Films/ }).click()
  await expect(page).toHaveURL(/\/films\?state=wanted/)
  // v0.3.0: the filter shows as a chip beside Filters; the choices are in the sheet.
  await expect(page.getByRole('button', { name: 'Remove the filter: Wanted' })).toBeVisible()
  await page.getByRole('button', { name: 'Filters, 1 on' }).click()
  const filters = page.getByRole('dialog', { name: 'Filters' })
  await expect(filters.getByRole('button', { name: /^Wanted/, pressed: true })).toBeVisible()
  // Another choice changes the address too, so the view can be linked or reloaded.
  await filters.getByRole('button', { name: /^Here/ }).click()
  await expect(page).toHaveURL(/state=ondisk/)
  await page.keyboard.press('Escape')
  await page.goto('/')
  await page
    .getByRole('navigation', { name: "Open what's missing" })
    .getByRole('link', { name: /^Series/ })
    .click()
  await expect(page).toHaveURL(/\/series\?state=wanted/)
  await expect(page.getByRole('button', { name: 'Remove the filter: Wanted' })).toBeVisible()
  await page.goto('/')
  await page
    .getByRole('navigation', { name: "Open what's missing" })
    .getByRole('link', { name: /^Music/ })
    .click()
  await expect(page).toHaveURL(/\/music\?missing=true/)
  await page.goto('/')
  await page.getByRole('button', { name: 'Search all missing' }).click()
  await expect(
    page
      .locator('[data-wanted-result]')
      .getByText(/Searched|Nothing is wanted|◐|●/)
      .first(),
  ).toBeVisible({
    timeout: 60_000,
  })
})

// F1: the cinematic banner on Films and Series. Keyboard-reachable, the
// arrow keys move it, it holds while focused, it is still under
// prefers-reduced-motion, and a phone has none (the rows come first).
test('the cinematic banner: keyboard, still under reduced motion, none on a phone', async ({ page }) => {
  await login(page)
  await page.goto('/films')
  const banner = page.getByRole('region', { name: 'Latest films' })
  await expect(banner).toBeVisible()
  // v0.3.0: the banner says which slide it is on ("2 of 8"); the dots are gone.
  const counter = banner.locator('p').filter({ hasText: /^\d+ of \d+$/ })
  const read = async () => /^(\d+) of (\d+)$/.exec(((await counter.textContent()) ?? '').trim())
  const n = Number((await read())?.[2] ?? 0)
  expect(n, 'the e2e library has several imported films').toBeGreaterThan(1)
  const current = async () => Number((await read())?.[1] ?? 0) - 1
  // Keyboard: Next, then the arrow keys while focus is in the banner.
  await banner.getByRole('button', { name: 'Next slide' }).focus()
  const start = await current()
  await page.keyboard.press('Enter')
  await expect.poll(current).toBe((start + 1) % n)
  await page.keyboard.press('ArrowLeft')
  await expect.poll(current).toBe(start)
  // Focus holds it: no advance while focused.
  await page.waitForTimeout(8000)
  expect(await current()).toBe(start)
  // Each slide names itself.
  await expect(banner.locator('[aria-roledescription="slide"]').first()).toHaveAttribute(
    'aria-label',
    new RegExp(`^1 of ${n}: `),
  )

  // Reduced motion: no rotation, so no Pause button, and it stays put.
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.reload()
  await expect(banner).toBeVisible()
  await expect(banner.getByRole('button', { name: 'Pause' })).toHaveCount(0)
  await page.mouse.move(0, 0)
  const still = await current()
  await page.waitForTimeout(8000)
  expect(await current()).toBe(still)
  await page.emulateMedia({ reducedMotion: 'no-preference' })

  // A phone has no banner (v0.3.0, the designer's review): the Library tab
  // opens on Films | Series | Music, the sentence and the first row.
  await page.setViewportSize({ width: 390, height: 844 })
  await page.reload()
  await expect(page.getByRole('navigation', { name: 'Library' })).toBeVisible()
  await expect(page.locator('a[data-poster]').first()).toBeVisible()
  await expect(banner).toHaveCount(0)
  const firstPoster = await page.locator('a[data-poster]').first().boundingBox()
  expect(firstPoster!.y, 'the first row starts in the top half of the screen').toBeLessThan(422)
  await axe(page, '/films on a phone (no banner)')
  await page.setViewportSize({ width: 1440, height: 1000 })
  await axe(page, '/films with the banner')
})
