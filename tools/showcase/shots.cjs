// Takes the README's showcase pictures from a seeded instance (seed.cjs):
// stills at 1440 px and 390 px. The short animated WebP clips (clip-*) are
// made only when named in --only, and go to --clips (default the git-ignored
// .dev/showcase-clips), never into the README's folder: the README shows
// stills only (owner, 28 Nov 2026).
//
//   node tools/showcase/shots.cjs --base http://127.0.0.1:6464 --out docs/brand/readme/showcase [--only home,discover]
//   node tools/showcase/shots.cjs --only clip-home,clip-decision [--clips <folder>]
//
// Needs web/node_modules (npm ci in web/) and Microsoft Edge.
'use strict'
const fs = require('fs')
const path = require('path')
const repo = path.resolve(__dirname, '../..')
const { chromium } = require(path.join(repo, 'web/node_modules/playwright'))
const { still, animation } = require('./webp.cjs')

const args = process.argv.slice(2)
const opt = (n, d) => (args.includes('--' + n) ? args[args.indexOf('--' + n) + 1] : d)
const base = opt('base', 'http://127.0.0.1:6464')
const out = path.resolve(opt('out', path.join(repo, 'docs/brand/readme/showcase')))
const only = (opt('only', '') || '').split(',').filter(Boolean)
const clips = path.resolve(opt('clips', path.join(repo, '.dev/showcase-clips')))
const titles = JSON.parse(fs.readFileSync(path.join(__dirname, 'titles.json'), 'utf8'))
const log = (...a) => console.log(new Date().toISOString().slice(11, 19), ...a)
fs.mkdirSync(out, { recursive: true })

// Waits until the images on screen have arrived (lazy ones off screen don't load).
async function settle(page, ms = 600) {
  await page.waitForLoadState('networkidle').catch(() => {})
  await page.waitForFunction(() =>
    Array.from(document.images).every((i) => {
      const r = i.getBoundingClientRect()
      const away = r.width === 0 || r.bottom <= 0 || r.top >= innerHeight || r.right <= 0 || r.left >= innerWidth
      return (i.complete && i.naturalWidth > 0) || away
    }), null, { timeout: 30_000 }).catch(() => log('some images never arrived'))
  await page.waitForTimeout(ms)
}

// Records what `act` does as screencast frames (JPEG, with timestamps).
// Screenshots back to back while `act` runs, at the page's device scale (2),
// so the clips are sharp on a high-density screen. (A CDP screencast would be
// smoother, but Edge sends its frames at device scale 1.) About 6 to 8 a second.
async function record(page, act, { quality = 92 } = {}) {
  const frames = []
  let going = true
  const loop = (async () => {
    while (going) {
      const t = Date.now() / 1000
      const buf = await page.screenshot({ type: 'jpeg', quality, animations: 'allow', caret: 'initial' }).catch(() => null)
      if (buf) frames.push({ b64: buf.toString('base64'), t })
    }
  })()
  // A still first frame, even if nothing moves at the start.
  await page.waitForTimeout(400)
  await act()
  await page.waitForTimeout(400)
  going = false
  await loop
  return frames
}

// A slow, visible pointer, so a clip shows where the click lands.
async function glide(page, locator, steps = 18) {
  const box = await locator.boundingBox()
  if (!box) throw new Error('nothing to point at')
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps })
}
const pointer = `(() => { const d = document.createElement('div'); d.id = 'showcase-pointer';
  d.style.cssText = 'position:fixed;z-index:2147483647;width:26px;height:26px;margin:-13px 0 0 -13px;border-radius:50%;' +
    'background:rgba(236,231,218,.35);border:2px solid rgba(236,231,218,.9);pointer-events:none;left:-40px;top:-40px;transition:transform .12s';
  document.documentElement.appendChild(d);
  addEventListener('mousemove', (e) => { d.style.left = e.clientX + 'px'; d.style.top = e.clientY + 'px' }, true);
  addEventListener('mousedown', () => d.style.transform = 'scale(.7)', true);
  addEventListener('mouseup', () => d.style.transform = '', true); })()`

async function main() {
  const browser = await chromium.launch({ channel: 'msedge' })
  const encoder = await browser.newPage()
  // Device scale 2 for everything: GitHub shows the README about 880 px wide,
  // and most screens it's read on are high-density.
  const newPage = async (width, height, motion = 'reduce', dpr = 2) => {
    const ctx = await browser.newContext({ baseURL: base, viewport: { width, height }, deviceScaleFactor: dpr, reducedMotion: motion })
    // Nothing outside this machine: only the app and its own images.
    await ctx.route(/^https?:\/\/(?!127\.0\.0\.1)/, (r) => r.abort('blockedbyclient'))
    const page = await ctx.newPage()
    await page.goto('/login')
    await page.getByLabel('Username').fill(titles.owner.username)
    await page.getByLabel('Password').fill('showcase-owner-password')
    await page.getByRole('button', { name: 'Sign in', exact: true }).click()
    await page.waitForURL((u) => !u.pathname.startsWith('/login'))
    await page.addInitScript(pointer)
    return page
  }
  const save = async (name, buf) => {
    fs.writeFileSync(path.join(out, name), buf)
    log(`${name} ${Math.round(buf.length / 1024)} KB`)
  }
  const shot = async (page, file, opts) => save(file, await still(encoder, (await page.screenshot(opts)).toString('base64')))
  const clip = async (file, frames, opts) => {
    fs.mkdirSync(clips, { recursive: true })
    const buf = await animation(encoder, frames, opts)
    fs.writeFileSync(path.join(clips, file), buf)
    log(`${file} ${Math.round(buf.length / 1024)} KB (in ${clips})`)
  }
  // Clips only when asked for by name; every still otherwise.
  const want = (n) => (only.length ? only.includes(n) : !n.startsWith('clip-'))
  // Phone screens side by side on the page's own background, as one still.
  const encoderStrip = async (file, shots) => {
    const strip = await browser.newPage({ viewport: { width: 1290, height: 924 }, deviceScaleFactor: 2 })
    await strip.setContent(
      '<body style="margin:0;background:#070B0A;display:flex;gap:40px;padding:40px;box-sizing:border-box">' +
        shots.map((b) => `<img src="data:image/png;base64,${b}" width="390" height="844" style="border-radius:28px;outline:1px solid #2a3330">`).join('') +
        '</body>',
    )
    await strip.waitForFunction(() => Array.from(document.images).every((i) => i.complete))
    await save(file, await still(encoder, (await strip.screenshot()).toString('base64')))
    await strip.close()
  }
  const jobs = require('./scenes.cjs')({ titles, settle, record, glide, shot, clip, newPage, log, encoderStrip })
  for (const [name, run] of Object.entries(jobs)) {
    if (!want(name)) continue
    log(`— ${name}`)
    try {
      await run()
    } catch (err) {
      log(`${name} failed: ${err.message}`)
      process.exitCode = 1
    }
  }
  await browser.close()
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
