// Capture and encode for the organisation profile (field notes item 87):
// smooth clips and a crossfade slideshow, all framed the same way (rounded
// corners, a subtle border, transparent outside). Packing follows
// tools/showcase/webp.cjs (VP8X + ANIM + ANMF, only the changed areas).
// Signs in to the showcase instance showcase.ps1 starts (SHOWCASE_BASE,
// default http://127.0.0.1:6464) as its owner.
'use strict'
const fs = require('fs')
const path = require('path')
const repo = path.resolve(__dirname, '../../..')
const { chromium } = require(path.join(repo, 'web/node_modules/playwright'))
const titles = require('../titles.json')
const base = process.env.SHOWCASE_BASE || 'http://127.0.0.1:6464'
const log = (...a) => console.log(new Date().toISOString().slice(11, 19), ...a)
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

const pointerScript = (touch) => `(() => { const d = document.createElement('div'); d.id = 'showcase-pointer';
  d.style.cssText = 'position:fixed;z-index:2147483647;width:${touch ? 34 : 24}px;height:${touch ? 34 : 24}px;margin:-${touch ? 17 : 12}px 0 0 -${touch ? 17 : 12}px;border-radius:50%;' +
    'background:rgba(236,231,218,.28);border:2px solid rgba(236,231,218,.85);pointer-events:none;left:-60px;top:-60px;transition:transform .15s ease, opacity .2s';
  document.documentElement.appendChild(d);
  addEventListener('mousemove', (e) => { d.style.left = e.clientX + 'px'; d.style.top = e.clientY + 'px' }, true);
  addEventListener('mousedown', () => d.style.transform = 'scale(.7)', true);
  addEventListener('mouseup', () => d.style.transform = '', true); })()`

async function open(browser, { w, h, dpr = 2, touch = false, motion = 'no-preference' }) {
  const ctx = await browser.newContext({ baseURL: base, viewport: { width: w, height: h }, deviceScaleFactor: dpr, reducedMotion: motion, hasTouch: touch, isMobile: touch })
  await ctx.route(/^https?:\/\/(?!127\.0\.0\.1)/, (r) => r.abort('blockedbyclient'))
  const page = await ctx.newPage()
  await page.goto('/login')
  await page.getByLabel('Username').fill(titles.owner.username)
  await page.getByLabel('Password').fill('showcase-owner-password')
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await page.waitForURL((u) => !u.pathname.startsWith('/login'))
  await page.addInitScript(pointerScript(touch))
  return page
}

async function settle(page, ms = 600) {
  await page.waitForLoadState('networkidle').catch(() => {})
  await page.waitForFunction(() => Array.from(document.images).every((i) => {
    const r = i.getBoundingClientRect()
    return (i.complete && i.naturalWidth > 0) || r.bottom <= 0 || r.top >= innerHeight || r.width === 0
  }), null, { timeout: 30_000 }).catch(() => log('some images never arrived'))
  await page.waitForTimeout(ms)
}

/** Screencast frames (CDP) while act() runs: [{ b64, t }]. */
async function screencast(page, act, { quality = 92 } = {}) {
  const cdp = await page.context().newCDPSession(page)
  const vp = page.viewportSize()
  const dpr = await page.evaluate(() => devicePixelRatio)
  const frames = []
  cdp.on('Page.screencastFrame', async (f) => {
    frames.push({ b64: f.data, t: f.metadata.timestamp, w: f.metadata.deviceWidth })
    await cdp.send('Page.screencastFrameAck', { sessionId: f.sessionId }).catch(() => {})
  })
  await cdp.send('Page.startScreencast', { format: 'jpeg', quality, maxWidth: vp.width * dpr, maxHeight: vp.height * dpr, everyNthFrame: 1 })
  await page.waitForTimeout(500)
  await act()
  await page.waitForTimeout(500)
  await cdp.send('Page.stopScreencast')
  await cdp.detach()
  return frames
}

/** Back-to-back screenshots at the page's device scale while act() runs. */
async function shots(page, act, { quality = 92 } = {}) {
  const frames = []
  let going = true
  const loop = (async () => {
    while (going) {
      const t = Date.now() / 1000
      const buf = await page.screenshot({ type: 'jpeg', quality, animations: 'allow', caret: 'initial' }).catch(() => null)
      if (buf) frames.push({ b64: buf.toString('base64'), t })
    }
  })()
  await page.waitForTimeout(400)
  await act()
  await page.waitForTimeout(400)
  going = false
  await loop
  return frames
}

