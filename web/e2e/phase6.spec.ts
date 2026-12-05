import { chromium, expect, test, type Browser, type Page } from '@playwright/test'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { axe, login, searchButton, showGrid } from './helpers'

// Phase 6: requests, users, media servers and notifications (the Seerr
// replacement) against the fakes: Jellyfin on 7720, plex.tv (PIN sign-in
// and its approval page) on 7721 with a Plex server on 7722, SMTP with
// STARTTLS on 7725 and Discord / ntfy / webhook receivers on 7726.
test.describe.configure({ mode: 'serial' })

// The real plex.tv must never be reached from a test: block it in the browser
// (the server is pointed at the fake by the config).
const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
test.beforeEach(async ({ context }) => {
  await context.route(realPlex, (route) => route.abort('blockedbyclient'))
})

const fakes = process.env.E2E_FAKES_HOST ?? '127.0.0.1'
const ruthPassword = 'a long local password for ruth'
const kitPassword = 'a long local password for kit'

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

/** Signs a household member in, in a fresh browser context. */
async function member(
  browser: Browser,
  baseURL: string | undefined,
  username: string,
  password: string,
  width = 1440,
) {
  const ctx = await browser.newContext({ baseURL, viewport: { width, height: width < 600 ? 844 : 1000 } })
  await ctx.route(realPlex, (route) => route.abort('blockedbyclient'))
  const page = await ctx.newPage()
  await page.goto('/login')
  await page.getByLabel('Username', { exact: true }).fill(username)
  await page.getByLabel('Password', { exact: true }).fill(password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  // v0.3.0: everyone lands on Home (or on Discover, without the Home page).
  await expect(page).toHaveURL(/^https?:\/\/[^/]+\/(discover)?$/)
  return page
}

test('media servers: Jellyfin with a key, Plex with the plex.tv PIN, libraries mapped', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  await page.goto('/settings/connections')
  await expect(page.getByRole('heading', { name: 'Connections', level: 1 })).toBeVisible()
  // Setup step 2 connected Jellyfin before the root folders existed: a
  // test reads the libraries again and maps them by folder.
  const jf = page.getByRole('article', { name: 'Jellyfin · Harbour House' })
  await expect(jf).toBeVisible()
  await jf.getByRole('button', { name: 'Test Jellyfin connection' }).click()
  await expect(jf.getByRole('status')).toContainText('3 libraries found')
  await expect(jf.getByText('Library mapping · 3 of 3')).toBeVisible()

  // Plex: sign in on (fake) plex.tv in a new window, pick the server.
  await page.getByRole('button', { name: 'Add connection' }).first().click()
  await page.getByRole('group', { name: 'Media servers' }).getByRole('button', { name: /^Plex/ }).click()
  const [popup] = await Promise.all([
    page.waitForEvent('popup'),
    page.getByRole('button', { name: 'Sign in with plex.tv', exact: true }).click(),
  ])
  await popup.waitForURL(/\/auth/)
  expect(popup.url(), 'the fake plex.tv, never the real one').not.toMatch(realPlex)
  await expect(popup.getByRole('heading', { name: /Sign in to Plex/ })).toBeVisible()
  await popup.getByRole('button', { name: 'Sign in as H' }).click()
  const pick = page.getByRole('form', { name: 'Pick a Plex server' })
  await expect(pick.getByRole('status')).toContainText('Signed in to plex.tv as H')
  // Connections are offered local first.
  const conns = await pick.getByLabel('Connection', { exact: true }).locator('option').allTextContents()
  expect(conns[1]).toMatch(/^local/)
  await pick.getByRole('button', { name: 'Connect Harbour House (Plex)' }).click()
  const px = page.getByRole('article', { name: 'Plex · Harbour House (Plex)' })
  await expect(px).toBeVisible()
  await expect(px.getByText('Library mapping · 3 of 3')).toBeVisible()
  await expect(px.getByText('signed in via plex.tv')).toBeVisible()

  // The household signs in with their media server accounts; Play opens Jellyfin.
  const hh = page.getByRole('switch', { name: 'Household signs in with their media server account' })
  if ((await hh.getAttribute('aria-checked')) !== 'true') await hh.click()
  await expect(hh).toHaveAttribute('aria-checked', 'true')
  await page
    .getByRole('group', { name: 'Play hands off to' })
    .getByRole('button', { name: 'Jellyfin' })
    .click()
  // Emby is an equal, optional choice: its connector is a stub for now.
  await page.getByRole('button', { name: 'Connect Emby' }).click()
  const emby = page.getByRole('form', { name: 'Connect Emby' })
  await emby.getByLabel('Server URL', { exact: true }).fill(`http://${fakes}:7720`)
  await emby.getByRole('button', { name: 'Test and save' }).click()
  await expect(
    page
      .getByRole('alert')
      .filter({ hasText: 'Emby isn’t supported yet' })
      .or(page.getByRole('alert').filter({ hasText: "Emby isn't supported yet" })),
  ).toBeVisible()
  await axe(page, '/settings/connections')

  // The sign-in page now offers Jellyfin and Plex.
  const anon = await page
    .context()
    .browser()!
    .newContext({ baseURL: new URL(page.url()).origin })
  const signIn = await anon.newPage()
  await signIn.goto('/login')
  // Item 98: an outline button per connected server, and the line under the
  // form names only those servers.
  await expect(signIn.getByRole('button', { name: 'Continue with Plex' })).toBeVisible()
  await expect(signIn.getByRole('button', { name: 'Continue with Jellyfin' })).toBeVisible()
  await expect(
    signIn.getByText('Household members: use the Plex or Jellyfin account you watch with.'),
  ).toBeVisible()
  await axe(signIn, '/login with media server sign-in')
  await anon.close()
})

