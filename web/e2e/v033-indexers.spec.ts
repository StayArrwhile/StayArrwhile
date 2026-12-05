import { expect, test, type Locator, type Page } from '@playwright/test'
import { axe, call, login } from './helpers'

// v0.3.3, field notes item 62: the Add indexer picker. A search box over
// every Cardigann site with type and media toggles, a Popular row, the
// keyboard (focus stays in the search box), what a site needs said before
// saving with FlareSolverr's state, the site's addresses as one-click
// choices, and a failed "Test and save" that names the step and the fix,
// with "Save it switched off" when the site or its challenge is out of
// reach. No real site is contacted: only the fakes, a closed port on this
// machine, and FlareSolverr's ping (mocked for the states the fake can't
// show). Every indexer this spec saves is removed again, so later specs see
// phase 5's indexers unchanged.
test.describe.configure({ mode: 'serial' })

const fakes = process.env.E2E_FAKES_HOST ?? '127.0.0.1'
const ours = /^Item 62 /

async function openAdd(page: Page) {
  await page.getByRole('button', { name: 'Add indexer' }).click()
  const add = page.getByRole('dialog', { name: 'Add indexer' })
  await expect(add).toBeVisible()
  await expect(add.getByRole('combobox', { name: 'Find a site' })).toBeVisible()
  return add
}

async function pickSite(add: Locator, search: string, option: string) {
  await add.getByRole('combobox', { name: 'Find a site' }).fill(search)
  await add.getByRole('option', { name: option, exact: true }).first().click()
  await expect(add.getByRole('heading', { level: 3 }).first()).toBeVisible()
}

async function removeOurs(page: Page) {
  for (const ix of await call<Array<{ id: number; name: string }>>(page, 'GET', '/indexers')) {
    if (ours.test(ix.name)) await call(page, 'DELETE', `/indexers/${ix.id}`)
  }
}

// Whatever happened in a test, nothing it saved is left for later specs.
test.afterAll(async ({ browser, baseURL }) => {
  const ctx = await browser.newContext({ baseURL })
  const page = await ctx.newPage()
  await login(page)
  await removeOurs(page)
  await ctx.close()
})

