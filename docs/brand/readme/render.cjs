// Renders the README's hero from hero.html beside this file, in Edge: hero.png
// (the stacked lockup on ink) and hero-light.png (on cream, for GitHub's light
// theme). Run from anywhere:
//   node docs/brand/readme/render.cjs              (both)
//   node docs/brand/readme/render.cjs hero-light   (only that one)
// Needs web/node_modules (npm ci in web/) and Microsoft Edge. The HTML file and
// the lockup SVGs in docs/brand are the source; never edit the PNGs by hand.
// The README's other pictures are the screenshots in showcase/ (tools\media.ps1
// -Showcase); its feature tiles, gauges and voyage were retired for plain text
// (owner, 28 Nov 2026).
const path = require('path')
const fs = require('fs')
const here = __dirname
const repo = path.resolve(here, '../../..')
const { chromium } = require(path.join(repo, 'web/node_modules/playwright'))

const svg = (f) => 'data:image/svg+xml;base64,' + fs.readFileSync(path.join(repo, 'docs/brand', f)).toString('base64')
const lockup = { dark: svg('stayarrwhile-lockup-stacked-tagline.svg'), light: svg('stayarrwhile-lockup-stacked-tagline-light.svg') }

// name: [css width, css height, theme]; rendered at 2x for high-density screens.
const jobs = {
  hero: [1280, 520, 'dark'],
  'hero-light': [1280, 520, 'light'],
}

;(async () => {
  const only = process.argv.slice(2)
  const browser = await chromium.launch({ channel: 'msedge' })
  for (const [name, [w, h, theme]] of Object.entries(jobs)) {
    if (only.length && !only.includes(name)) continue
    const html = fs.readFileSync(path.join(here, 'hero.html'), 'utf8').replaceAll('{{LOCKUP}}', lockup[theme]).replaceAll('{{THEME}}', theme)
    const page = await browser.newPage({ viewport: { width: w, height: h }, deviceScaleFactor: 2 })
    await page.setContent(html)
    await page.waitForTimeout(200)
    await page.screenshot({ path: path.join(here, `${name}.png`), omitBackground: true, clip: { x: 0, y: 0, width: w, height: h } })
    await page.close()
    console.log('wrote', `${name}.png`)
  }
  await browser.close()
})().catch((e) => {
  console.error(e)
  process.exit(1)
})