test('requests: a member asks within quota, the owner approves, admin pages stay closed', async ({
  page,
  browser,
  baseURL,
}) => {
  test.setTimeout(120_000)
  await login(page)
  // Invite Ruth (member, local password) from People (it was on Requests
  // until v0.3.3).
  await page.goto('/settings/users')
  await page.getByRole('button', { name: 'Invite user' }).click()
  const dlg = page.getByRole('dialog', { name: 'Invite someone' })
  await dlg.getByLabel('Name', { exact: true }).fill('Ruth')
  await dlg.getByLabel('Username', { exact: true }).fill('ruth')
  await dlg.getByLabel('Email (for their notifications)', { exact: true }).fill('ruth@home.lan')
  await dlg.getByLabel('Password', { exact: true }).fill(ruthPassword)
  await dlg.getByRole('button', { name: 'Invite' }).click()
  await expect(page.getByRole('heading', { name: 'Ruth', level: 1 })).toBeVisible()
  await axe(page, '/settings/users/:id')

  // Ruth asks for Saltmarsh and sees her quota.
  const ruth = await member(browser, baseURL, 'ruth', ruthPassword)
  const nav = await ruth.getByRole('navigation').allTextContents()
  for (const admin of ['Indexers', 'Profiles', 'Settings', 'System', 'Activity']) {
    expect(nav.join(' ')).not.toContain(admin)
  }
  // /ask opens Discover with the one search ready (v0.3.0: Discover's own
  // search box is gone; the bar's search asks for titles too).
  await ruth.goto('/ask')
  await expect(ruth.getByText('3 films and 2 series left to ask for this week').first()).toBeVisible()
  const ask = ruth.getByRole('dialog', { name: 'Search, add or run a command' })
  await expect(ask).toBeVisible()
  await ask.getByRole('combobox').fill('Saltmarsh')
  // Item 122: the row opens the title's details; Ask is there.
  await ask.getByRole('option', { name: /Saltmarsh.*Ask$/ }).click()
  await ask.getByRole('button', { name: 'Ask for Saltmarsh', exact: true }).click()
  await expect(ask.getByRole('button', { name: 'Asked: cancel the request for Saltmarsh' })).toBeVisible()
  await expect(ask.getByRole('option', { name: /Saltmarsh.*✓ Asked$/ })).toBeVisible()
  await axe(ruth, 'asking from search (member)')
  await ruth.keyboard.press('Escape')
  await expect(ask).toBeHidden()
  await expect(ruth.getByText('2 films and 2 series left to ask for this week').first()).toBeVisible()
  await ruth.goto('/requests')
  await expect(ruth.getByRole('listitem').filter({ hasText: 'Saltmarsh' })).toContainText(
    'Waiting for H to approve it.',
  )
  await axe(ruth, '/requests (member)')
  // Admin pages: the UI sends members to their landing page, the API answers 403.
  await ruth.goto('/settings/general')
  await expect(ruth).toHaveURL(/\/$/) // Home, since v0.3.0
  for (const p of ['/indexers', '/users', '/notifications', '/mediaservers', '/system/jobs']) {
    const res = await ruth.request.get(`/api/v1${p}`)
    expect(res.status(), p).toBe(403)
  }

  // The owner approves it with a note (v0.3.3: the note is in "Approve
  // with…", the card has no fields).
  await page.goto('/requests')
  const card = page.getByRole('article', { name: 'Request for Saltmarsh' })
  await expect(card).toContainText('Asked by Ruth')
  await card.getByRole('button', { name: 'Approve Saltmarsh with…' }).click()
  const approve = page.getByRole('dialog', { name: /Saltmarsh/ })
  await approve.getByLabel('Note (optional)', { exact: true }).fill('Enjoy')
  await approve.getByRole('button', { name: 'Approve', exact: true }).click()
  await expect(card.getByText('Changed your mind?', { exact: false })).toBeVisible()
  await expect(card.getByRole('status')).toContainText(/Approved · looking for it now/i)
  await axe(page, '/requests')
  await ruth.goto('/requests')
  await expect(
    ruth
      .getByRole('listitem')
      .filter({ hasText: 'Saltmarsh' })
      .getByText(/Searching|Approved|Waiting/)
      .first(),
  ).toBeVisible()
  await ruth.context().close()
})