test('the picker: search, type and media filters, the Popular row and the keyboard', async ({ page }) => {
  await login(page)
  await page.goto('/indexers')
  const add = await openAdd(page)
  const box = add.getByRole('combobox', { name: 'Find a site' })
  await expect(box).toBeFocused()
  const count = add.getByRole('status').filter({ hasText: /sites?$|mention it$|No site matches/ })
  await expect(count).toHaveText(/^\d[\d,]* sites$/)

  // Popular first: the bundled ones, in order (TorrentGalaxy isn't bundled).
  const popular = add.getByRole('group', { name: 'Popular' })
  const names = popular.getByRole('option')
  await expect(names).toHaveCount(7)
  for (const [i, name] of [
    'EXT needs FlareSolverr',
    '1337x needs FlareSolverr',
    'The Pirate Bay',
    'YTS',
    'EZTV needs FlareSolverr',
    'Nyaa.si',
    'LimeTorrents',
  ].entries()) {
    await expect(names.nth(i)).toHaveAccessibleName(name)
  }
  // A badge is a symbol and a short word; a site with no account has none.
  await expect(names.first()).toContainText(/▲ ?needs FlareSolverr/)
  await expect(names.nth(2)).not.toContainText('▲')
  await axe(page, 'Add indexer: the picker')

  // Typing filters at once, best match first; the Popular row steps aside.
  await box.fill('pirate')
  const matching = add.getByRole('group', { name: 'Matching sites' })
  await expect(matching.getByRole('option').first()).toHaveAccessibleName('The Pirate Bay')
  await expect(popular).toBeHidden()
  // Named so, or (v0.3.3) named so with the rest only mentioning it.
  await expect(count).toHaveText(/^(\d+ of [\d,]+ sites|\d+ sites? named “pirate” · [\d,]+ more mention it)$/)
  await box.fill('ext.to')
  await expect(matching.getByRole('option').first()).toHaveAccessibleName('EXT needs FlareSolverr')
  await box.fill('no such site anywhere')
  await expect(add.getByText(/No site matches “no such site anywhere”/)).toBeVisible()
  await add.getByRole('button', { name: 'Clear the search and filters' }).click()
  await expect(box).toHaveValue('')

  // Type: Private alone hides the Popular row; Public with it brings it back.
  const kind = add.getByRole('group', { name: 'Kind of site' })
  await kind.getByRole('button', { name: 'Private', exact: true }).click()
  await expect(kind.getByRole('button', { name: 'Private', exact: true })).toHaveAttribute(
    'aria-pressed',
    'true',
  )
  await expect(popular).toBeHidden()
  const everySite = add.getByRole('group', { name: 'All sites, A to Z' })
  await expect(everySite.getByRole('option', { name: 'Pier needs Cookie', exact: true })).toBeVisible()
  await expect(everySite.getByRole('option', { name: 'The Pirate Bay', exact: true })).toHaveCount(0)
  await kind.getByRole('button', { name: 'Public' }).click()
  await expect(popular).toBeVisible()
  await kind.getByRole('button', { name: 'Private', exact: true }).click()
  await kind.getByRole('button', { name: 'Public' }).click()
  await expect(kind.getByRole('button', { name: 'Public' })).toHaveAttribute('aria-pressed', 'false')

  // Media, from the definitions' categories: YTS is films only.
  const has = add.getByRole('group', { name: 'What it has' })
  await has.getByRole('button', { name: 'TV' }).click()
  await expect(popular.getByRole('option', { name: 'YTS', exact: true })).toHaveCount(0)
  await expect(popular.getByRole('option', { name: 'EZTV needs FlareSolverr' })).toBeVisible()
  await has.getByRole('button', { name: 'TV' }).click()
  await has.getByRole('button', { name: 'Films' }).click()
  await expect(popular.getByRole('option', { name: 'YTS', exact: true })).toBeVisible()
  await has.getByRole('button', { name: 'Films' }).click()

  // The keyboard: focus stays in the search box while the arrows move.
  await box.focus()
  await page.keyboard.press('ArrowDown')
  const first = popular.getByRole('option').first()
  await expect(box).toHaveAttribute('aria-activedescendant', (await first.getAttribute('id'))!)
  await expect(first).toHaveAttribute('aria-selected', 'true')
  await page.keyboard.press('ArrowDown')
  await expect(box).toHaveAttribute(
    'aria-activedescendant',
    (await popular.getByRole('option').nth(1).getAttribute('id'))!,
  )
  await expect(box).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(add.getByRole('heading', { name: '1337x', level: 3 })).toBeFocused()
  await add.getByRole('button', { name: 'Change site' }).click()
  // Escape clears the search, then closes.
  await box.fill('yts')
  await page.keyboard.press('Escape')
  await expect(box).toHaveValue('')
  await expect(add).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(add).toBeHidden()
})