// Eased pointer moves and scrolls, so motion starts and stops softly.
const ease = (t) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2)
async function glide(page, target, ms = 700) {
  const box = typeof target.boundingBox === 'function' ? await target.boundingBox() : target
  if (!box) throw new Error('nothing to point at')
  const to = { x: box.x + (box.width ?? 0) / 2, y: box.y + (box.height ?? 0) / 2 }
  const from = page.__pt ?? { x: to.x - 200, y: to.y + 120 }
  const n = Math.max(8, Math.round(ms / 16))
  for (let i = 1; i <= n; i++) {
    const e = ease(i / n)
    await page.mouse.move(from.x + (to.x - from.x) * e, from.y + (to.y - from.y) * e)
    await page.waitForTimeout(ms / n)
  }
  page.__pt = to
}
async function scrollBy(page, dy, ms = 900) {
  // Timed from here, not by the page's frames: screenshots slow its rAF down.
  const y0 = await page.evaluate(() => scrollY)
  const n = Math.max(10, Math.round(ms / 33))
  const t0 = Date.now()
  for (let i = 1; i <= n; i++) {
    const y = Math.round(y0 + dy * ease(i / n))
    await page.evaluate((y) => window.scrollTo({ top: y, behavior: 'instant' }), y)
    const wait = t0 + (ms * i) / n - Date.now()
    if (wait > 0) await page.waitForTimeout(wait)
  }
}
const join = (takes, gap = 0.04) => {
  const all = [...takes[0]]
  for (const t of takes.slice(1)) {
    const shift = all[all.length - 1].t + gap - t[0].t
    all.push(...t.map((f) => ({ ...f, t: f.t + shift })))
  }
  return all
}

// ─── Encoding ─────────────────────────────────────────────────────────────────
// Each output frame: the crop, scaled to `width`, inside a rounded frame with a
// thin border; optional caption strip. Pieces after the first hold only what changed.
async function encodeFrames(encoder, items, { width, radius = 18, quality = 0.82, crop = null, border = 'rgba(236,231,218,0.16)', hold = 1500 }) {
  // items: [{ b64, type?, ms, caption?, mix?: {b64b, a} }]
  const encoded = []
  await encoder.evaluate(() => { window.__prev = null })
  for (let i = 0; i < items.length; i += 6) {
    const batch = items.slice(i, i + 6).map((it) => (it.file ? { ...it, b64: fs.readFileSync(it.file).toString('base64'), file: undefined } : it))
    const out = await encoder.evaluate(async ({ batch, width, radius, quality, crop, border }) => {
      const load = async (b64) => { const im = new Image(); im.src = `data:image/jpeg;base64,${b64}`; await im.decode(); return im }
      const res = []
      for (const it of batch) {
        const img = await load(it.b64)
        const cr = crop ?? { x: 0, y: 0, w: img.naturalWidth, h: img.naturalHeight }
        const W = width, H = Math.round((cr.h * width) / cr.w)
        const cur = document.createElement('canvas'); cur.width = W; cur.height = H
        const g = cur.getContext('2d', { willReadFrequently: true })
        g.imageSmoothingQuality = 'high'
        g.drawImage(img, cr.x, cr.y, cr.w, cr.h, 0, 0, W, H)
        if (it.mix) {
          const b = await load(it.mix.b64)
          g.globalAlpha = it.mix.a
          g.drawImage(b, cr.x, cr.y, cr.w, cr.h, 0, 0, W, H)
          g.globalAlpha = 1
        }
        if (it.caption) {
          const [name, words] = it.caption
          const fs = Math.round(W / 62)
          g.font = `600 ${fs}px 'Instrument Sans'`
          const nw = g.measureText(name).width
          g.font = `400 ${fs}px 'Instrument Sans'`
          const ww = g.measureText(words).width
          const padX = fs * 0.9, padY = fs * 0.62, gap = fs * 0.6
          const bw = padX * 2 + nw + gap + ww, bh = fs + padY * 2
          const bx = fs * 1.2, by = H - bh - fs * 1.2
          g.fillStyle = 'rgba(11,16,15,0.88)'
          g.beginPath(); g.roundRect(bx, by, bw, bh, bh / 2); g.fill()
          g.strokeStyle = 'rgba(232,176,75,0.55)'; g.lineWidth = Math.max(1, fs / 14); g.stroke()
          g.textBaseline = 'middle'
          g.fillStyle = '#e8b04b'; g.font = `600 ${fs}px 'Instrument Sans'`; g.fillText(name, bx + padX, by + bh / 2 + 1)
          g.fillStyle = '#ece7da'; g.font = `400 ${fs}px 'Instrument Sans'`; g.fillText(words, bx + padX + nw + gap, by + bh / 2 + 1)
        }
        // The frame's border.
        g.strokeStyle = border; g.lineWidth = 2
        g.beginPath(); g.roundRect(1, 1, W - 2, H - 2, radius - 1); g.stroke()
        const px = g.getImageData(0, 0, W, H).data
        let box = { x: 0, y: 0, w: W, h: H }
        if (window.__prev) {
          const p = window.__prev
          let x0 = W, y0 = H, x1 = -1, y1 = -1
          for (let y = 0; y < H; y++) for (let x = 0; x < W; x++) {
            const k = (y * W + x) * 4
            if (Math.abs(px[k] - p[k]) + Math.abs(px[k + 1] - p[k + 1]) + Math.abs(px[k + 2] - p[k + 2]) > 24) {
              if (x < x0) x0 = x; if (x > x1) x1 = x; if (y < y0) y0 = y; if (y > y1) y1 = y
            }
          }
          if (x1 < 0) { res.push(null); continue }
          x0 = Math.max(0, (x0 - 4) & ~1); y0 = Math.max(0, (y0 - 4) & ~1)
          x1 = Math.min(W - 1, x1 + 4); y1 = Math.min(H - 1, y1 + 4)
          box = { x: x0, y: y0, w: x1 - x0 + 1, h: y1 - y0 + 1 }
        }
        window.__prev = px
        const c = document.createElement('canvas'); c.width = box.w; c.height = box.h
        const cg = c.getContext('2d')
        cg.beginPath(); cg.roundRect(-box.x, -box.y, W, H, radius); cg.clip()
        cg.drawImage(cur, box.x, box.y, box.w, box.h, 0, 0, box.w, box.h)
        res.push({ ...box, W, H, data: c.toDataURL('image/webp', quality).split(',')[1] })
      }
      return res
    }, { batch, width, radius, quality, crop, border })
    encoded.push(...out)
  }
  const pieces = []
  items.forEach((it, i) => {
    const ms = i === items.length - 1 ? Math.max(it.ms, hold) : it.ms
    if (encoded[i] === null) { if (pieces.length) pieces[pieces.length - 1].ms += ms; return }
    pieces.push({ ...encoded[i], ms })
  })
  return pack(pieces)
}

