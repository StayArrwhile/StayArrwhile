// Records the profile's clips at device scale 2 (phone 3), with the page's own
// animations slowed to half speed and every pointer move and scroll slowed to
// match, so back-to-back screenshots (~15 a second) play back at ~30 fps.
//   node tools/showcase/profile/record.cjs [discover home phone autopilot] [--work <dir>]   -> <work>/raw/<name>/ (no names: all)
const fs = require('fs')
const c = require('./capture.cjs')
const path = require('path')
const args = process.argv.slice(2)
const opt = (n, d) => (args.includes('--' + n) ? args[args.indexOf('--' + n) + 1] : d)
// Raw frames, slides and the finished files go under --work (default the
// git-ignored .dev/profile): raw/, slides/ and out/.
const work = path.resolve(opt('work', path.join(c.repo, '.dev/profile')))
const names = args.filter((a, i) => !a.startsWith('--') && !(i > 0 && args[i - 1].startsWith('--')))
const SLOW = 0.5 // the page's animations run at this rate; everything I do takes 1/SLOW as long
const T = (ms) => ms / SLOW

async function slow(p) {
  const cdp = await p.context().newCDPSession(p)
  await cdp.send('Animation.enable')
  await cdp.send('Animation.setPlaybackRate', { playbackRate: SLOW })
  return cdp
}
async function rowPosters(p, heading) {
  const posters = p.locator('main a[href*="/title/"]')
  const idx = await p.evaluate((name) => {
    const h = [...document.querySelectorAll('main h2, main h3')].find((e) => e.textContent.trim() === name)
    const top = h.getBoundingClientRect().bottom
    return [...document.querySelectorAll('main a[href*="/title/"]')].map((a, i) => [i, a.getBoundingClientRect()])
      .filter(([, b]) => b.top > top && b.top < top + 120 && b.width > 40).map(([i]) => i)
  }, heading)
  return idx.map((i) => posters.nth(i))
}
const scenes = {
  async discover(browser) {
    const p = await c.open(browser, { w: 1360, h: 800 })
    await p.goto('/discover')
    await c.settle(p, 1500)
    await p.getByRole('heading', { name: 'Trending this week' }).evaluate((el) => window.scrollTo(0, el.getBoundingClientRect().top + scrollY - 76))
    await c.settle(p, 1200)
    const posters = { nth: ((row) => (i) => row[i])(await rowPosters(p, 'Trending this week')) }
    await p.mouse.move(1300, 760); p.__pt = { x: 1300, y: 760 }
    await slow(p)
    return c.shots(p, async () => {
      await p.waitForTimeout(T(600))
      await c.glide(p, posters.nth(1), T(650)); await p.waitForTimeout(T(1500))
      await c.glide(p, posters.nth(3), T(600)); await p.waitForTimeout(T(1500))
      const pick = posters.nth(0)
      await c.glide(p, pick, T(500)); await p.waitForTimeout(T(500))
      await pick.click()
      await p.waitForTimeout(T(2000))
      await p.waitForTimeout(T(400))
      await c.glide(p, { x: 1330, y: 770, width: 0, height: 0 }, T(500))
      await p.waitForTimeout(T(2200))
    })
  },
  async home(browser) {
    const p = await c.open(browser, { w: 1360, h: 800 })
    await p.goto('/')
    await c.settle(p, 1500)
    await c.settle(p, 800)
    await p.mouse.move(1340, 780)
    await slow(p)
    return c.shots(p, async () => {
      await p.waitForTimeout(T(1400))
      const board = p.getByRole('heading', { name: 'Harbour board' })
      const dy = await board.evaluate((el) => el.getBoundingClientRect().top - 90)
      await c.scrollBy(p, Math.round(dy), T(1200))
      await p.waitForTimeout(T(3200))
    })
  },
  async phone(browser) {
    const p = await c.open(browser, { w: 390, h: 844, dpr: 3, touch: true })
    await p.goto('/')
    await c.settle(p, 1500)
    await c.settle(p, 800)
    await p.mouse.move(380, 830); p.__pt = { x: 380, y: 830 }
    await slow(p)
    return c.shots(p, async () => {
      await p.waitForTimeout(T(1000))
      await c.scrollBy(p, 420, T(1100))
      await p.waitForTimeout(T(900))
      const tab = p.getByRole('navigation').last().getByRole('link', { name: /Discover/ })
      await c.glide(p, tab, T(500)); await p.waitForTimeout(T(250))
      await tab.click()
      await p.waitForTimeout(T(1600))
      await p.waitForTimeout(T(400))
      const pick = (await rowPosters(p, 'Trending this week'))[0]
      await p.waitForTimeout(T(400))
      await c.glide(p, pick, T(500)); await p.waitForTimeout(T(250))
      await pick.click()
      await p.waitForTimeout(T(1400))
      const details = p.getByRole('dialog').getByRole('link', { name: /Details/ }).first()
      await c.glide(p, details, T(450)); await p.waitForTimeout(T(250))
      await details.click()
      await p.waitForTimeout(T(1800))
      await c.scrollBy(p, 380, T(1100))
      await p.waitForTimeout(T(1600))
    })
  },
  async autopilot(browser) {
    const p = await c.open(browser, { w: 1360, h: 800 })
    await p.goto('/')
    await c.settle(p, 1500)
    await c.settle(p, 800)
    await p.getByRole('heading', { name: 'Needs you' }).evaluate((el) => window.scrollTo(0, el.getBoundingClientRect().top + scrollY - 84))
    await p.waitForTimeout(500)
    await p.mouse.move(1000, 760); p.__pt = { x: 1000, y: 760 }
    await slow(p)
    const rescue = p.getByRole('button', { name: /Rescue now/ }).first()
    const a = await c.shots(p, async () => {
      await p.waitForTimeout(T(1300))
      await c.glide(p, rescue, T(650)); await p.waitForTimeout(T(350))
      await rescue.click()
      await p.waitForTimeout(T(1800))
    })
    await p.goto('/activity')
    await c.settle(p, 1200)
    await p.getByRole('heading', { name: 'Autopilot', level: 2 }).evaluate((el) => window.scrollTo(0, el.getBoundingClientRect().top + scrollY - 84))
    await p.waitForTimeout(400)
    await p.mouse.move(1300, 760)
    await slow(p)
    const b = await c.shots(p, async () => { await p.waitForTimeout(T(2800)) })
    await p.goto('/settings/autopilot')
    await c.settle(p, 1000)
    await p.getByRole('heading', { name: 'Stuck downloads' }).first().evaluate((el) => window.scrollTo(0, el.getBoundingClientRect().top + scrollY - 100))
    await p.waitForTimeout(400)
    await p.mouse.move(1000, 760); p.__pt = { x: 1000, y: 760 }
    await slow(p)
    const auto = p.getByRole('button', { name: 'Automatic', exact: true }).first()
    const d = await c.shots(p, async () => {
      await p.waitForTimeout(T(800))
      await c.glide(p, auto, T(600)); await p.waitForTimeout(T(300))
      await auto.click()
      await p.waitForTimeout(T(1700))
    })
    return c.join([a, b, d])
  },
}
;(async () => {
  fs.mkdirSync(path.join(work, 'raw'), { recursive: true })
  const browser = await c.chromium.launch({ channel: 'msedge' })
  for (const name of names.length ? names : Object.keys(scenes)) {
    const frames = await scenes[name](browser)
    const dir = path.join(work, 'raw', name)
    fs.rmSync(dir, { recursive: true, force: true }); fs.mkdirSync(dir)
    frames.forEach((f, i) => fs.writeFileSync(path.join(dir, `${String(i).padStart(5, '0')}.jpg`), Buffer.from(f.b64, 'base64')))
    fs.writeFileSync(path.join(dir, 'index.json'), JSON.stringify(frames.map((f) => f.t)))
    const dur = frames[frames.length - 1].t - frames[0].t
    c.log(name, frames.length, 'frames,', dur.toFixed(1), 's recorded,', (frames.length / dur).toFixed(1), 'fps raw')
  }
  await browser.close()
})().catch((e) => { console.error(e); process.exit(1) })
