// Composes a release's before-and-after pictures for its release notes
// (docs/brand/release/<version>/*.webp) from the picture runs' PNGs, as WebP,
// in the browser (no image library). Written for v0.4.0; the release's
// pictures are described by a settings file such as tools/release-pictures/0.4.0.json.
//
//   node tools/compose-release-pictures.cjs <settings.json> <notes folder> [<repo root>]
//
// <notes folder> holds the picture runs' folders named in the settings
// (for example v033-shots\after and v040-shots\after). Needs the web folder's
// dependencies (Playwright) and drives Microsoft Edge (channel msedge).
// PICTURES_OUT overrides the settings' output folder (for a trial run).
const fs = require('fs')
const path = require('path')

const [settingsFile, notes, rootArg] = process.argv.slice(2)
if (!settingsFile || !notes) {
  console.error('Usage: node tools/compose-release-pictures.cjs <settings.json> <notes folder> [<repo root>]')
  process.exit(2)
}
const root = path.resolve(rootArg || path.join(__dirname, '..'))
const settings = JSON.parse(fs.readFileSync(settingsFile, 'utf8'))
const { chromium } = require(require.resolve('@playwright/test', { paths: [path.join(root, 'web')] }))

// settings: { out, pageColourFrom, beforeDir, afterDir, pictures: [{ name, groups: [{ label, panels: [{ before | after, cropH, w }] }] }] }
const outDir = path.resolve(root, process.env.PICTURES_OUT || settings.out)
const srcOf = (p) => (p.before ? path.join(notes, settings.beforeDir, p.before) : path.join(notes, settings.afterDir, p.after))

const pad = 40
const top = 86 // under the labels

const size = (file) => {
  const b = fs.readFileSync(file)
  return { w: b.readUInt32BE(16), h: b.readUInt32BE(20) }
}

;(async () => {
  fs.mkdirSync(outDir, { recursive: true })
  const browser = await chromium.launch({ channel: 'msedge' })
  const page = await browser.newPage({ viewport: { width: 2400, height: 1400 } })
  // The page colour of the previous release's pictures, so the notes match.
  const old = fs.readFileSync(path.join(root, settings.pageColourFrom)).toString('base64')
  await page.setContent('<body style="margin:0"></body>')
  const bg = await page.evaluate(async (b64) => {
    const img = new Image()
    img.src = `data:image/webp;base64,${b64}`
    await img.decode()
    const c = document.createElement('canvas')
    c.width = img.naturalWidth
    c.height = img.naturalHeight
    const g = c.getContext('2d')
    g.drawImage(img, 0, 0)
    const [r, gg, b] = g.getImageData(8, 8, 1, 1).data
    return `rgb(${r}, ${gg}, ${b})`
  }, old)
  console.log('page colour', bg)

  for (const pic of settings.pictures) {
    let x = pad
    let maxH = 0
    let html = ''
    for (const [gi, grp] of pic.groups.entries()) {
      if (gi > 0) x += pad
      html += `<div style="position:absolute;left:${x}px;top:30px;font:700 26px 'Segoe UI',system-ui,sans-serif;color:#ece7da">${grp.label}</div>`
      for (const [pi, p] of grp.panels.entries()) {
        if (pi > 0) x += 24
        const src = srcOf(p)
        const s = size(src)
        const scale = p.w / s.w
        const h = Math.round(Math.min(p.cropH, s.h) * scale)
        maxH = Math.max(maxH, h)
        const b64 = fs.readFileSync(src).toString('base64')
        html +=
          `<div style="position:absolute;left:${x}px;top:${top}px;width:${p.w}px;height:${h}px;overflow:hidden;` +
          `border-radius:12px;border:1px solid rgba(236,231,218,.16)">` +
          `<img src="data:image/png;base64,${b64}" style="display:block;width:${p.w}px;height:auto"></div>`
        x += p.w
      }
    }
    const W = x + pad
    const H = top + maxH + pad
    await page.setViewportSize({ width: W, height: H })
    await page.setContent(`<body style="margin:0;background:${bg};position:relative;width:${W}px;height:${H}px">${html}</body>`)
    await page.evaluate(() => Promise.all(Array.from(document.images).map((i) => i.decode())))
    const png = await page.screenshot({ clip: { x: 0, y: 0, width: W, height: H } })
    const data = await page.evaluate(
      async ({ b64, q }) => {
        const img = new Image()
        img.src = `data:image/png;base64,${b64}`
        await img.decode()
        const c = document.createElement('canvas')
        c.width = img.naturalWidth
        c.height = img.naturalHeight
        c.getContext('2d').drawImage(img, 0, 0)
        return c.toDataURL('image/webp', q)
      },
      { b64: png.toString('base64'), q: settings.quality ?? 0.8 },
    )
    const file = path.join(outDir, `${pic.name}.webp`)
    fs.writeFileSync(file, Buffer.from(data.split(',')[1], 'base64'))
    console.log(pic.name, `${W}x${H}`, Math.round(fs.statSync(file).size / 1024) + ' KB')
  }
  await browser.close()
})().catch((e) => {
  console.error(e)
  process.exit(1)
})