/** Clip frames → items at a steady fps (each slot keeps its latest frame). speed > 1 plays faster. */
function resample(frames, fps, speed = 1) {
  const t0 = frames[0].t
  const slots = new Map()
  for (const f of frames) slots.set(Math.floor(((f.t - t0) / speed) * fps), f)
  const keys = [...slots.keys()].sort((a, b) => a - b)
  return keys.map((k, i) => ({ b64: slots.get(k).b64, file: slots.get(k).file, ms: Math.round(((keys[i + 1] ?? k + 1) - k) * (1000 / fps)) }))
}

function chunk(fourcc, payload) {
  const head = Buffer.alloc(8); head.write(fourcc, 0, 'ascii'); head.writeUInt32LE(payload.length, 4)
  return Buffer.concat([head, payload, payload.length % 2 ? Buffer.alloc(1) : Buffer.alloc(0)])
}
const u24 = (v) => { const b = Buffer.alloc(3); b.writeUIntLE(v, 0, 3); return b }
function imageChunks(webp) {
  const out = []; let alpha = false
  for (let at = 12; at + 8 <= webp.length;) {
    const id = webp.toString('ascii', at, at + 4), len = webp.readUInt32LE(at + 4), end = at + 8 + len + (len % 2)
    if (id === 'ALPH' || id === 'VP8 ' || id === 'VP8L') out.push(webp.subarray(at, end))
    if (id === 'ALPH' || id === 'VP8L') alpha = true
    at = end
  }
  return { data: Buffer.concat(out), alpha }
}
function pack(pieces) {
  const W = pieces[0].W, H = pieces[0].H
  let alpha = false
  const frames = pieces.map((p) => {
    const { data, alpha: a } = imageChunks(Buffer.from(p.data, 'base64'))
    alpha ||= a
    const head = Buffer.concat([u24(p.x / 2), u24(p.y / 2), u24(p.w - 1), u24(p.h - 1), u24(Math.min(p.ms, 0xffffff)), Buffer.from([0])])
    return chunk('ANMF', Buffer.concat([head, data]))
  })
  const vp8x = Buffer.concat([Buffer.from([0x02 | (alpha ? 0x10 : 0), 0, 0, 0]), u24(W - 1), u24(H - 1)])
  const body = Buffer.concat([Buffer.from('WEBP', 'ascii'), chunk('VP8X', vp8x), chunk('ANIM', Buffer.from([0, 0, 0, 0, 0, 0])), ...frames])
  const riff = Buffer.alloc(8); riff.write('RIFF', 0, 'ascii'); riff.writeUInt32LE(body.length, 4)
  return Buffer.concat([riff, body])
}

async function encoderPage(browser) {
  const p = await browser.newPage()
  const font = fs.readFileSync(path.join(repo, 'web/node_modules/@fontsource-variable/instrument-sans/files/instrument-sans-latin-wght-normal.woff2')).toString('base64')
  await p.evaluate(async (b64) => {
    const bin = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))
    const ff = new FontFace('Instrument Sans', bin, { weight: '400 700' })
    await ff.load(); document.fonts.add(ff)
  }, font)
  return p
}

module.exports = { repo, chromium, open, settle, screencast, shots, glide, scrollBy, join, resample, encodeFrames, encoderPage, log, sleep, titles }
