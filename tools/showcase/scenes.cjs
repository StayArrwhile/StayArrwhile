// The showcase pictures, one function each (names for --only / -Only).
// Stills are taken with reduced motion; clips with motion on. Everything is
// captured at device scale 2.
//
// Clips are framed on their subject, not the whole page: a 1000 px window
// scrolled to the part that matters, cropped below the top bar, exported
// 1760 px wide, so the interface's words can be read where GitHub shows them
// (about 880 px). Below about 1300 px the bar's links run under Search
// (field notes item 73), so a clip either leaves the bar out or is taken at
// 1360 px with the whole bar (Discover and the indexer picker, which open
// dialogs near the top of the window).
'use strict'

module.exports = ({ settle, record, glide, shot, clip, newPage, log, encoderStrip }) => {
  const desk = (h = 900, motion) => newPage(1440, h, motion)
  const framed = (w = 1000, h = 700) => newPage(w, h, 'no-preference')
  const clipOpts = { fps: 8, quality: 0.9 }
  // Everything under the fixed top bar, scaled to 1760 px wide.
  const belowBar = async (p) => {
    const vp = p.viewportSize()
    // Its height, not where it is now: on a title page it slides in on scroll.
    const bar = Math.ceil(await p.evaluate(() => document.querySelector('header')?.offsetHeight ?? 64))
    // 4 px more: the active link's underline sits just below the bar.
    const top = bar + 4
    return { ...clipOpts, crop: { x: 0, y: top * 2, w: vp.width * 2, h: (vp.height - top) * 2 }, scale: 1760 / (vp.width * 2) }
  }
  // Dune: Part Two arrives last in the seed, so it's Home's latest arrival too.
  const titlePage = '/title/film/693134'
  const smoothScroll = async (p, dy, steps = 24, gap = 40) => {
    for (let i = 0; i < steps; i++) {
      await p.mouse.wheel(0, dy / steps)
      await p.waitForTimeout(gap)
    }
  }
  // Scrolls so an element's top sits `margin` px below the top bar.
  const scrollTo = async (p, locator, margin = 76) => {
    await locator.evaluate((el, m) => window.scrollTo(0, el.getBoundingClientRect().top + window.scrollY - m), margin)
    await p.waitForTimeout(400)
  }
  const done = async (p) => p.context().close()

  return {
    // --- stills, 1440 px wide (2880 px at device scale 2) ---------------------------
    async home() {
      const p = await desk(1350)
      await p.goto('/')
      // Twice: Needs you's cards arrive after the page, and their posters after them.
      await settle(p, 1500)
      await settle(p, 1000)
      await shot(p, 'home.webp')
      await done(p)
    },
    async discover() {
      const p = await desk()
      await p.goto('/discover')
      await settle(p, 1500)
      await shot(p, 'discover.webp')
      await done(p)
    },
    async title() {
      const p = await desk()
      await p.goto(titlePage)
      await settle(p, 1500)
      await shot(p, 'title.webp')
      await done(p)
    },
    async indexers() {
      const p = await desk()
      await p.goto('/indexers')
      await settle(p, 1000)
      await shot(p, 'indexers.webp')
      await done(p)
    },
    async decision() {
      const p = await desk()
      await p.goto(titlePage + '/releases')
      await settle(p, 500)
      await p.getByRole('button', { name: 'Search now' }).click()
      await p.getByText('Example indexer', { exact: false }).first().waitFor()
      await p.waitForTimeout(1500)
      await p.getByRole('heading', { name: 'Interactive search' }).evaluate((h) => h.scrollIntoView({ block: 'start' }))
      await p.mouse.wheel(0, -90)
      await settle(p, 800)
      await shot(p, 'decision.webp')
      await done(p)
    },
    // --- three phone screens side by side, 390 px each ---------------------------
    async phone() {
      const shots = []
      for (const path of ['/', '/discover', titlePage]) {
        const p = await newPage(390, 844)
        await p.goto(path)
        await settle(p, 1500)
        shots.push((await p.screenshot()).toString('base64'))
        await done(p)
      }
      await encoderStrip('phone.webp', shots)
    },
    // --- clips -----------------------------------------------------------------------
    // Needs you, then the harbour board: approve a household request, then
    // scroll to the downloads at sea, the delayed one and the docked ones.
    async 'clip-home'() {
      const p = await framed()
      await p.goto('/')
      await settle(p, 1500)
      await settle(p, 800)
      await scrollTo(p, p.getByRole('heading', { name: 'Needs you' }))
      await p.mouse.move(500, 650)
      const frames = await record(p, async () => {
        await p.waitForTimeout(1200)
        const approve = p.getByRole('button', { name: /^Approve: / }).first()
        await glide(p, approve)
        await p.waitForTimeout(400)
        await approve.click()
        await p.waitForTimeout(2200)
        await p.mouse.move(500, 690, { steps: 8 })
        await smoothScroll(p, 330, 16, 50)
        await p.waitForTimeout(3000)
      })
      await clip('clip-home.webp', frames, await belowBar(p))
      await done(p)
    },
    // A row and its preview cards, then the title opening over the page.
    async 'clip-discover'() {
      const p = await framed(1360, 800)
      await p.goto('/discover')
      await settle(p, 1500)
      const posters = p.locator('main a[href*="/title/"]')
      await scrollTo(p, p.getByRole('heading', { name: 'Trending this week' }), 70)
      await p.mouse.move(500, 20)
      const frames = await record(p, async () => {
        await p.waitForTimeout(600)
        for (const i of [1, 3]) {
          await glide(p, posters.nth(i), 12)
          await p.waitForTimeout(1600)
        }
        const pick = posters.nth(4)
        await glide(p, pick, 10)
        await p.waitForTimeout(1200)
        await pick.click()
        await settle(p, 2600)
      })
      await clip('clip-discover.webp', frames, { ...clipOpts, scale: 1760 / 2720 })
      await done(p)
    },
    async 'clip-indexers'() {
      // At 1360 px with the whole bar: the picker opens at the top of the
      // window, so cropping below the bar would cut its title.
      const p = await framed(1360, 800)
      await p.goto('/indexers')
      await settle(p, 800)
      const add = p.getByRole('button', { name: 'Add indexer' })
      const first = await record(p, async () => {
        await p.waitForTimeout(1200)
        await glide(p, add)
        await p.waitForTimeout(500)
      })
      // A cut, not the picker's whole A-to-Z list: some bundled sites'
      // descriptions aren't for a README. Filled at once, as typing letter
      // by letter lists other sites on the way.
      await add.click()
      const find = p.getByLabel('Find a site')
      await find.waitFor()
      await find.fill('ext.to')
      await p.waitForTimeout(800)
      const second = await record(p, async () => {
        await p.waitForTimeout(1700)
        const ext = p.getByRole('dialog').getByText('EXT', { exact: true }).first()
        await glide(p, ext)
        await ext.click()
        await p.getByText('FlareSolverr is answering').waitFor({ timeout: 15_000 }).catch(() => log('no FlareSolverr line'))
        await p.waitForTimeout(3000)
        // Never "Test and save": that would reach the real site.
      })
      // Join the two takes: the second starts a moment after the first ends.
      const shift = first[first.length - 1].t + 0.25 - second[0].t
      const frames = [...first, ...second.map((f) => ({ ...f, t: f.t + shift }))]
      await clip('clip-indexers.webp', frames, { ...clipOpts, scale: 1760 / 2720 })
      await done(p)
    },
    // The verdicts table: every release and why it would or wouldn't be grabbed.
    async 'clip-decision'() {
      // Wider: the verdicts table needs 1120 px for its last columns.
      const p = await framed(1120)
      await p.goto(titlePage + '/releases')
      await settle(p, 1200)
      // Search once first, so the page is long enough to start on the table:
      // scrolling down from the hero, a title page's top bar slides in and
      // would show in the frame.
      await p.getByRole('button', { name: 'Search now' }).click()
      await p.getByText('1 of 1 indexers answered').waitFor({ timeout: 15_000 }).catch(() => {})
      await p.waitForTimeout(800)
      await scrollTo(p, p.getByRole('heading', { name: 'Interactive search' }), 84)
      await p.mouse.move(560, 600)
      const frames = await record(p, async () => {
        await p.waitForTimeout(800)
        const again = p.getByRole('button', { name: 'Search again' })
        await glide(p, again)
        await again.click()
        await p.waitForTimeout(2600)
        await p.mouse.move(560, 450, { steps: 8 })
        await smoothScroll(p, 320, 16, 50)
        await p.waitForTimeout(2600)
        await smoothScroll(p, 320, 16, 50)
        await p.waitForTimeout(2600)
      })
      await clip('clip-decision.webp', frames, await belowBar(p))
      await done(p)
    },
  }
}
