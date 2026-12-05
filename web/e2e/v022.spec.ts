import { expect, test, type Page } from '@playwright/test'
import { axe, login } from './helpers'

// v0.2.2 · F3 (docs/field-notes.md): a more cinematic Overview. Since
// v0.3.3 (F25 phase 3) the owner's Home is that Overview re-ordered: the
// latest arrival with Play, Needs you, the harbour board as flights, Just
// docked, tonight and this week, then the instruments; This week is a
// sentence. Checked at 1440 and 390 px, under reduced motion, viewed as
// the household and for a member who may open Home.
test.describe.configure({ mode: 'serial' })

const memberPassword = 'a long local password for wren'

async function call(page: Page, method: string, path: string, body?: unknown) {
  const origin = new URL(page.url()).origin
  const res = await page.request.fetch(`/api/v1${path}`, {
    method,
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body === undefined ? undefined : JSON.stringify(body),
  })
  expect(res.ok(), `${method} ${path}: ${res.status()} ${await res.text()}`).toBe(true)
  return res.status() === 204 ? null : res.json()
}

/** What a screen reader hears (aria-hidden parts left out), and the symbol shown. */
async function spoken(el: ReturnType<Page['locator']>) {
  return el.evaluate((node) => {
    const c = node.cloneNode(true) as HTMLElement
    const symbol = c.querySelector('[aria-hidden="true"]')?.textContent?.trim() ?? ''
    c.querySelectorAll('[aria-hidden="true"]').forEach((n) => n.remove())
    return { text: (c.textContent ?? '').replace(/\s+/g, ' ').trim(), symbol }
  })
}

/** The harbour board: flights, each a harbour word with its symbol (never colour alone). */
async function checkBoard(page: Page) {
  const board = page.getByRole('list', { name: 'Harbour board' })
  await expect(board).toBeVisible()
  const cards = board.locator('[data-flight]')
  const n = await cards.count()
  expect(n, 'the board has flights').toBeGreaterThan(0)
  for (let i = 0; i < n; i++) {
    // Docked and Upgraded are events (item 107): the card says them in its
    // line and has no pill. Every other state is a pill, symbol and word.
    if ((await cards.nth(i).getAttribute('data-flight')) === 'landed') {
      await expect(cards.nth(i)).toContainText(/(Docked|Upgraded) /)
      continue
    }
    const pill = cards.nth(i).locator('.rounded-chip').first()
    const st = await spoken(pill)
    expect(st.text).toMatch(/^(Waiting|At sea|Unloading|Delayed|Lost)\b/)
    expect(st.symbol).toMatch(/^[○◐▲✕]$/)
  }
  return board
}

/** The page's section headings, in order (the hero's title is an h2 too, in display type). */
async function sections(page: Page) {
  return page.locator('main h2.t-section').allInnerTexts()
}

