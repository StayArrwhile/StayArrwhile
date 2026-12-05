import { expect, test, type Page } from '@playwright/test'
import { copyFileSync, mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { axe, login } from './helpers'

// Phase 5: the indexer manager (D2Indexers) against the fakes: Newznab
// indexers, one behind a browser challenge solved by the fake FlareSolverr,
// one rate-limited until 14:20 on the fixture clock, and a Cardigann site
// that signs in with a cookie. Plus Settings · Indexers and System health.
test.describe.configure({ mode: 'serial' })

const fakes = process.env.E2E_FAKES_HOST ?? '127.0.0.1'
const configDir = process.env.E2E_CONFIG_DIR!

/** JSON API calls with the session cookie (state-changing ones need an Origin). */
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

test('indexers: add, FlareSolverr, a rate limit and its fix, a Cardigann cookie site', async ({ page }) => {
  test.setTimeout(180_000)
  await login(page)

  // The reference scene reads RSS every 15 minutes (phase 1's test set 30).
  await page.goto('/settings/indexers')
  await call(page, 'PATCH', '/system/schedules/rss_sync', { intervalS: 900, enabled: true })

  // Indexers' Search and FlareSolverr group (Settings · Indexers until
  // v0.3.3): FlareSolverr's address, and the owner's definitions folder.
  await page.goto('/settings/indexers')
  await expect(page).toHaveURL(/\/indexers#search-settings$/)
  await expect(page.getByRole('heading', { name: 'Search and FlareSolverr', level: 2 })).toBeVisible()
  await page.getByLabel('FlareSolverr address').fill(`http://${fakes}:7707`)
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(page.getByRole('status').filter({ hasText: /^\W*Saved$/ })).toBeVisible()
  await page.getByRole('button', { name: 'Test FlareSolverr' }).click()
  await expect(page.getByText('FlareSolverr 3.3.21 is ready')).toBeVisible()
  mkdirSync(join(configDir, 'definitions'), { recursive: true })
  copyFileSync('../testdata/cardigann/definitions/pier.yml', join(configDir, 'definitions', 'pier.yml'))
  await page.getByRole('button', { name: 'Reload definitions' }).click()
  const defs = page.getByRole('region', { name: 'Cardigann definitions' })
  // v0.3.3: the sign-in in words ("Cookie", "Username and password").
  await expect(defs.getByRole('row', { name: /Pier.*private.*Cookie.*Your folder.*pier\.yml/ })).toBeVisible()
  await expect(page.getByText('/feeds/torrents', { exact: false }).first()).toBeVisible()
  await axe(page, '/indexers (its settings)')

  // The reference scene: keep phase 2's Lighthouse, drop what the phase 3 import brought.
  await page.goto('/indexers')
  for (const ix of (await call(page, 'GET', '/indexers')) as Array<{ id: number; name: string }>) {
    if (ix.name !== 'Lighthouse') await call(page, 'DELETE', `/indexers/${ix.id}`)
  }
  await page.reload()

  // Add two Newznab indexers with the add sheet's "connect by address" (item 62).
  for (const [name, port, key] of [
    ['Harbour', 7704, 'fake-newznab-key'],
    ['Gull', 7718, 'fake-gull-key'],
  ] as const) {
    await page.getByRole('button', { name: 'Add indexer' }).click()
    const add = page.getByRole('dialog', { name: 'Add indexer' })
    await add.getByRole('button', { name: 'Or connect by address (Newznab / Torznab)' }).click()
    await add.getByLabel('Type', { exact: true }).selectOption('newznab')
    await add.getByLabel('Name', { exact: true }).fill(name)
    await add.getByLabel('API URL', { exact: true }).fill(`http://${fakes}:${port}`)
    await add.getByLabel('API key', { exact: true }).fill(key)
    await add.getByRole('button', { name: 'Test and save' }).click()
    await expect(page.getByRole('button', { name: `Edit ${name}` })).toBeVisible()
  }
  // Priorities as in the reference: Harbour first, then Gull.
  for (const [name, prio] of [
    ['Harbour', 1],
    ['Gull', 2],
  ] as const) {
    await page.getByRole('button', { name: `Edit ${name}` }).click()
    const dlg = page.getByRole('dialog', { name: `Edit ${name}` })
    await dlg.getByLabel('Priority (1 = first)').fill(String(prio))
    await dlg.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText(`Newznab · usenet · priority ${prio}`)).toBeVisible()
  }
  // A wrong key is refused with the reason.
  await page.getByRole('button', { name: 'Add indexer' }).click()
  const add = page.getByRole('dialog', { name: 'Add indexer' })
  await add.getByRole('button', { name: 'Or connect by address (Newznab / Torznab)' }).click()
  await add.getByLabel('Name', { exact: true }).fill('Jetty')
  await add.getByLabel('API URL', { exact: true }).fill(`http://${fakes}:7718`)
  await add.getByLabel('API key', { exact: true }).fill('wrong')
  await add.getByRole('button', { name: 'Test and save' }).click()
  // Item 62: the step it stopped at, with the fix.
  await expect(add.getByRole('alert')).toContainText('Sign-in refused')
  await expect(add.getByRole('alert')).toContainText('rejected the API key')
  await axe(page, '/indexers (add panel, error)')
  await add.getByRole('button', { name: 'Cancel' }).click()

  // Lighthouse moves behind the browser challenge, through FlareSolverr.
  await page.getByRole('button', { name: 'Edit Lighthouse' }).click()
  const ed = page.getByRole('dialog', { name: 'Edit Lighthouse' })
  await ed.getByLabel('Address', { exact: true }).fill(`http://${fakes}:7708`)
  await ed.getByLabel('API key', { exact: true }).fill('fake-lighthouse-key')
  await ed.getByRole('switch', { name: 'Route through FlareSolverr' }).click()
  await axe(page, 'edit indexer dialog')
  await ed.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Torznab · via FlareSolverr · priority 25')).toBeVisible()

  // Breakwater (Torznab) answers 429 once it's in use; Pier is a Cardigann cookie site.
  await call(page, 'POST', '/indexers', {
    name: 'Breakwater',
    kind: 'torznab',
    url: `http://${fakes}:7709`,
    apiKey: 'fake-breakwater-key',
    priority: 30,
    enabled: true,
    enableRss: true,
    enableSearch: true,
    categories: [2000],
  })
  await page.getByRole('button', { name: 'Add indexer' }).click()
  const add2 = page.getByRole('dialog', { name: 'Add indexer' })
  await add2.getByRole('combobox', { name: 'Find a site' }).fill('Pier')
  await add2.getByRole('option', { name: 'Pier needs Cookie', exact: true }).click()
  await add2.getByRole('radio', { name: 'Another address' }).check()
  await add2.getByLabel('Site address', { exact: true }).fill(`http://${fakes}:7717`)
  await add2.getByLabel('Cookie', { exact: true }).fill('uid=7; pass=abc123')
  await expect(add2.getByText('Sign in to Pier in your browser')).toBeVisible()
  await axe(page, '/indexers (add a Cardigann site)')
  await add2.getByRole('button', { name: 'Test and save' }).click()
  await expect(page.getByText('Cardigann · torrents · priority 25')).toBeVisible()

  // RSS sync reads every indexer: Breakwater says "too many requests" until 14:20.
  await call(page, 'POST', '/system/schedules/rss_sync/run')
  const health = page.getByRole('region', { name: 'Indexer health' })
  const bw = health.getByRole('row', { name: /Breakwater/ })
  // v0.3.3: one word for it everywhere (the design review).
  await expect(bw.getByText('Resting until 14:20')).toBeVisible({ timeout: 30_000 })
  // Item 60 (v0.3.1): a resting indexer offers Try now beside its status.
  await expect(bw.getByRole('button', { name: 'Try now Breakwater' })).toBeVisible()
  // v0.3.3: the page opens with a sentence naming what rests and until when.
  await expect(page.getByText(/^Breakwater is resting until 14:20 \(it asked to slow down\)\./)).toBeVisible()
  await expect(bw).toContainText('Breakwater is rate-limiting us (429 Too Many Requests)')

  // The storm warning and its fix, then undo.
  const storm = page.getByRole('region', { name: 'Breakwater ran out of API calls' })
  await expect(storm.getByText('Storm warning · retry 14:20')).toBeVisible()
  await axe(page, '/indexers (rate-limited)')
  await storm.getByRole('button', { name: 'Sync every 30 min' }).click()
  const fixed = page.getByRole('region', { name: 'Breakwater will sync every 30 minutes' })
  await expect(fixed.getByText('Fix applied · resumes 14:20')).toBeVisible()
  await expect(fixed).toContainText('At 48 RSS calls a day there is room for searches.')
  await fixed.getByRole('button', { name: 'Undo · back to every sync' }).click()
  await expect(page.getByRole('region', { name: 'Breakwater ran out of API calls' })).toBeVisible()

  // Test all: each indexer reports; Breakwater's test meets its 429.
  await page.getByRole('button', { name: 'Test all' }).click()
  await expect(page.getByRole('button', { name: 'Clear test results' })).toBeVisible({ timeout: 30_000 })
  // It passed; how long it took isn't this test's business (a busy machine
  // can take over a second, shown as "1.2 s").
  await expect(page.getByRole('button', { name: 'Test Harbour' })).toHaveText(/✓ (<1 ms|[\d.]+ m?s)/)
  await expect(page.getByRole('button', { name: 'Test Breakwater' })).toContainText('▲ 429')
  await expect(page.getByRole('button', { name: 'Test Lighthouse' })).toHaveText(/[✓▲] (<1 ms|[\d.]+ m?s)/)

  // Pier's cookie expires: its test says so, and the owner switches it off.
  await page.getByRole('button', { name: 'Edit Pier' }).click()
  const pe = page.getByRole('dialog', { name: 'Edit Pier' })
  await pe.getByLabel('Cookie', { exact: true }).fill('uid=7; pass=old')
  await pe.getByRole('button', { name: 'Save' }).click()
  await page.getByRole('button', { name: 'Test Pier' }).click()
  await expect(page.getByRole('button', { name: 'Test Pier' })).toContainText('✕ sign-in')
  const pier = health.getByRole('row', { name: /Pier/ })
  await expect(pier.getByText('Login expired')).toBeVisible()
  await pier.getByRole('switch', { name: 'Pier enabled' }).click()
  await expect(pier.getByText('Switched off', { exact: true })).toBeVisible()
  await expect(pier).toContainText('Switched off by you 20 Nov')

  // FlareSolverr (v0.3.3: the Search and FlareSolverr group): set up, used by
  // Lighthouse, and a test challenge solves.
  const fs = page.getByRole('region', { name: 'Search and FlareSolverr' })
  await expect(fs.getByText('FlareSolverr set up')).toBeVisible()
  await expect(fs).toContainText('used by Lighthouse')
  await fs.getByRole('button', { name: 'Test FlareSolverr' }).click()
  await expect(fs.getByRole('status').filter({ hasText: /Test challenge solved in 1\.\d s/ })).toBeVisible({
    timeout: 20_000,
  })

  // v0.3.3: the instruments' counts are the page's opening sentence.
  await expect(page.getByText(/The other 3 answer( in about [^.]+)?\. Pier is switched off\.$/)).toBeVisible()
  await axe(page, '/indexers')

  // System: the indexer health items, with a fix link.
  await page.goto('/system')
  const checks = page.getByRole('region', { name: 'Health checks' })
  await expect(checks.getByText('Indexer Breakwater is resting: it asked to slow down')).toBeVisible()
  await expect(checks.getByText('▲ Resting until 14:20')).toBeVisible()
  await expect(
    checks.getByRole('button', { name: 'Try now: Indexer Breakwater is resting: it asked to slow down' }),
  ).toBeVisible()
  await expect(checks.getByText(/Harbour, Gull, Lighthouse healthy · Pier switched off by you/)).toBeVisible()
  await axe(page, '/system')
  await checks.getByRole('link', { name: 'Open indexers' }).first().click()
  await expect(page).toHaveURL(/\/indexers$/)
})

test('phone layout (390 px): indexer pages fit the screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  for (const [path, heading] of [
    ['/indexers', 'Indexers'],
    ['/system', 'System'],
  ] as const) {
    await page.goto(path)
    await expect(page.getByRole('heading', { name: heading, level: 1 })).toBeVisible()
    await page.waitForTimeout(500)
    const { sw, vw } = await page.evaluate(() => ({
      sw: document.documentElement.scrollWidth,
      vw: document.documentElement.clientWidth,
    }))
    expect(sw, `${path} is wider than the screen`).toBeLessThanOrEqual(vw)
    await axe(page, `${path} at 390 px`)
  }
})
