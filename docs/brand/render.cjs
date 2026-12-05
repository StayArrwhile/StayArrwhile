// Renders the StayArrwhile brand PNGs from the SVG masters, in Edge.
//   node docs/brand/render.cjs                       (all of them)
//   node docs/brand/render.cjs stayarrwhile-icon-32.png   (only those named)
// Needs web/node_modules (npm ci in web/) and Microsoft Edge. The SVG masters come from
// masters.cjs; their letters are outlines, so no font is needed except for the social
// card's one line of Instrument Sans.
const path = require('path')
const fs = require('fs')
const repo = path.resolve(__dirname, '../..')
const { chromium } = require(path.join(repo, 'web/node_modules/playwright'))
const brand = __dirname
const svg = (f) => 'data:image/svg+xml;base64,' + fs.readFileSync(path.join(brand, f)).toString('base64')
const sizeOf = (f) => {
  const m = fs.readFileSync(path.join(brand, f), 'utf8').match(/viewBox="0 0 ([\d.]+) ([\d.]+)"/)
  return { w: +m[1], h: +m[2] }
}
const sans =
  'data:font/woff2;base64,' +
  fs
    .readFileSync(path.join(repo, 'web/node_modules/@fontsource-variable/instrument-sans/files/instrument-sans-latin-wght-normal.woff2'))
    .toString('base64')
const fontCss = `@font-face{font-family:'Instrument Sans';src:url('${sans}') format('woff2');font-weight:400 700}`

// An SVG master drawn at a given width, its height following the viewBox.
const image = (out, file, width) => {
  const { w, h } = sizeOf(file)
  const height = Math.round((width * h) / w)
  return { out, w: width, h: height, transparent: true, html: `<img src="${svg(file)}" style="width:${width}px;height:${height}px;display:block">` }
}

const jobs = [
  // the sofa mark alone, both backgrounds
  image('stayarrwhile-mark.png', 'stayarrwhile-mark.svg', 1040),
  image('stayarrwhile-mark-light.png', 'stayarrwhile-mark-light.svg', 1040),
  // the lockups, at twice their master size (the README shows the stacked ones)
  ...['stacked', 'stacked-tagline', 'side', 'side-tagline'].flatMap((k) =>
    ['', '-light'].map((t) => {
      const f = `stayarrwhile-lockup-${k}${t}.svg`
      return image(f.replace('.svg', '.png'), f, Math.round(sizeOf(f).w * 2))
    }),
  ),
  // GitHub's social preview, 1280 x 640 on ink
  {
    out: 'stayarrwhile-social.png',
    w: 1280,
    h: 640,
    transparent: false,
    html:
      `<div style="width:1280px;height:640px;background:#0b100f;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:34px">` +
      `<img src="${svg('stayarrwhile-lockup-stacked-tagline.svg')}" style="width:640px;display:block">` +
      `<div style="font-family:'Instrument Sans';font-weight:500;font-size:25px;color:#b8b2a4;letter-spacing:.01em">One self-hosted app for films, series, music, subtitles and requests.</div></div>`,
  },
  // the app icon: the full drawing at 128 px and up, the hand-cut ones below
  ...[512, 192, 180].map((n) => image(`stayarrwhile-icon-${n}.png`, 'stayarrwhile-icon.svg', n)),
  image('stayarrwhile-icon-64.png', 'stayarrwhile-icon-64.svg', 64),
  image('stayarrwhile-icon-32.png', 'stayarrwhile-icon-32.svg', 32),
  image('stayarrwhile-icon-16.png', 'stayarrwhile-icon-16.svg', 16),
  // the maskable PWA icon: full bleed, the drawing inside the 80 % safe zone
  { ...image('stayarrwhile-icon-maskable-512.png', 'stayarrwhile-icon-maskable.svg', 512), transparent: false },
]

;(async () => {
  const browser = await chromium.launch({ channel: 'msedge' })
  const only = process.argv.slice(2)
  for (const j of jobs.filter((j) => only.length === 0 || only.includes(j.out))) {
    const page = await browser.newPage({ viewport: { width: j.w, height: j.h }, deviceScaleFactor: 1 })
    await page.setContent(`<html><head><style>${fontCss}html,body{margin:0;background:transparent}</style></head><body>${j.html}</body></html>`)
    await page.evaluate(() => document.fonts.ready)
    await page.waitForTimeout(100)
    await page.screenshot({ path: path.join(brand, j.out), omitBackground: j.transparent, clip: { x: 0, y: 0, width: j.w, height: j.h } })
    await page.close()
    console.log('wrote', j.out)
  }
  await browser.close()
})().catch((e) => {
  console.error(e)
  process.exit(1)
})
