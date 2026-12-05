import { expect, test } from '@playwright/test'
import { axe, login, password } from './helpers'

// Phase 1 checklist: first run → setup → empty library, axe-core on every
// route, keyboard focus ring, phone layout.
test.describe.configure({ mode: 'serial' })

test('a fresh install redirects to /setup', async ({ page }) => {
  await page.goto('/films')
  await expect(page).toHaveURL(/\/setup$/)
  // F28: the heading is the outlined wordmark, one image named "StayArrwhile"
  await expect(page.getByRole('heading', { level: 1 })).toHaveAccessibleName('StayArrwhile')
  // Item 89: the heading focused from script draws no ring; Tab's next stop does.
  const h1 = page.getByRole('heading', { level: 1 })
  await h1.focus()
  expect(await h1.evaluate((e) => getComputedStyle(e).outlineStyle)).toBe('none')
  await page.keyboard.press('Tab')
  expect(await page.evaluate(() => getComputedStyle(document.activeElement!).outlineStyle)).toBe('solid')
  await axe(page, '/setup step 1')
})

test('setup: owner, paths, finish → empty library', async ({ page }) => {
  await page.goto('/setup')
  await page.getByRole('button', { name: 'Create account & continue' }).click()
  await expect(page.getByText('Enter a display name of 1 to 40 characters.')).toBeVisible()

  await page.getByLabel('Display name').fill('H')
  await page.getByLabel('Email for alerts (optional)').fill('owner@home.lan')
  await page.getByLabel('Password', { exact: true }).fill(password)
  await page.getByLabel('Repeat password').fill(password)
  await page.getByRole('button', { name: 'Create account & continue' }).click()
  await expect(page.getByRole('heading', { name: 'Where it plays' })).toBeVisible()
  await axe(page, '/setup step 2')
  // Step 2 (phase 6): Jellyfin, Plex and Emby are equal choices; connect Jellyfin with a key.
  await page.getByRole('button', { name: 'Connect Jellyfin' }).click()
  const jf = page.getByRole('form', { name: 'Connect Jellyfin' })
  await jf.getByLabel('Server URL').fill(`http://${process.env.E2E_FAKES_HOST ?? '127.0.0.1'}:7720`)
  await jf.getByLabel('API key').fill('fake-jellyfin-key-0000000000000000')
  await jf.getByRole('button', { name: 'Test and save' }).click()
  await expect(page.getByRole('button', { name: 'Disconnect Jellyfin' })).toBeVisible()
  await expect(page.getByRole('status').filter({ hasText: '1 server connected' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Sign in with plex.tv' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Connect Emby' })).toBeVisible()
  await axe(page, '/setup step 2 with Jellyfin')

  // Step 3 (phase 6): a client is tested before it's saved (SABnzbd here;
  // it's removed again so later specs keep their phase 2 qBittorrent setup).
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByRole('heading', { name: 'How it arrives' })).toBeVisible()
  await page.getByRole('button', { name: 'Connect SABnzbd' }).click()
  const sab = page.getByRole('dialog', { name: 'Add SABnzbd' })
  await sab.getByLabel('Host', { exact: true }).fill(process.env.E2E_FAKES_HOST ?? '127.0.0.1')
  await sab.getByLabel('Port', { exact: true }).fill('7706')
  await sab.getByLabel('API key', { exact: true }).fill('fake-sab-key')
  await sab.getByRole('button', { name: /Test and save|Save/ }).click()
  await expect(page.getByText('SABnzbd · usenet')).toBeVisible()
  await axe(page, '/setup step 3')
  const clients = (await (await page.request.get('/api/v1/clients')).json()) as Array<{
    id: number
    kind: string
  }>
  for (const c of clients.filter((x) => x.kind === 'sabnzbd')) {
    await page.request.delete(`/api/v1/clients/${c.id}`, { headers: { Origin: new URL(page.url()).origin } })
  }

  // Step 4: the import card leads to the import review; nothing scanned yet.
  await page.getByRole('button', { name: /Bring your library/ }).click()
  await expect(page.getByRole('heading', { name: 'What comes with you' })).toBeVisible()
  await expect(page.getByRole('link', { name: /Import from my/ })).toContainText('Not scanned yet')
  await axe(page, '/setup step 4')

  await page.getByRole('button', { name: /Paths & naming/ }).click()
  await expect(page.getByRole('heading', { name: 'Where it lives' })).toBeVisible()
  await expect(page.locator('output').first()).toHaveText(
    'Undertow (2025)/Season 02/Undertow - S02E04 - Harbour Lights [WEBDL-1080p].mkv',
  )
  await axe(page, '/setup step 5')
  await page.getByRole('button', { name: 'Save & continue' }).click()
  // The folders may already exist (the fixture *arr library lives in media/).
  const create = page.getByRole('button', { name: 'Create missing folders' })
  await expect(create.or(page.getByRole('heading', { name: 'Fair weather ahead' }))).toBeVisible()
  if (await create.isVisible()) await create.click()
  await expect(page.getByRole('heading', { name: 'Fair weather ahead' })).toBeVisible()
  await axe(page, '/setup step 6')

  await page.getByRole('button', { name: 'Open an empty library' }).click()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByRole('heading', { name: 'Clear skies' })).toBeVisible()
  await axe(page, '/ (empty library)')
})