test('Home at 1440 px: the latest arrival, Needs you second, the board as flights, the tint', async ({
  page,
}) => {
  test.setTimeout(90_000)
  await page.setViewportSize({ width: 1440, height: 1000 })
  await login(page)
  const ov = await call(page, 'GET', '/overview')
  await page.goto('/')
  await expect(page.getByRole('heading', { name: /^Harbour board/ })).toBeVisible()
  // Needs you comes straight after the hero (and the sentence under it).
  const h2 = await sections(page)
  expect(h2[0], 'Needs you is the first section').toMatch(/^Needs you/)
  expect(h2.slice(0, 5).map((h) => h.split('\n')[0])).toEqual([
    expect.stringMatching(/^Needs you/),
    expect.stringMatching(/^Harbour board/),
    expect.stringMatching(/^New in the library/),
    expect.stringMatching(/^Tonight and this week/),
    expect.stringMatching(/(Fair|Change|Stormy|Idle) · \d+ of \d+ followed titles here/),
  ])
  // This week is a sentence now, in place of four counters.
  await expect(page.getByText(/^This week .* docked, .* in all, .* the week before\./)).toBeVisible()
  const w = await call(page, 'GET', '/overview/week')
  expect(
    w.current.films + w.current.episodes + w.current.albums,
    'earlier phases imported titles this week',
  ).toBeGreaterThan(0)

  await checkBoard(page)
  const landedRows = ov.board.filter((r: { state: string }) => r.state === 'landed')
  expect(landedRows.length, 'titles imported by the earlier phases have docked').toBeGreaterThan(0)

  // Something to watch first: the latest arrival, with Play when there is a file.
  const hero = page.getByRole('region', { name: 'Latest arrival', exact: true })
  if (ov.landed.length > 0) {
    await expect(hero).toBeVisible()
    await expect(hero.getByText(/^Docked · /)).toBeVisible()
    await expect(hero.getByRole('heading', { name: ov.landed[0].title })).toBeVisible()
    await expect(hero.getByRole('link', { name: `Details: ${ov.landed[0].title}` })).toBeVisible()
  } else {
    await expect(hero).toHaveCount(0)
  }

  // The instruments: only pressure and disk keep dials; speed is a trace.
  const strip = page
    .locator('section')
    .filter({ has: page.getByRole('heading', { name: /followed titles here/ }) })
  await expect(strip.getByRole('meter')).toHaveCount(2)
  await expect(strip.getByText('The last half hour')).toBeVisible()

  // Colour from the poster: Home's accent, never the status colours.
  if (ov.tint) {
    const root = page.locator('[data-tint]')
    await expect(root).toHaveAttribute('data-tint', ov.tint.accent)
    const vars = await root.evaluate((el) => {
      const cs = getComputedStyle(el)
      return { brass: cs.getPropertyValue('--brass').trim(), ok: cs.getPropertyValue('--ok').trim() }
    })
    expect(vars.brass).toBe(ov.tint.accent)
    expect(vars.ok).toBe('#8fd99b')
  }
  await page.screenshot({ path: 'test-results/v033-home-1440.png', fullPage: true })
  await axe(page, '/ (Home at 1440 px)')
})

test('Home under reduced motion: the hero holds still', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await login(page)
  await page.goto('/')
  await expect(page.getByRole('heading', { name: /^Harbour board/ })).toBeVisible()
  expect(await page.locator('.pan').count()).toBe(0)
  await axe(page, '/ (Home, reduced motion)')
})

// v0.3.0 (F25): viewer mode became "View as the household". It shows the
// household's own Home (no board, no Needs you), not the Overview with
// parts hidden.
test('View as the household: the household Home, with no board and no Needs you', async ({ page }) => {
  await login(page)
  await page.goto('/')
  await page.getByRole('button', { name: 'View as the household' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Home as the household sees it' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Ready for you' })).toBeVisible()
  await expect(page.getByRole('list', { name: 'Harbour board' })).toHaveCount(0)
  await expect(page.getByRole('heading', { name: /^Needs you/ })).toHaveCount(0)
  await expect(page.getByText(/^This week /)).toHaveCount(0)
  await axe(page, '/ (viewed as the household)')
  await page.getByRole('button', { name: 'Back to your Home' }).click()
  await checkBoard(page)
})

test('Home at 390 px: everything fits', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  await page.goto('/')
  await checkBoard(page)
  const scroll = await page.evaluate(() => document.documentElement.scrollWidth)
  expect(scroll, '/ fits 390 px').toBeLessThanOrEqual(390)
  await page.screenshot({ path: 'test-results/v033-home-390.png', fullPage: true })
  await axe(page, '/ (Home at 390 px)')
})

test('Settings: "Colour from the latest arrival" switches the tint off and on', async ({ page }) => {
  await login(page)
  await page.goto('/settings/general')
  const sw = page.getByRole('switch', { name: /Colour from the latest arrival/ })
  await expect(sw).toBeChecked()
  await axe(page, '/settings/general (poster tint)')
  const ov = await call(page, 'GET', '/overview')
  test.skip(!ov.tint, 'no tint to switch off')
  await sw.click()
  await page.getByRole('button', { name: /^Save/ }).click()
  await expect(page.getByText(/Saved/).first()).toBeVisible()
  await page.goto('/')
  await expect(page.getByRole('heading', { name: /^Harbour board/ })).toBeVisible()
  await expect(page.locator('[data-tint]')).toHaveCount(0)
  await page.goto('/settings/general')
  await page.getByRole('switch', { name: /Colour from the latest arrival/ }).click()
  await page.getByRole('button', { name: /^Save/ }).click()
  await expect(page.getByText(/Saved/).first()).toBeVisible()
})