test('kids: only titles within the certification limit', async ({ page, browser, baseURL }) => {
  await login(page)
  await page.goto('/requests')
  // Little Thunder (U) and Kite Season (PG) in the library; Saltmarsh (15) is from the last test.
  for (const tmdbId of [812011, 812013]) {
    await page.request.fetch('/api/v1/films', {
      method: 'POST',
      headers: { Origin: new URL(page.url()).origin, 'Content-Type': 'application/json' },
      data: JSON.stringify({ tmdbId, monitored: false, search: false }),
    })
  }
  const kitUser = await call(page, 'POST', '/users', {
    displayName: 'Kit',
    username: 'kit',
    role: 'kids',
    password: kitPassword,
  })
  // F7: kids get Discover and Requests; the owner opens Films for Kit, and
  // the certification limit still applies there.
  await call(page, 'PATCH', `/users/${kitUser.id}`, { pages: ['discover', 'requests', 'films'] })
  const kit = await member(browser, baseURL, 'kit', kitPassword)
  await kit.goto('/films')
  // The rows show only what is within the limit, and so does the grid.
  await expect(kit.locator('a[data-poster]').first()).toBeVisible()
  await expect(kit.getByRole('link', { name: /Saltmarsh/ })).toHaveCount(0)
  await showGrid(kit)
  await expect(kit.getByRole('link', { name: /Little Thunder/ }).first()).toBeVisible()
  await expect(kit.getByRole('link', { name: /Saltmarsh/ })).toHaveCount(0)
  await kit.goto('/ask')
  const kitAsk = kit.getByRole('dialog', { name: 'Search, add or run a command' })
  await kitAsk.getByRole('combobox').fill('Salt')
  await expect(kitAsk.getByText('Ask for it')).toBeVisible()
  await expect(kitAsk.getByRole('option', { name: /Saltmarsh/ })).toHaveCount(0)
  await axe(kit, 'asking from search (kids)')
  await kit.context().close()
})

