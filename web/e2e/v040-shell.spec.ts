import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { login } from './helpers'

// v0.4.0, items 71 and 73: search you can see on a phone, and a top bar
// whose links give way to Search instead of running under it.

/**
 * Every top-bar link (and More) that is cut by the nav's edge or overlaps
 * another control in the bar, in words; empty when the bar is clear.
 */
async function barProblems(page: Page): Promise<string[]> {
  return page.getByRole('banner').evaluate((bar) => {
    const nav = bar.querySelector('nav[aria-label="Main"]')
    if (!nav) return ['no main nav']
    const n = nav.getBoundingClientRect()
    const links = Array.from(nav.querySelectorAll('a[href], button')).filter(
      (el) => !el.closest('[aria-hidden="true"]'),
    )
    const others = Array.from(bar.querySelectorAll('a[href], button')).filter(
      (el) => !nav.contains(el) && el.getBoundingClientRect().width > 0,
    )
    const out: string[] = []
    for (const l of links) {
      const r = l.getBoundingClientRect()
      const name = (l.textContent || '').trim()
      if (r.width === 0) continue
      if (r.left < n.left - 0.5 || r.right > n.right + 0.5) out.push(`${name} is cut at the nav's edge`)
      if ((l as HTMLElement).scrollWidth > (l as HTMLElement).clientWidth + 1)
        out.push(`${name}'s words are cut`)
      for (const o of others) {
        const q = o.getBoundingClientRect()
        if (r.left < q.right && q.left < r.right && r.top < q.bottom && q.top < r.bottom)
          out.push(
            `${name} overlaps ${(o.getAttribute('aria-label') || o.textContent || '').trim().slice(0, 30)}`,
          )
      }
    }
    return out
  })
}

test('the top bar’s links never run under Search, 860 to 1300 px (item 73)', async ({ page }) => {
  test.setTimeout(120_000)
  await login(page)
  const places = ['Home', 'Discover', 'Films', 'Series', 'Music', 'Coming up']
  for (const width of [860, 900, 960, 1024, 1120, 1200, 1280, 1300, 1440]) {
    await page.setViewportSize({ width, height: 900 })
    const summary = page.waitForResponse((r) => r.url().includes('/api/v1/system/summary'))
    await page.goto('/')
    const nav = page.getByRole('navigation', { name: 'Main' })
    await expect(nav.getByRole('link', { name: 'Home' })).toBeVisible()
    // The status chip and The bridge arrive after the first paint (with the
    // session and the counts) and narrow the nav; the bar measures again at
    // the next frame. Read in between, all six links still stood in the
    // wider nav (the v0.4.0 pre-flight, six lanes on one PC): the bar is
    // judged once it settles. The chip says "All calm" until the summary
    // comes, then "5 need you", which is wider: wait for it.
    await summary
    await expect.poll(() => barProblems(page), { message: `at ${width} px` }).toEqual([])
    // Every place is still one click away: in the bar or under More. The
    // bar fits again whenever the chip's words change (live updates too),
    // so the bar and More's menu are read in one moment: read apart, a
    // change in between counted Music and Coming up in both (v0.4.3).
    const more = nav.getByRole('button', { name: /^More/ })
    const menu = page.getByRole('menu')
    const opened = await more.isVisible()
    if (opened) {
      await more.click()
      await expect(menu).toBeVisible()
    }
    const seen = await page.evaluate(() => {
      const bar = document.querySelector('nav[aria-label="Main"]')
      const words = (els: Iterable<Element>) => Array.from(els, (el) => (el.textContent || '').trim())
      return [
        ...words(bar?.querySelectorAll('a[href]') ?? []),
        ...words(document.querySelectorAll('[role="menu"] [role="menuitem"]')),
      ]
    })
    if (opened) {
      await page.keyboard.press('Escape')
      await expect(menu).toBeHidden()
      await expect(more).toBeFocused()
    }
    expect(seen, `at ${width} px`).toEqual(places)
  }
})

test('a phone has a search field you can see on Discover, Home and the library (item 71)', async ({
  page,
}) => {
  await login(page)
  await page.setViewportSize({ width: 390, height: 844 })
  for (const path of ['/discover', '/', '/films', '/series']) {
    await page.goto(path)
    const field = page.getByRole('button', { name: 'Search films, series and people' })
    await expect(field, path).toBeVisible()
    const box = (await field.boundingBox())!
    expect(box.height, `${path}: a 44 px target`).toBeGreaterThanOrEqual(44)
    await field.click()
    const palette = page.getByRole('dialog', { name: 'Search, add or run a command' })
    await expect(palette.getByRole('combobox'), path).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(palette).toBeHidden()
  }
  // From 640 px the bar's own Search box shows its word, and the field goes.
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto('/discover')
  await expect(page.getByRole('button', { name: 'Search films, series and people' })).toBeHidden()
})

// Item 75: a film with no poster draws placeholder geometry. One shape
// reached below the art box and axe read it as the background of the
// words under the card (1.59:1). Every poster-less card on Home and in
// Films passes axe's contrast check now.
test('a poster-less card’s words keep their contrast (item 75)', async ({ page }) => {
  // The poster-less films are phase 2's 10,000-film seed, which the
  // README's run (E2E_MEDIA) leaves out.
  test.skip(!!process.env.E2E_MEDIA, 'not while taking the README screenshots')
  await login(page)
  let checked = 0
  for (const path of ['/', '/films']) {
    await page.goto(path)
    await page.waitForLoadState('networkidle')
    const marked = await page.evaluate(() => {
      let n = 0
      for (const card of Array.from(document.querySelectorAll('[data-poster]'))) {
        if (card.querySelector('img') || card.closest('[aria-hidden="true"]')) continue
        card.setAttribute('data-posterless', String(n++))
      }
      return n
    })
    if (marked === 0) continue
    await page.emulateMedia({ reducedMotion: 'reduce' })
    const res = await new AxeBuilder({ page })
      .include('[data-posterless]')
      .withRules(['color-contrast'])
      .analyze()
    const bad = res.violations.flatMap((v) =>
      v.nodes.map((n) => `${path}: ${n.target.join(' ')} — ${n.failureSummary}`),
    )
    expect(bad).toEqual([])
    checked += marked
  }
  expect(checked, 'the fixtures have poster-less films (5000012)').toBeGreaterThan(0)
})
