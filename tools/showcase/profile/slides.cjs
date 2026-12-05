// The slideshow's stills: 1360 × 800 at device scale 2, saved as JPEG in <work>/slides/.
//   node tools/showcase/profile/slides.cjs [activity requests …] [--work <dir>]
const fs = require('fs')
const c = require('./capture.cjs')
const path = require('path')
const args = process.argv.slice(2)
const opt = (n, d) => (args.includes('--' + n) ? args[args.indexOf('--' + n) + 1] : d)
// Raw frames, slides and the finished files go under --work (default the
// git-ignored .dev/profile): raw/, slides/ and out/.
const work = path.resolve(opt('work', path.join(c.repo, '.dev/profile')))
const names = args.filter((a, i) => !a.startsWith('--') && !(i > 0 && args[i - 1].startsWith('--')))
const pages = [
  ['activity', '/activity'],
  ['requests', '/requests'],
  ['indexers', '/indexers'],
  ['profiles', '/settings/profiles'],
  ['naming', '/settings/media'],
  ['autopilot', '/settings/autopilot'],
  ['system', '/system'],
  ['people', '/settings/users'],
]
;(async () => {
  fs.mkdirSync(path.join(work, 'slides'), { recursive: true })
  const only = names
  const browser = await c.chromium.launch({ channel: 'msedge' })
  const p = await c.open(browser, { w: 1360, h: 800, motion: 'reduce' })
  for (const [name, route] of pages) {
    if (only.length && !only.includes(name)) continue
    await p.goto(route)
    await c.settle(p, 1500)
    if (name === 'indexers') {
      // The picker, filled at once with ext.to (its A-to-Z list isn't for a README).
      await p.getByRole('button', { name: 'Add indexer' }).click()
      const find = p.getByLabel('Find a site')
      await find.waitFor()
      await find.fill('ext.to')
      await p.waitForTimeout(800)
      await p.getByRole('dialog').getByText('EXT', { exact: true }).first().click()
      await p.getByText('FlareSolverr is answering').waitFor({ timeout: 15_000 }).catch(() => c.log('no FlareSolverr line'))
      await p.waitForTimeout(600)
    }
    if (name === 'naming') {
      await p.getByRole('heading', { name: 'Naming', exact: true }).first().evaluate((el) => window.scrollTo(0, el.getBoundingClientRect().top + scrollY - 88))
      await p.waitForTimeout(500)
    }
    await p.mouse.move(-10, -10)
    fs.writeFileSync(path.join(work, 'slides', `${name}.jpg`), await p.screenshot({ type: 'jpeg', quality: 94 }))
    c.log('slide', name)
    if (name === 'indexers') await p.keyboard.press('Escape')
  }
  await browser.close()
})().catch((e) => { console.error(e); process.exit(1) })