test('notifications: channels, the matrix, quiet hours, the digest and Send test', async ({ page }) => {
  test.setTimeout(90_000)
  await login(page)
  await page.goto('/settings/notifications')
  await expect(page.getByRole('heading', { name: 'Notifications', level: 1 })).toBeVisible()
  const setUp = async (kind: string, fill: (d: ReturnType<Page['getByRole']>) => Promise<void>) => {
    await page.getByRole('button', { name: new RegExp(`^(Set up|Edit) ${kind}$`) }).click()
    const d = page.getByRole('dialog', { name: kind })
    await fill(d)
    await d.getByRole('button', { name: 'Save', exact: true }).click()
    await expect(d).toBeHidden()
  }
  await setUp('Discord', async (d) => {
    await d.getByLabel('Webhook URL', { exact: true }).fill(`http://${fakes}:7726/api/webhooks/1/e2e`)
    await d.getByLabel('Channel name (shown here)', { exact: true }).fill('#media')
  })
  await setUp('ntfy', async (d) => {
    await d.getByLabel('Server', { exact: true }).fill(`http://${fakes}:7726`)
    await d.getByLabel('Topic', { exact: true }).fill('stayarrwhile-h')
  })
  await setUp('Email', async (d) => {
    await d.getByLabel('SMTP server', { exact: true }).fill(fakes)
    await d.getByLabel('Port', { exact: true }).fill('7725')
    await d.getByLabel('Username', { exact: true }).fill('stayarr@home.lan')
    await d.getByLabel('Password', { exact: true }).fill('fake-smtp-pass')
    await d.getByLabel('From address', { exact: true }).fill('stayarr@home.lan')
    await d.getByLabel('Send owner emails to', { exact: true }).fill('owner@home.lan')
    await d.getByRole('switch', { name: /Accept a self-signed certificate/ }).click()
  })
  await expect(page.getByRole('article', { name: 'Discord' })).toContainText('Connected')
  await expect(page.getByRole('article', { name: 'Email' })).toContainText('Connected')
  // A switch in the matrix: Grabbed → ntfy.
  const grab = page.getByRole('switch', { name: 'Grabbed to ntfy' })
  await expect(grab).toHaveAttribute('aria-checked', 'false')
  await grab.click()
  await expect(grab).toHaveAttribute('aria-checked', 'true')
  // Quiet hours: storm warnings are sent at once too; save (item 101's words).
  await page.getByRole('switch', { name: 'Storm warning: send at once in quiet hours' }).click()
  await page.getByRole('button', { name: 'Save settings' }).click()
  await expect(page.getByRole('button', { name: 'Saved' })).toBeVisible()
  await expect(page.getByRole('row', { name: /Storm warning/ })).toContainText('sent at once')
  // Send test: Discord, ntfy and email (STARTTLS) all deliver.
  await page.getByRole('button', { name: 'Send test', exact: true }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Discord delivered' })).toContainText(
    'Email delivered',
  )
  // The digest renders and goes to its channels.
  await page.getByRole('button', { name: 'Send test digest' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Test digest sent to' })).toBeVisible()
  await page.getByText('What was sent').click()
  // Item 102: counts first, then the week's arrivals in plain words.
  const sent = page.getByRole('group').filter({ hasText: 'What was sent' })
  await expect(sent).toContainText(/\d+ arrived/)
  await expect(sent.getByText('New this week').first()).toBeVisible()
  await axe(page, '/settings/notifications')
})

test('phone (390 px): the household request flow, and the app installs', async ({ browser, baseURL }) => {
  test.setTimeout(90_000)
  const ruth = await member(browser, baseURL, 'ruth', ruthPassword, 390)
  const tabs = ruth.getByRole('navigation', { name: 'Main' })
  await expect(tabs).toBeVisible()
  await axe(ruth, '/ at 390 px (member)')
  // Discover took the Ask tab's place (F2); asking is the bar's search,
  // full-screen on a phone (v0.3.0).
  await tabs.getByRole('link', { name: 'Discover' }).click()
  await expect(ruth.getByRole('heading', { name: 'Discover', level: 1 })).toBeAttached()
  await searchButton(ruth).click()
  const ask = ruth.getByRole('dialog', { name: 'Search, add or run a command' })
  await ask.getByRole('combobox').fill('Flats')
  // Item 122: the row opens the title's details in place of the list; Ask is there.
  await ask.getByRole('option', { name: /Salt Flats Radio.*Ask$/ }).click()
  await ask.getByRole('button', { name: 'Ask for Salt Flats Radio', exact: true }).click()
  await expect(
    ask.getByRole('button', { name: 'Asked: cancel the request for Salt Flats Radio' }),
  ).toBeVisible()
  await axe(ruth, 'asking from search at 390 px')
  await ask.getByRole('button', { name: 'Close search' }).click()
  await tabs.getByRole('link', { name: /Requests/ }).click()
  const list = ruth.getByRole('list').filter({ hasText: 'Salt Flats Radio' })
  await expect(list).toContainText('Saltmarsh')
  await expect(ruth.getByRole('img', { name: /Salt Flats Radio: step 1 of 4/ })).toBeVisible()
  await axe(ruth, '/requests at 390 px')
  for (const path of ['/', '/discover', '/ask', '/requests', '/account']) {
    await ruth.goto(path)
    await ruth.waitForLoadState('networkidle')
    const w = await ruth.evaluate(() => document.documentElement.scrollWidth)
    expect(w, `${path} fits 390 px`).toBeLessThanOrEqual(390)
  }
  // Every tab is a 44 px target.
  for (const h of await tabs
    .locator('a')
    .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height))) {
    expect(h).toBeGreaterThanOrEqual(44)
  }

  // PWA: the manifest, its icons, the service worker, and Chromium's own
  // installability check.
  const manifest = await (await ruth.request.get('/manifest.webmanifest')).json()
  expect(manifest.display).toBe('standalone')
  for (const icon of manifest.icons as Array<{ src: string; sizes: string }>) {
    const res = await ruth.request.get(`/${icon.src}`)
    expect(res.ok(), icon.src).toBe(true)
  }
  expect((manifest.icons as Array<{ sizes: string }>).map((i) => i.sizes)).toEqual(
    expect.arrayContaining(['192x192', '512x512']),
  )
  await ruth.goto('/')
  const sw = await ruth.evaluate(async () => {
    const reg = await navigator.serviceWorker.ready
    return !!reg.active
  })
  expect(sw).toBe(true)
  await ruth.context().close()

  // Chromium's own installability check, from a real (non-incognito)
  // profile: Playwright's usual contexts are incognito, where nothing can
  // be installed.
  const profile = mkdtempSync(join(tmpdir(), 'stayarr-pwa-'))
  const persistent = await chromium.launchPersistentContext(profile, {
    baseURL,
    ...(process.env.CI ? {} : { channel: 'msedge' }),
    viewport: { width: 390, height: 844 },
  })
  try {
    await persistent.route(realPlex, (route) => route.abort('blockedbyclient'))
    const p = persistent.pages()[0] ?? (await persistent.newPage())
    await p.goto('/login')
    await p.getByLabel('Username', { exact: true }).fill('ruth')
    await p.getByLabel('Password', { exact: true }).fill(ruthPassword)
    await p.getByRole('button', { name: 'Sign in', exact: true }).click()
    await expect(p).toHaveURL(/^https?:\/\/[^/]+\/$/)
    await p.evaluate(() => navigator.serviceWorker.ready.then(() => true))
    const cdp = await persistent.newCDPSession(p)
    const { url } = (await cdp.send('Page.getAppManifest')) as { url: string }
    expect(url).toMatch(/manifest\.webmanifest$/)
    const { installabilityErrors } = (await cdp.send('Page.getInstallabilityErrors')) as {
      installabilityErrors: unknown[]
    }
    expect(installabilityErrors).toEqual([])
  } finally {
    await persistent.close()
    rmSync(profile, { recursive: true, force: true })
  }
})
