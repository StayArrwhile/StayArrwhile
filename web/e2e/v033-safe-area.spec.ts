import { expect, test, type Page } from '@playwright/test'
import { login, openPalette } from './helpers'

// The owner's iPhone 15 Pro Max as a home-screen app (field notes item 70):
// the page draws under the status bar (viewport-fit=cover with a
// black-translucent status bar), so the top bar sat under it and Search,
// the bridge and the account couldn't be reached. Chromium has no notch,
// so the insets are set through their tokens (--safe-top and the sides),
// which read env(safe-area-inset-*) on a real phone.
const top = 59 // the status bar of an iPhone 15 Pro Max, in CSS px

async function insets(page: Page, t: number, side = 0) {
  await page.addInitScript(
    ([t, side]) => {
      // Before the page's own HTML is parsed there is no <head> to add to.
      document.addEventListener('DOMContentLoaded', () => {
        const s = document.createElement('style')
        s.textContent = `:root { --safe-top: ${t}px !important; --safe-left: ${side}px !important; --safe-right: ${side}px !important }`
        document.head.appendChild(s)
      })
    },
    [t, side] as const,
  )
}

/** Every control on screen that starts above the inset (or within the sides). */
async function under(page: Page, t: number, side = 0): Promise<string[]> {
  return page.evaluate(
    ([t, side]) => {
      const vw = document.documentElement.clientWidth
      const out: string[] = []
      const sel =
        'a[href], button, input, select, textarea, [role="button"], [role="combobox"], [role="tab"], [role="switch"]'
      for (const el of Array.from(document.querySelectorAll(sel))) {
        const cs = getComputedStyle(el)
        if (cs.visibility === 'hidden' || cs.display === 'none' || Number(cs.opacity) === 0) continue
        if (el.closest('[aria-hidden="true"], [inert]')) continue
        // The skip link and other sr-only pieces are clipped away.
        if (/^rect\(0(px)?,? 0(px)?,? 0(px)?,? 0(px)?\)$/.test(cs.clip)) continue
        const r = el.getBoundingClientRect()
        if (r.width === 0 || r.height === 0 || r.bottom <= 0 || r.top >= window.innerHeight) continue
        const name = (el.getAttribute('aria-label') || el.textContent || el.tagName).trim().slice(0, 40)
        if (r.top < t - 0.5) out.push(`${name} starts at ${Math.round(r.top)} px`)
        if (side && (r.left < side - 0.5 || r.right > vw - side + 0.5))
          out.push(`${name} reaches ${Math.round(r.left)}–${Math.round(r.right)} px`)
      }
      return out
    },
    [t, side] as const,
  )
}

test('on an iPhone home-screen app, nothing tappable sits under the status bar', async ({ page }) => {
  test.setTimeout(120_000)
  await insets(page, top)
  await page.setViewportSize({ width: 430, height: 932 })
  await login(page)

  // Home: the top bar starts below the status bar, and keeps 44 px targets.
  await page.goto('/')
  const search = page.getByRole('banner').getByRole('button', { name: /^Search/ })
  const account = page.getByRole('button', { name: /Account menu$/ })
  for (const b of [search, account]) {
    const box = (await b.boundingBox())!
    expect(box.y, 'below the status bar').toBeGreaterThanOrEqual(top)
    expect(box.height, '44 px target').toBeGreaterThanOrEqual(44)
  }
  expect(await under(page, top)).toEqual([])

  // A title page: the Back chip and the hero's controls.
  await page.goto('/title/film/812001')
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  expect(await under(page, top)).toEqual([])

  // A page with the bridge's list.
  await page.goto('/settings/notifications')
  await expect(page.getByRole('heading', { name: 'Notifications', level: 1 })).toBeVisible()
  expect(await under(page, top)).toEqual([])

  // A dialog from the older pages (it sat 6 % of the screen from the top).
  await page.getByRole('button', { name: /^(Edit|Set up) Discord$/ }).click()
  await expect(page.getByRole('dialog', { name: 'Discord' })).toBeVisible()
  expect(await under(page, top)).toEqual([])
  await page.keyboard.press('Escape')

  // The palette: full screen on a phone.
  const palette = await openPalette(page)
  await expect(palette.getByRole('combobox')).toBeVisible()
  expect(await under(page, top)).toEqual([])
  await page.keyboard.press('Escape')

  // A sheet over a page (a title opened from the Films rows: the peek sheet
  // on a phone), when the library has a film.
  await page.goto('/films')
  const poster = page.locator('main a[href*="/title/film/"]').first()
  if (await poster.count()) {
    await poster.click()
    await expect(page.getByRole('dialog').first()).toBeVisible()
    expect(await under(page, top)).toEqual([])
  }
})

test('on an iPhone held sideways, the top bar keeps clear of the notch at the sides', async ({ page }) => {
  await insets(page, 0, top)
  await page.setViewportSize({ width: 932, height: 430 })
  await login(page)
  await page.goto('/')
  await expect(page.getByRole('banner').getByRole('button', { name: /^Search/ })).toBeVisible()
  const bar = await page.getByRole('banner').evaluate((el) =>
    Array.from(el.querySelectorAll('a[href], button'))
      .map((c) => c.getBoundingClientRect())
      .filter((r) => r.width > 0)
      .map((r) => [Math.round(r.left), Math.round(r.right)]),
  )
  for (const [l, r] of bar) {
    expect(l).toBeGreaterThanOrEqual(top)
    expect(r).toBeLessThanOrEqual(932 - top)
  }
})
