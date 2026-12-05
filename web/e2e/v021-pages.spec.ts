import { expect, test, type Browser, type Page } from '@playwright/test'
import { axe, login, mainNav, mainNavNames } from './helpers'

// v0.2.1 · F7 (docs/field-notes.md): page access per user. A new member
// sees Home, Discover and Requests only and lands on Home (Home since
// v0.3.0, F25); a direct link to another page goes to their landing page;
// the owner switches pages on.
test.describe.configure({ mode: 'serial' })

const realPlex = /^https?:\/\/([a-z0-9-]+\.)*plex\.(tv|direct)\//i
const irisPassword = 'a long local password for iris'
const junPassword = 'a long local password for jun'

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

async function signIn(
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
  return page
}

test('pages: a new member sees Home, Discover and Requests only, and a page switched on appears', async ({
  page,
  browser,
  baseURL,
}) => {
  test.setTimeout(120_000)
  await login(page)
  const iris = await call(page, 'POST', '/users', {
    displayName: 'Iris',
    username: 'iris',
    role: 'member',
    password: irisPassword,
  })
  // v0.3.0 (F25): Home is one of a new member's pages, and where they land.
  expect(iris.pages).toEqual(['discover', 'requests', 'overview'])
  expect(iris.landingPage).toBe('overview')

  const m = await signIn(browser, baseURL, 'iris', irisPassword)
  await expect(m).toHaveURL(/\/$/)
  await expect(m.getByRole('heading', { name: 'Home', level: 1 })).toBeAttached()
  expect(await mainNavNames(m)).toEqual(['Home', 'Discover', 'Requests'])
  await axe(m, 'Home (member with the default pages)')

  // Direct links to the other pages go to the landing page, with no error.
  for (const path of ['/films', '/films/1', '/series', '/music', '/forecast', '/activity', '/library']) {
    await m.goto(path)
    await expect(m, path).toHaveURL(/\/$/)
    await expect(m.getByRole('heading', { name: 'Home', level: 1 })).toBeAttached()
    await expect(m.getByText('Not available to your account')).toHaveCount(0)
  }
  await m.goto('/discover')
  await expect(m.getByRole('heading', { name: 'Discover', level: 1 })).toBeAttached()
  await axe(m, '/discover (member with the default pages)')
  await m.goto('/requests')
  await expect(m.getByRole('heading', { name: 'Requests', level: 1 })).toBeVisible()
  await axe(m, '/requests (member with the default pages)')

  // The owner switches Films on for Iris and lands her there.
  await page.goto(`/settings/users/${iris.id}`)
  const pages = page
    .getByRole('region', { name: /^Pages/ })
    .or(page.locator('section[aria-labelledby="pages-h"]'))
  await expect(pages.getByRole('switch', { name: 'Show Discover to Iris' })).toHaveAttribute(
    'aria-checked',
    'true',
  )
  await expect(pages.getByRole('switch', { name: 'Show Home to Iris' })).toHaveAttribute(
    'aria-checked',
    'true',
  )
  await expect(pages.getByRole('switch', { name: 'Show Films to Iris' })).toHaveAttribute(
    'aria-checked',
    'false',
  )
  await pages.getByRole('switch', { name: 'Show Films to Iris' }).click()
  await page.getByLabel('Lands on', { exact: true }).selectOption({ label: 'Films' })
  await expect(pages.getByText('◆ LANDS HERE')).toHaveCount(1)
  await axe(page, '/settings/users/:id with pages')
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(page.getByRole('button', { name: 'Saved' })).toBeVisible()

  // Iris: Films appears in the bar, and she now lands on it. A landing page
  // the owner sets in People sticks.
  await m.goto('/')
  await expect(m).toHaveURL(/\/films$/)
  await expect(m.getByRole('heading', { name: 'Films', level: 1 })).toBeVisible()
  expect(await mainNavNames(m)).toEqual(['Home', 'Discover', 'Films', 'Requests'])
  await axe(m, '/films (member with Films switched on)')
  // Home is still hers, at /overview now.
  await mainNav(m).getByRole('link', { name: 'Home', exact: true }).click()
  await expect(m).toHaveURL(/\/overview$/)
  await m.context().close()
})

test('pages at 390 px: a default member has the Home, Discover and Requests tabs only', async ({
  page,
  browser,
  baseURL,
}) => {
  await login(page)
  await call(page, 'POST', '/users', {
    displayName: 'Jun',
    username: 'jun',
    role: 'member',
    password: junPassword,
  })
  const m = await signIn(browser, baseURL, 'jun', junPassword, 390)
  await expect(m).toHaveURL(/\/$/)
  const tabs = mainNav(m)
  await expect(tabs).toBeVisible()
  expect(await mainNavNames(m)).toEqual(['Home', 'Discover', 'Requests'])
  for (const h of await tabs
    .locator('a')
    .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height))) {
    expect(h).toBeGreaterThanOrEqual(44)
  }
  for (const path of ['/', '/discover', '/requests', '/films']) {
    await m.goto(path)
    await m.waitForLoadState('networkidle')
    const w = await m.evaluate(() => document.documentElement.scrollWidth)
    expect(w, `${path} fits 390 px`).toBeLessThanOrEqual(390)
  }
  await expect(m).toHaveURL(/\/$/) // /films went to the landing page
  await axe(m, 'Home at 390 px (member with the default pages)')
  await m.context().close()
})
