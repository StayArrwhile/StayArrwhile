import { writeFileSync } from 'node:fs'
import { expect, test } from '@playwright/test'
import { login } from './helpers'

// v0.3.0 (F25 phase 1): time to first poster on Films with 10,000 films
// (docs/design/f25/plan.md: "no worse than v0.2.6"). With E2E_TIMING=<file> it
// writes what it measured; skipped otherwise. The same file runs on the
// release before, so it finds a poster by its shape and its link, not by
// anything either shell names:
//
//   npx playwright test phase1 phase2 v030-timing
//
// (phase 1 makes the owner, phase 2 connects TMDB and seeds the 10,000.)
const file = process.env.E2E_TIMING
test.skip(!file, 'only when measuring (E2E_TIMING)')

declare global {
  interface Window {
    __firstPoster?: number
  }
}

test('time to first poster on Films, 10,000 films', async ({ page }) => {
  test.setTimeout(300_000)
  await login(page)
  const list = await page.request.get('/api/v1/films?limit=1')
  expect(list.ok()).toBe(true)
  const total = ((await list.json()) as { total?: number }).total ?? 0
  expect(total, 'the 10,000-film seed (phase 2) must have run').toBeGreaterThan(9_000)

  // Runs in the page before anything else: notes the moment a poster-sized
  // link to a film is laid out, with its picture (if it has one) loaded.
  await page.addInitScript(() => {
    const look = () => {
      const main = document.querySelector('main')
      for (const a of main ? Array.from(main.querySelectorAll('a[href]')) : []) {
        if (!/\/films\/\d+/.test(a.getAttribute('href') ?? '')) continue
        const r = a.getBoundingClientRect()
        if (r.width < 90 || r.width > 260 || r.height < 130) continue
        const img = a.querySelector('img')
        if (img && !(img.complete && img.naturalWidth > 0)) continue
        window.__firstPoster = performance.now()
        return
      }
      requestAnimationFrame(look)
    }
    requestAnimationFrame(look)
  })

  const runs: number[] = []
  for (let i = 0; i < 12; i++) {
    await page.goto('/films')
    await page.waitForFunction(() => window.__firstPoster !== undefined, undefined, { timeout: 30_000 })
    runs.push(Math.round(await page.evaluate(() => window.__firstPoster!)))
  }
  // The first two loads warm the server's and the browser's caches.
  const warm = runs.slice(2).sort((a, b) => a - b)
  const median = warm[Math.floor(warm.length / 2)]!
  const result = {
    films: total,
    runsMs: runs,
    warmMedianMs: median,
    warmMinMs: warm[0],
    warmMaxMs: warm.at(-1),
  }
  writeFileSync(file!, JSON.stringify(result, null, 2))
  console.log(`time to first poster: ${JSON.stringify(result)}`)
})