test('General settings: accessible, keyboard focus ring, save persists', async ({ page }) => {
  await login(page)
  await page.goto('/settings/general')
  await expect(page.getByRole('heading', { name: 'General', level: 1 })).toBeVisible()
  await expect(page.getByRole('table', { name: 'Scheduled jobs' })).toBeVisible()
  await axe(page, '/settings/general')

  // Keyboard: the skip link comes first, then a brass 2 px focus ring.
  await page.keyboard.press('Tab')
  await expect(page.getByRole('link', { name: 'Skip to content' })).toBeFocused()
  await page.keyboard.press('Tab')
  const ring = await page.evaluate(async () => {
    // Let any transition settle for a frame or two before reading styles.
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
    const el = document.activeElement as HTMLElement
    const s = getComputedStyle(el)
    const probe = document.createElement('span')
    probe.style.color = 'var(--brass)'
    document.body.append(probe)
    const brass = getComputedStyle(probe).color
    probe.remove()
    return { style: s.outlineStyle, width: parseFloat(s.outlineWidth), color: s.outlineColor, brass }
  })
  expect(ring.style).toBe('solid')
  expect(ring.width).toBe(2)
  expect(ring.color).toBe(ring.brass)

  await page.getByRole('button', { name: 'Run RSS sync less often' }).click()
  await expect(page.getByText('Unsaved changes')).toBeVisible()
  await page.getByRole('button', { name: 'Save settings' }).click()
  await expect(page.getByText(/Saved [0-9]+:[0-9]+/)).toBeVisible()
  await page.reload()
  await expect(page.getByRole('group', { name: 'RSS sync interval' })).toContainText('30 min')
  // Nothing changed: Save sends nothing and doesn't claim a new save (137 W1-16).
  const puts: string[] = []
  page.on('request', (r) => {
    if (r.method() === 'PUT' && r.url().includes('/api/v1/')) puts.push(r.url())
  })
  const before = await page.getByText(/Saved [0-9]+:[0-9]+|Defaults · not saved yet/).textContent()
  // aria-disabled, not disabled: it stays focusable, so press it from the
  // keyboard (Playwright's click waits for an enabled button).
  const save = page.getByRole('button', { name: 'Save settings' })
  await expect(save).toHaveAttribute('aria-disabled', 'true')
  await save.focus()
  await page.keyboard.press('Enter')
  await page.waitForLoadState('networkidle')
  expect(puts).toEqual([])
  await expect(page.getByText(/Saved [0-9]+:[0-9]+|Defaults · not saved yet/)).toHaveText(before ?? '')

  // Self-test: live progress over SSE ends in "12 of 12".
  await page.getByRole('button', { name: /Run now\s*:\s*Self-test/ }).click()
  await expect(page.getByText(/12 of 12 · All 12 segments arrived/)).toBeVisible({ timeout: 20_000 })
})

// Phase 8 built the last placeholder page (Music); the later phases' specs check their pages.
test('the sign-in page is accessible', async ({ page }) => {
  await login(page)
  await page.getByRole('button', { name: /Account menu/ }).click()
  await page.getByRole('menuitem', { name: 'Sign out' }).click()
  await expect(page).toHaveURL(/\/login/)
  await axe(page, '/login')
})

test('phone layout (390 px): bottom tabs and the More sheet', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  const tabs = page.getByRole('navigation', { name: 'Main' })
  await expect(tabs).toBeVisible()
  await expect(tabs.getByRole('link', { name: 'Home' })).toHaveAttribute('aria-current', 'page')
  // v0.3.0: More is a sheet from the bottom (the drawer from the corner is gone).
  await expect(page.getByRole('button', { name: 'Open menu' })).toHaveCount(0)
  await tabs.getByRole('button', { name: /^More/ }).click()
  await expect(
    page.getByRole('dialog', { name: 'More' }).getByRole('link', { name: 'General' }),
  ).toBeVisible()
  await page.keyboard.press('Escape')
  await axe(page, '/ at 390 px')
  // Every tab is at least 44 px tall (phone target size).
  const heights = await tabs
    .locator('a, button')
    .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height))
  for (const h of heights) expect(h).toBeGreaterThanOrEqual(44)
})
