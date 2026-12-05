import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { call, login } from './helpers'

// v0.4.0 (the autopilot, items 71 and 73): the after pictures, with
// E2E_SHOTS=<folder> (tools\media.ps1 -Shots <folder>). Skipped in a normal
// run. The before set is v0.3.3's after set (v033-shots.spec.ts, which now
// reads E2E_SHOTS_V033): Home at 1000 and 390 px and Activity at 1440 px.
const out = process.env.E2E_SHOTS
test.skip(!out, 'only when taking the v0.4.0 pictures (E2E_SHOTS)')

const fakesHost = process.env.E2E_FAKES_HOST ?? '127.0.0.1'
const qbit = `http://${fakesHost}:7705`

/** Opens a route and lets its pictures on screen arrive. */
async function open(page: Page, path: string) {
  await page.goto(path)
  await page.waitForLoadState('networkidle')
  await expect(page.locator('h1, h2').first()).toBeVisible()
  await page
    .waitForFunction(() => Array.from(document.images).every((i) => i.complete), undefined, {
      timeout: 10_000,
    })
    .catch(() => {})
  await page.waitForTimeout(400)
}

type Settings = Record<string, Record<string, unknown>>

test('v0.4.0 pictures: Settings · Autopilot, the VPN guard, a phone’s search and the top bar’s More', async ({
  page,
}) => {
  test.setTimeout(240_000)
  mkdirSync(out!, { recursive: true })
  await login(page)
  const shot = (name: string, full = false) =>
    page.screenshot({ path: join(out!, `${name}.png`), fullPage: full })
  const before = (await call(page, 'GET', '/autopilot/settings')) as Settings

  try {
    // Settings · Autopilot, as a new install has it.
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 })
      await open(page, '/settings/autopilot')
      await shot(`autopilot-settings-${width}`)
      await shot(`autopilot-settings-${width}-full`, true)
    }

    // The VPN guard: qBittorrent is bound to wg0, which goes.
    await page.request.post(`${qbit}/_fake/interfaces?bound=wg0&up=wg0,eth0`)
    await call(page, 'PUT', '/autopilot/settings', {
      ...before,
      vpn: { ...before.vpn, mode: 'auto', clientInterface: true },
    })
    await call(page, 'POST', '/autopilot/vpn')
    await page.request.post(`${qbit}/_fake/interfaces?bound=wg0&up=eth0`)
    const down = (await call(page, 'POST', '/autopilot/vpn')) as { down: boolean }
    expect(down.down).toBe(true)
    await page.setViewportSize({ width: 1440, height: 900 })
    await open(page, '/')
    await expect(page.getByRole('region', { name: /^Needs you/ })).toContainText('VPN down')
    await shot('home-vpn-down-1440')
    await open(page, '/activity')
    await page.getByRole('heading', { name: 'Autopilot', level: 2 }).scrollIntoViewIfNeeded()
    await shot('activity-autopilot-1440')
    await shot('activity-autopilot-1440-full', true)
    await open(page, '/settings/autopilot')
    await page.locator('#vpn').scrollIntoViewIfNeeded()
    await shot('autopilot-vpn-down-1440')
    await page.setViewportSize({ width: 390, height: 844 })
    await open(page, '/')
    await shot('home-vpn-down-390')

    // And back: the guard resumes what it paused.
    await page.request.post(`${qbit}/_fake/interfaces?bound=wg0&up=wg0,eth0`)
    await call(page, 'POST', '/autopilot/vpn')

    // Item 71: a phone's Discover and Home start with search you can see.
    await open(page, '/discover')
    await shot('discover-390')
    await page.getByRole('button', { name: 'Search films, series and people' }).click()
    await expect(page.getByRole('dialog', { name: 'Search, add or run a command' })).toBeVisible()
    await shot('discover-390-search-open')
    await page.keyboard.press('Escape')

    // Item 73: the top bar at 1000 and 1120 px, with More open.
    for (const width of [1000, 1120]) {
      await page.setViewportSize({ width, height: 900 })
      await open(page, '/')
      await shot(`home-${width}`)
      const more = page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: /^More/ })
      if (await more.isVisible()) {
        await more.click()
        await expect(page.getByRole('menu')).toBeVisible()
        // The menu settles in (a fade): shot before it ends, its links look dim.
        await page
          .getByRole('menu')
          .evaluate((m) => Promise.all(m.getAnimations({ subtree: true }).map((a) => a.finished)))
        await shot(`topbar-more-${width}`)
        await page.keyboard.press('Escape')
      }
    }
  } finally {
    // Leave the install as it was: the guard off, qBittorrent unbound.
    await call(page, 'PUT', '/autopilot/settings', before)
    await page.request.post(`${qbit}/_fake/interfaces?bound=&up=`)
  }
})