// v0.3.0 (F25): a member's Home is their own. The board, the week and
// everything else on the owner's Home are closed to them, on the server.
test("a member's Home has no board and no week; without the page, no Home", async ({
  page,
  browser,
  baseURL,
}) => {
  test.setTimeout(90_000)
  await login(page)
  const wren = await call(page, 'POST', '/users', {
    displayName: 'Wren',
    username: 'wren',
    email: 'wren@home.lan',
    role: 'member',
    password: memberPassword,
  })
  const ctx = await browser.newContext({ baseURL, viewport: { width: 1440, height: 1000 } })
  const m = await ctx.newPage()
  await m.goto('/login')
  await m.getByLabel('Username', { exact: true }).fill('wren')
  await m.getByLabel('Password', { exact: true }).fill(memberPassword)
  await m.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(m.getByRole('heading', { name: 'Ready for you' })).toBeVisible()
  await expect(m.getByRole('heading', { name: /^Harbour board/ })).toHaveCount(0)
  await expect(m.getByRole('heading', { name: /^This week/ })).toHaveCount(0)
  await expect(m.getByText('Needs you ›')).toHaveCount(0)
  await axe(m, '/ (member)')
  expect((await m.request.get('/api/v1/home')).status()).toBe(200)
  for (const closed of ['/overview', '/overview/week']) {
    expect((await m.request.get(`/api/v1${closed}`)).status(), closed).toBe(403)
  }

  // Home switched off: its answer is closed too.
  await call(page, 'PATCH', `/users/${wren.id}`, { pages: ['discover', 'requests'], landingPage: 'discover' })
  expect((await m.request.get('/api/v1/home')).status()).toBe(403)
  await ctx.close()
  await call(page, 'DELETE', `/users/${wren.id}`)
})

test('System · Backups: off-site copies, Off or Automatic, with the folder checked on save (F21)', async ({
  page,
}) => {
  await login(page)
  await page.goto('/system')
  const panel = page.getByRole('region', { name: /^Off-site copies/ })
  await expect(panel).toBeVisible()
  await expect(panel.getByRole('button', { name: 'Off', exact: true })).toHaveAttribute(
    'aria-pressed',
    'true',
  )
  await panel.getByRole('button', { name: 'Automatic', exact: true }).click()
  // A relative path is refused in words, next to the field.
  await panel.getByLabel('Off-site folder').fill('backups/here')
  await panel.getByRole('button', { name: 'Save off-site copies' }).click()
  await expect(panel.getByText(/Use a full path as StayArrwhile sees it/)).toBeVisible()
  await axe(page, '/system (off-site, a field error)')
  // A folder inside the media share is created, checked and saved.
  const media = (process.env.E2E_MEDIA_DIR ?? '').replaceAll('\\', '/')
  await panel.getByLabel('Off-site folder').fill(`${media}/_backups/stayarrwhile`)
  await panel.getByLabel('Copies to keep').selectOption('7')
  await panel.getByRole('button', { name: 'Save off-site copies' }).click()
  await expect(panel.getByText('● saved')).toBeVisible()
  await expect(panel.getByRole('heading', { name: /after each backup · keep 7 of each kind/ })).toBeVisible()
  await expect(panel.getByText('No copies there yet.')).toBeVisible()
  await axe(page, '/system (off-site copies)')
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(panel).toBeVisible()
  const scroll = await page.evaluate(() => document.documentElement.scrollWidth)
  expect(scroll, '/system fits 390 px').toBeLessThanOrEqual(390)
  await axe(page, '/system at 390 px (off-site copies)')
  // Back to Off, as the later specs expect.
  await page.setViewportSize({ width: 1440, height: 1000 })
  await panel.getByRole('button', { name: 'Off', exact: true }).click()
  await panel.getByRole('button', { name: 'Save off-site copies' }).click()
  await expect(panel.getByText('● saved')).toBeVisible()
})