test('before saving: what the site needs, FlareSolverr in three states, a cookie site, the mirrors', async ({
  page,
}) => {
  await login(page)
  await page.goto('/indexers')

  // EXT (item 63): needs FlareSolverr, which is ticked; phase 5's fake answers.
  let add = await openAdd(page)
  await add
    .getByRole('group', { name: 'Popular' })
    .getByRole('option', { name: 'EXT needs FlareSolverr' })
    .click()
  const needs = add.getByRole('list', { name: 'What EXT needs' })
  await expect(needs).toContainText('● No account needed')
  await expect(needs).toContainText('▲ Behind a browser challenge: needs FlareSolverr')
  await expect(add.getByText('FlareSolverr is answering')).toBeVisible()
  await expect(add.getByLabel(/Route through FlareSolverr/)).toBeChecked()
  await expect(add.getByRole('radio', { name: 'ext.to' })).toBeChecked()
  await expect(add.getByRole('radio', { name: 'Another address' })).not.toBeChecked()
  await axe(page, 'Add indexer: EXT')
  await add.getByRole('button', { name: 'Cancel' }).click()

  // FlareSolverr not answering, then not set up (the fake can't be either:
  // the ping is mocked, and the page reloaded so it is asked again).
  const ping = '**/api/v1/indexers/flaresolverr/ping'
  await page.route(ping, (route) =>
    route.fulfill({
      json: {
        state: 'not_answering',
        url: 'http://127.0.0.1:1',
        cause: 'connection refused',
        checkedAt: Date.now(),
      },
    }),
  )
  await page.reload()
  add = await openAdd(page)
  await add
    .getByRole('group', { name: 'Popular' })
    .getByRole('option', { name: 'EXT needs FlareSolverr' })
    .click()
  await expect(add.getByText("FlareSolverr isn't answering at http://127.0.0.1:1")).toBeVisible()
  await expect(add.getByText('Connection refused. Start FlareSolverr, or check its address.')).toBeVisible()
  await add.getByRole('button', { name: 'Cancel' }).click()
  await page.unroute(ping)
  await page.route(ping, (route) =>
    route.fulfill({ json: { state: 'not_set_up', url: '', checkedAt: Date.now() } }),
  )
  await page.reload()
  add = await openAdd(page)
  await add
    .getByRole('group', { name: 'Popular' })
    .getByRole('option', { name: 'EXT needs FlareSolverr' })
    .click()
  await expect(add.getByText("You haven't set up FlareSolverr")).toBeVisible()
  const toSettings = add.getByRole('link', { name: 'Open Search and FlareSolverr' })
  await expect(toSettings).toHaveAttribute('href', /\/indexers#search-settings$/)
  await toSettings.click()
  await expect(add).toBeHidden()
  await expect(page).toHaveURL(/\/indexers#search-settings$/)
  await page.unroute(ping)
  await page.goto('/indexers')

  // 1337x: its mirrors are one-click choices, the first chosen.
  add = await openAdd(page)
  await pickSite(add, '1337x', '1337x needs FlareSolverr')
  const addresses = add.getByRole('group', { name: 'Site address' })
  const radios = addresses.getByRole('radio')
  expect(await radios.count()).toBeGreaterThan(2)
  await expect(radios.first()).toBeChecked()
  await expect(radios.first()).toHaveAccessibleName('1337x.to')
  await radios.nth(1).check()
  await expect(radios.nth(1)).toBeChecked()
  await expect(radios.first()).not.toBeChecked()
  await expect(add.getByLabel('Site address', { exact: true })).toBeHidden()
  await addresses.getByRole('radio', { name: 'Another address' }).check()
  await expect(add.getByLabel('Site address', { exact: true })).toBeVisible()
  await add.getByRole('button', { name: 'Change site' }).click()

  // Pier (phase 5's cookie site): says so, with its cookie field and help.
  await pickSite(add, 'Pier', 'Pier needs Cookie')
  await expect(add.getByRole('list', { name: 'What Pier needs' })).toContainText('▲ Needs a browser cookie')
  await expect(add.getByLabel('Cookie', { exact: true })).toBeVisible()
  await expect(add.getByText('Sign in to Pier in your browser')).toBeVisible()
  await expect(add.getByLabel(/Route through FlareSolverr/)).not.toBeChecked()
  await axe(page, 'Add indexer: Pier')
  await add.getByRole('button', { name: 'Cancel' }).click()
})

test('a failed test names the step and the fix, and can be saved switched off', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  await page.goto('/indexers')

  // Couldn't reach the site: a closed port on this machine, with Pier's
  // other address offered (not tried: it isn't a real site).
  let add = await openAdd(page)
  await pickSite(add, 'Pier', 'Pier needs Cookie')
  await add.getByRole('radio', { name: 'Another address' }).check()
  await add.getByLabel('Site address', { exact: true }).fill('http://127.0.0.1:1')
  await add.getByLabel('Name', { exact: true }).fill('Item 62 unreachable')
  await add.getByLabel('Cookie', { exact: true }).fill('uid=7; pass=abc123')
  await add.getByRole('button', { name: 'Test and save' }).click()
  let alert = add.getByRole('alert')
  await expect(alert.getByRole('heading', { name: "Couldn't reach the site" })).toBeVisible({
    timeout: 40_000,
  })
  await expect(alert).toContainText("didn't answer at 127.0.0.1:1")
  await expect(alert).toContainText('check your VPN')
  await expect(alert.getByRole('button', { name: 'Try pier.example' })).toBeVisible()
  await axe(page, 'Add indexer: could not reach the site')
  await alert.getByRole('button', { name: 'Save it switched off' }).click()
  await expect(add).toBeHidden()
  const saved = (
    await call<Array<{ name: string; enabled: boolean; status: { state: string } }>>(page, 'GET', '/indexers')
  ).find((ix) => ix.name === 'Item 62 unreachable')
  expect(saved?.enabled).toBe(false)
  expect(saved?.status.state).toBe('disabled')

  // A browser challenge: Lighthouse's fake, with FlareSolverr off for it.
  add = await openAdd(page)
  await add.getByRole('button', { name: 'Or connect by address (Newznab / Torznab)' }).click()
  await add.getByLabel('Type', { exact: true }).selectOption('torznab')
  await add.getByLabel('Name', { exact: true }).fill('Item 62 challenge')
  await add.getByLabel('API URL', { exact: true }).fill(`http://${fakes}:7708`)
  await add.getByLabel('API key', { exact: true }).fill('fake-lighthouse-key')
  await expect(add.getByLabel(/Route through FlareSolverr/)).not.toBeChecked()
  await add.getByRole('button', { name: 'Test and save' }).click()
  alert = add.getByRole('alert')
  await expect(alert.getByRole('heading', { name: "Stopped at the site's browser check" })).toBeVisible({
    timeout: 40_000,
  })
  await expect(alert).toContainText("this indexer doesn't go through FlareSolverr")
  await expect(alert).toContainText('Tick Route through FlareSolverr')
  await expect(alert.getByRole('button', { name: 'Route through FlareSolverr and test again' })).toBeVisible()
  await alert.getByRole('button', { name: 'Save it switched off' }).click()
  await expect(add).toBeHidden()

  // Sign-in refused: Pier's fake with a wrong cookie. Fixed in the fields,
  // so there is no saving it switched off.
  add = await openAdd(page)
  await pickSite(add, 'Pier', 'Pier needs Cookie')
  await add.getByRole('radio', { name: 'Another address' }).check()
  await add.getByLabel('Site address', { exact: true }).fill(`http://${fakes}:7717`)
  await add.getByLabel('Name', { exact: true }).fill('Item 62 sign-in')
  await add.getByLabel('Cookie', { exact: true }).fill('uid=7; pass=wrong')
  await add.getByRole('button', { name: 'Test and save' }).click()
  alert = add.getByRole('alert')
  await expect(alert.getByRole('heading', { name: 'Sign-in refused' })).toBeVisible({ timeout: 40_000 })
  // The indexer by its own name; where to sign in by the site's (v0.3.3).
  await expect(alert).toContainText("Item 62 sign-in's login cookie no longer works")
  await expect(alert).toContainText('Sign in to Pier in your browser and paste a fresh cookie')
  await expect(alert.getByRole('button', { name: 'Save it switched off' })).toHaveCount(0)
  await add.getByRole('button', { name: 'Cancel' }).click()

  await removeOurs(page)
  const left = await call<Array<{ name: string }>>(page, 'GET', '/indexers')
  expect(left.filter((ix) => ours.test(ix.name))).toEqual([])
})

test('phone (390 px): the picker and a site fit the screen, and pass axe', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  await page.goto('/indexers')
  const add = await openAdd(page)
  const wide = () =>
    page.evaluate(() => ({
      sw: document.documentElement.scrollWidth,
      vw: document.documentElement.clientWidth,
    }))
  let { sw, vw } = await wide()
  expect(sw, 'the picker is wider than the screen').toBeLessThanOrEqual(vw)
  // 44 px targets on a phone.
  for (const b of await add.getByRole('group', { name: 'Kind of site' }).getByRole('button').all()) {
    expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(44)
  }
  await axe(page, 'Add indexer at 390 px: the picker')
  await add
    .getByRole('group', { name: 'Popular' })
    .getByRole('option', { name: 'EXT needs FlareSolverr' })
    .click()
  // EXT's own description says it too: read the list of what it needs.
  await expect(add.getByRole('list', { name: 'What EXT needs' })).toContainText(
    'Behind a browser challenge: needs FlareSolverr',
  )
  ;({ sw, vw } = await wide())
  expect(sw, 'EXT is wider than the screen').toBeLessThanOrEqual(vw)
  for (const b of [
    add.getByRole('button', { name: 'Test and save' }),
    add.getByRole('button', { name: 'Change site' }),
  ]) {
    expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(44)
  }
  await axe(page, 'Add indexer at 390 px: EXT')
  await add.getByRole('button', { name: 'Cancel' }).click()
})
