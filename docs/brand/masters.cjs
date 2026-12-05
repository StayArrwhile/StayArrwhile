// Builds the StayArrwhile brand masters (F28) as clean SVG files, with every letter
// converted to outlines, so they render the same everywhere without the font.
//
//   node docs/brand/masters.cjs          (needs web/node_modules: npm ci in web/)
//
// The drawing lives here, as numbers that were tuned by eye: the sofa on its wave,
// the anchor-i, the spacing of the wordmark and the lockups. The letters come from
// Fraunces (OFL, web/node_modules/@fontsource-variable/fraunces), read with fontkit.
// After a change, run this, then `node docs/brand/render.cjs` for the PNGs. Never edit
// the SVG outputs by hand: change the numbers here.
const path = require('path')
const fs = require('fs')
const repo = path.resolve(__dirname, '../..')
const webRequire = require('module').createRequire(path.join(repo, 'web/package.json'))
const fontkit = webRequire('fontkit')
const out = __dirname

// ─── Palette ─────────────────────────────────────────────────────────────────
const DARK = { bg: '#0b100f', line: '#ece7da', brass: '#e8b04b', sea: '#6fd6c8', muted: '#b8b2a4' }
const LIGHT = { bg: '#f3eee2', line: '#1d2522', brass: '#8f6114', sea: '#1f8f82', muted: '#5f5a4e' }

// ─── Numbers ─────────────────────────────────────────────────────────────────
const r2 = (n) => {
  const v = Math.round(n * 100) / 100
  return Object.is(v, -0) ? '0' : String(v)
}

// A font path's commands, scaled by s, flipped (font y is up), moved to (x, y).
function pathData(commands, s, x, y) {
  const P = (px, py) => `${r2(x + px * s)} ${r2(y - py * s)}`
  return commands
    .map((c) => {
      const a = c.args
      switch (c.command) {
        case 'moveTo':
          return 'M' + P(a[0], a[1])
        case 'lineTo':
          return 'L' + P(a[0], a[1])
        case 'quadraticCurveTo':
          return 'Q' + P(a[0], a[1]) + ' ' + P(a[2], a[3])
        case 'bezierCurveTo':
          return 'C' + P(a[0], a[1]) + ' ' + P(a[2], a[3]) + ' ' + P(a[4], a[5])
        case 'closePath':
          return 'Z'
        default:
          throw new Error('unknown path command ' + c.command)
      }
    })
    .join('')
}

// ─── Fraunces ────────────────────────────────────────────────────────────────
const files = path.join(repo, 'web/node_modules/@fontsource-variable/fraunces/files')
const roman = fontkit.openSync(path.join(files, 'fraunces-latin-full-normal.woff2'))
const italic = fontkit.openSync(path.join(files, 'fraunces-latin-full-italic.woff2'))
const UPM = roman.unitsPerEm // 2000
// opsz 48: the size the owner approved the sketches at (44 px), and sturdy in the header.
const WORD = roman.getVariation({ opsz: 48, wght: 400, SOFT: 0, WONK: 0 })
const ARR = italic.getVariation({ opsz: 48, wght: 500, SOFT: 0, WONK: 0 })
const TAG = italic.getVariation({ opsz: 24, wght: 400, SOFT: 0, WONK: 0 })

/** Lays out text in font units; returns { cmds: [{commands, x}], width }. */
function shape(font, text, tracking = 0) {
  const run = font.layout(text)
  let x = 0
  const glyphs = []
  run.glyphs.forEach((g, i) => {
    const p = run.positions[i]
    glyphs.push({ commands: g.path.commands, bbox: g.bbox, x: x + p.xOffset, y: p.yOffset })
    x += p.xAdvance + tracking
  })
  return { glyphs, width: x - tracking }
}

// ─── The anchor-i, in Fraunces units (UPM 2000, baseline 0, y up) ────────────
// Measured from Fraunces 400 at opsz 48: the i's stem is 204 wide (198–402), its
// dot is centred at 282,1245 with a radius of about 130, the x-height is 939 at the
// flag and the foot serif spans 81–518. The anchor keeps those: the ring sits where
// the dot sits, a thin neck stands in for the gap, the stock is the serif at
// x-height, the shank is the stem, and the arms are the foot.
const A = {
  adv: 610, // advance width
  cx: 305, // centre line
  stem: 196, // shank width (the i's stem is 204; the anchor's shank tapers a hair)
  neck: 92, // the shank above the stock, so the ring reads as the dot
  ringY: 1236,
  ringR: 150, // outer radius
  ringIn: 62, // inner radius
  stockTop: 958,
  stockH: 92,
  stockHalf: 236,
  armHalf: 262, // the arms' tips, from the centre
  tipY: 380,
  crown: -14, // the bottom of the arms' curve (a round letter's overshoot)
  crownT: 118, // the arms' thickness at the crown
}
// the flukes: how far each tip's barb reaches out and down, and the arm's tip width
const F = { out: 40, drop: 66, inset: 30 }

function circle(cx, cy, r, ccw) {
  // two arcs; ccw flips the winding so an inner circle cuts a hole
  const s = ccw ? 0 : 1
  return `M${r2(cx - r)} ${r2(cy)}A${r2(r)} ${r2(r)} 0 1 ${s} ${r2(cx + r)} ${r2(cy)}A${r2(r)} ${r2(r)} 0 1 ${s} ${r2(cx - r)} ${r2(cy)}Z`
}

/** The anchor-i as SVG path data (y down), scaled by s, its origin at (x, y). */
function anchorI(s, x, y) {
  const X = (u) => x + u * s
  const Y = (v) => y - v * s
  const P = (u, v) => `${r2(X(u))} ${r2(Y(v))}`
  const { cx, stem, neck, ringY, ringR, ringIn, stockTop, stockH, stockHalf, armHalf, tipY, crown, crownT } = A
  const parts = []
  // ring (the dot): an outer circle, and an inner one wound the other way
  parts.push(circle(X(cx), Y(ringY), ringR * s, false) + circle(X(cx), Y(ringY), ringIn * s, true))
  // neck: from the stock up into the ring's band
  const neckTop = ringY - (ringR + ringIn) / 2
  parts.push(`M${P(cx - neck / 2, stockTop - 10)}L${P(cx - neck / 2, neckTop)}L${P(cx + neck / 2, neckTop)}L${P(cx + neck / 2, stockTop - 10)}Z`)
  // stock: the serif at x-height, with soft round ends
  const sb = stockTop - stockH
  const rr = stockH / 2
  parts.push(
    `M${P(cx - stockHalf + rr, stockTop)}L${P(cx + stockHalf - rr, stockTop)}` +
      `A${r2(rr * s)} ${r2(rr * s)} 0 0 1 ${P(cx + stockHalf - rr, sb)}` +
      `L${P(cx - stockHalf + rr, sb)}A${r2(rr * s)} ${r2(rr * s)} 0 0 1 ${P(cx - stockHalf + rr, stockTop)}Z`,
  )
  // shank: the stem, a hair narrower at the top, down into the crown.
  // Every outline here runs clockwise on screen (the ring's hole the other way),
  // so the pieces join under the default non-zero fill as one glyph.
  const sh = stem / 2
  parts.push(`M${P(cx - sh + 8, sb + 4)}L${P(cx + sh - 8, sb + 4)}L${P(cx + sh, 60)}L${P(cx - sh, 60)}Z`)
  // arms: a crescent from tip to tip, thick at the crown, thin toward the flukes
  const L = cx - armHalf
  const R = cx + armHalf
  parts.push(
    `M${P(L, tipY)}L${P(L + F.inset, tipY - 8)}` +
      `C${P(L + F.inset + 14, tipY - 150)} ${P(cx - armHalf * 0.5, crownT)} ${P(cx, crownT)}` +
      `C${P(cx + armHalf * 0.5, crownT)} ${P(R - F.inset - 14, tipY - 150)} ${P(R - F.inset, tipY - 8)}` +
      `L${P(R, tipY)}` +
      `C${P(R + 6, tipY - 200)} ${P(cx + armHalf * 0.6, crown)} ${P(cx, crown)}` +
      `C${P(cx - armHalf * 0.6, crown)} ${P(L - 6, tipY - 200)} ${P(L, tipY)}Z`,
  )
  // the flukes: a small barb turned outward at each tip
  parts.push(`M${P(L + 2, tipY)}L${P(L + 4, tipY - F.drop + 16)}L${P(L - F.out, tipY - F.drop)}Z`)
  parts.push(`M${P(R - 2, tipY)}L${P(R + F.out, tipY - F.drop)}L${P(R - 4, tipY - F.drop + 16)}Z`)
  return parts.join('')
}

// ─── The wordmark ────────────────────────────────────────────────────────────
// Built at a font size of 100 (so 1 unit = 1 % of the em). "arr" is 1.15 × the
// size, italic 500. The gaps between the pieces are in font units, tuned by eye.
const SIZE = 100
const ARR_SCALE = 1.15
const GAP = { yArr: -30, arrW: 10, hI: 18, iL: 24 }

function wordmark() {
  const s = SIZE / UPM
  const sa = (SIZE * ARR_SCALE) / UPM
  const pieces = []
  const box = { x0: Infinity, y0: Infinity, x1: -Infinity, y1: -Infinity }
  const grow = (a, b, c, d) => {
    box.x0 = Math.min(box.x0, a)
    box.y0 = Math.min(box.y0, b)
    box.x1 = Math.max(box.x1, c)
    box.y1 = Math.max(box.y1, d)
  }
  let x = 0
  const put = (font, text, scale, role) => {
    const r = shape(font, text)
    for (const g of r.glyphs) {
      pieces.push({ role, d: pathData(g.commands, scale, x + g.x * scale, 0 - g.y * scale) })
      const b = g.bbox
      if (b.maxX > b.minX) grow(x + (g.x + b.minX) * scale, -(g.y + b.maxY) * scale, x + (g.x + b.maxX) * scale, -(g.y + b.minY) * scale)
    }
    x += r.width * scale
  }
  put(WORD, 'stay', s, 'text')
  x += GAP.yArr * s
  put(ARR, 'arr', sa, 'brass')
  x += GAP.arrW * s
  put(WORD, 'wh', s, 'text')
  x += GAP.hI * s
  pieces.push({ role: 'brass', d: anchorI(s, x, 0) })
  grow(x + (A.cx - A.armHalf - 46) * s, -(A.ringY + A.ringR) * s, x + (A.cx + A.armHalf + 46) * s, -A.crown * s)
  x += A.adv * s
  x += GAP.iL * s
  put(WORD, 'le', s, 'text')
  return { pieces, width: x, box: { ...box, w: box.x1 - box.x0, h: box.y1 - box.y0 } }
}

const WM = wordmark()

/** The wordmark as an SVG group: cream (or ink) letters and the brass "arr" and anchor-i. */
function wordmarkGroup(c, tx, ty, scale) {
  const text = WM.pieces.filter((p) => p.role === 'text').map((p) => p.d).join('')
  const brass = WM.pieces.filter((p) => p.role === 'brass').map((p) => p.d).join('')
  return (
    `<g transform="translate(${r2(tx)} ${r2(ty)}) scale(${r2(scale * 1000) / 1000})">` +
    `<path fill="${c.line}" d="${text}"/>` +
    `<path fill="${c.brass}" d="${brass}"/>` +
    `</g>`
  )
}

// The tagline, outlined: "Drop anchor. Stay a while." in Fraunces italic 400.
const TAGLINE = 'Drop anchor. Stay a while.'
function taglineData(size, x, y) {
  const s = size / UPM
  const r = shape(TAG, TAGLINE, 6)
  return {
    d: r.glyphs.map((g) => pathData(g.commands, s, x + g.x * s, y - g.y * s)).join(''),
    width: r.width * s,
  }
}

// ─── The sofa on its wave (130 × 66, stroke 3, round caps and joins) ─────────
// Redrawn as pure line work, with no fills to hide lines behind, so it sits on any
// background: the back is an arch that rises from the arms' inner sides; the arms
// are whole rounded posts; the seat is one cushion line; the base line runs under
// the arms; the little feet dip toward the sea.
const SOFA = {
  back: 'M25 24V15A11 11 0 0 1 36 4H94A11 11 0 0 1 105 15V24',
  armL: 'M16 16H18A7 7 0 0 1 25 23V37A7 7 0 0 1 18 44H16A7 7 0 0 1 9 37V23A7 7 0 0 1 16 16Z',
  armR: 'M112 16H114A7 7 0 0 1 121 23V37A7 7 0 0 1 114 44H112A7 7 0 0 1 105 37V23A7 7 0 0 1 112 16Z',
  seat: 'M25 26H105',
  base: 'M18 44H112',
  feet: 'M22 44.5L20 51.5M108 44.5L110 51.5',
  wave: 'M5 59q10 -7 20 0t20 0t20 0t20 0t20 0t20 0',
}

function sofa(c, { feet = true, wave = true, stroke = 3 } = {}) {
  const lines = [SOFA.back, SOFA.armL, SOFA.armR, SOFA.seat, SOFA.base, feet ? SOFA.feet : ''].join('')
  return (
    `<g fill="none" stroke-linecap="round" stroke-linejoin="round" stroke-width="${stroke}">` +
    `<path stroke="${c.line}" d="${lines}"/>` +
    (wave ? `<path stroke="${c.sea}" d="${SOFA.wave}"/>` : '') +
    `</g>`
  )
}

// ─── Files ───────────────────────────────────────────────────────────────────
function svgFile(name, w, h, title, body, extra = '') {
  const doc =
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${r2(w)} ${r2(h)}" width="${r2(w)}" height="${r2(h)}" role="img" aria-label="${title}"${extra}>\n` +
    `<title>${title}</title>\n` +
    body +
    `\n</svg>\n`
  fs.writeFileSync(path.join(out, name), doc)
  console.log('wrote', name)
}

// Wordmark metrics at SIZE 100: x-height ≈ 47, ascenders ≈ 70, descenders ≈ -25.
const wmBox = WM.box

for (const [suffix, c] of [
  ['', DARK],
  ['-light', LIGHT],
]) {
  // the sofa mark on its own
  svgFile(`stayarrwhile-mark${suffix}.svg`, 130, 66, 'StayArrwhile', sofa(c))

  // the wordmark on its own (padding 4 % of the em around the ink)
  {
    const pad = 4
    const w = wmBox.w + pad * 2
    const h = wmBox.h + pad * 2
    svgFile(`stayarrwhile-wordmark${suffix}.svg`, w, h, 'StayArrwhile', wordmarkGroup(c, pad - wmBox.x0, pad - wmBox.y0, 1))
  }

  // stacked ("X1, close"): the sofa, the name close below, the tagline
  for (const withTag of [false, true]) {
    const sofaW = wmBox.w * 0.56 // the sofa spans a little over half the name
    const k = sofaW / 130
    const pad = 16
    const tagSize = SIZE * 0.38
    const tag = taglineData(tagSize, 0, 0)
    const width = Math.max(wmBox.w, sofaW) + pad * 2
    // at a 44 px name the wave's lowest point sits ~4 px above the tallest letter
    const gap = (4 / 44) * SIZE
    const sofaTop = pad
    const waveLow = sofaTop + 62.5 * k // the wave's lowest ink (y 59 + 1.5 stroke + 2 for the trough)
    const nameTop = waveLow + gap
    const baseline = nameTop - wmBox.y0
    const nameBottom = baseline + wmBox.y1
    const tagBase = nameBottom + tagSize * 1.05
    const height = (withTag ? tagBase + tagSize * 0.3 : nameBottom) + pad
    let body = `<g transform="translate(${r2((width - sofaW) / 2)} ${r2(sofaTop)}) scale(${r2(k * 1000) / 1000})">${sofa(c)}</g>`
    body += wordmarkGroup(c, (width - wmBox.w) / 2 - wmBox.x0, baseline, 1)
    if (withTag) {
      const t = taglineData(tagSize, (width - tag.width) / 2, tagBase)
      body += `<path fill="${c.muted}" d="${t.d}"/>`
    }
    const name = `stayarrwhile-lockup-stacked${withTag ? '-tagline' : ''}${suffix}.svg`
    svgFile(name, width, height, withTag ? 'StayArrwhile. Drop anchor. Stay a while.' : 'StayArrwhile', body)
  }

  // side by side: the sofa left, centred on the name; the tagline under the name
  for (const withTag of [false, true]) {
    const pad = 12
    const tagSize = SIZE * 0.38
    const tag = taglineData(tagSize, 0, 0)
    const textH = withTag ? wmBox.h + tagSize * 1.1 : wmBox.h
    const sofaH = textH * (withTag ? 1.0 : 1.12)
    const k = sofaH / 66
    const sofaW = 130 * k
    const gapX = SIZE * 0.28
    const width = pad + sofaW + gapX + Math.max(wmBox.w, withTag ? tag.width : 0) + pad
    const height = pad * 2 + Math.max(sofaH, textH)
    const textTop = (height - textH) / 2
    const baseline = textTop - wmBox.y0
    const tx = pad + sofaW + gapX
    let body = `<g transform="translate(${r2(pad)} ${r2((height - sofaH) / 2)}) scale(${r2(k * 1000) / 1000})">${sofa(c)}</g>`
    body += wordmarkGroup(c, tx - wmBox.x0, baseline, 1)
    if (withTag) {
      const t = taglineData(tagSize, tx, baseline + wmBox.y1 + tagSize * 0.95)
      body += `<path fill="${c.muted}" d="${t.d}"/>`
    }
    const name = `stayarrwhile-lockup-side${withTag ? '-tagline' : ''}${suffix}.svg`
    svgFile(name, width, height, withTag ? 'StayArrwhile. Drop anchor. Stay a while.' : 'StayArrwhile', body)
  }
}

// The anchor-i on its own, at glyph size, with Fraunces' i beside it for reference.
{
  const s = 0.2
  const iGlyph = WORD.layout('i').glyphs[0]
  const iAdv = iGlyph.advanceWidth
  const w = (iAdv + A.adv + 200) * s
  const h = 2000 * s
  const base = 1550 * s
  const body =
    `<rect width="${r2(w)}" height="${r2(h)}" fill="${DARK.bg}"/>` +
    `<g stroke="${DARK.sea}" stroke-width="0.6" opacity="0.6">` +
    `<path d="M0 ${r2(base)}H${r2(w)}M0 ${r2(base - 939 * s)}H${r2(w)}"/></g>` +
    `<path fill="${DARK.line}" d="${pathData(iGlyph.path.commands, s, 60 * s, base)}"/>` +
    `<path fill="${DARK.brass}" d="${anchorI(s, (iAdv + 140) * s, base)}"/>`
  svgFile('stayarrwhile-anchor-i.svg', w, h, 'The anchor-i beside Fraunces i', body)
}

// ─── The app icon ────────────────────────────────────────────────────────────
// The sofa on its wave on an ink tile (the owner chose the plain sofa, without the
// dropped anchor, 28 Nov 2026). 128 px and up: the full drawing. 64 px drops the
// feet and thickens the lines. 32 and 16 are hand-cut on their own pixel grid.
function iconTile(name, c, { feet, stroke, square = false, fill = 0.78 }) {
  // the drawing's centre-line box, grown by half the stroke
  const h = stroke / 2
  const box = { x0: 5 - h, y0: 4 - h, x1: 125 + h, y1: 59 + h }
  const bw = box.x1 - box.x0
  const bh = box.y1 - box.y0
  const k = (512 * fill) / Math.max(bw, bh)
  const tx = 256 - (box.x0 + bw / 2) * k
  const ty = 256 - (box.y0 + bh / 2) * k
  const bg = square ? `<rect width="512" height="512" fill="${c.bg}"/>` : `<rect width="512" height="512" rx="112" fill="${c.bg}"/>`
  const body = bg + `<g transform="translate(${r2(tx)} ${r2(ty)}) scale(${r2(k * 1000) / 1000})">${sofa(c, { feet, stroke })}</g>`
  svgFile(name, 512, 512, 'StayArrwhile app icon', body)
}
iconTile('stayarrwhile-icon.svg', DARK, { feet: true, stroke: 6 })
iconTile('stayarrwhile-icon-64.svg', DARK, { feet: false, stroke: 8 })
// maskable: full bleed, the drawing inside the 80 % safe circle
iconTile('stayarrwhile-icon-maskable.svg', DARK, { feet: true, stroke: 6, square: true, fill: 0.62 })

// 32 px, hand-cut on the 32 grid (lines on whole or half pixels so they stay sharp):
// the back an arch, short bold arm posts joined by the base, one seat line, and a
// three-hump wave.
{
  const c = DARK
  const body =
    `<rect width="32" height="32" rx="7" fill="${c.bg}"/>` +
    `<g fill="none" stroke-linecap="round" stroke-linejoin="round">` +
    `<path stroke="${c.line}" stroke-width="2" d="M9 14V10A2 2 0 0 1 11 8H21A2 2 0 0 1 23 10V14M6 14H26"/>` +
    `<path stroke="${c.line}" stroke-width="3" d="M4.5 12.5V18.5H27.5V12.5"/>` +
    `<path stroke="${c.sea}" stroke-width="2" d="M4 25.5q4 -3 8 0t8 0t8 0"/>` +
    `</g>`
  svgFile('stayarrwhile-icon-32.svg', 32, 32, 'StayArrwhile app icon', body)
}

// 16 px, hand-cut as a filled silhouette (outlines turn into battlements at this
// size): a low back, two rounded arm bumps, the seat with a one-pixel seam under the
// back, and two little feet. No wave.
{
  const c = DARK
  const body =
    `<rect width="16" height="16" rx="3.5" fill="${c.bg}"/>` +
    `<g fill="${c.line}">` +
    `<rect x="3.5" y="4" width="9" height="4" rx="1.5"/>` + // back
    `<rect x="1" y="6.5" width="3.5" height="5.5" rx="1.5"/>` + // arms
    `<rect x="11.5" y="6.5" width="3.5" height="5.5" rx="1.5"/>` +
    `<rect x="3" y="9" width="10" height="3"/>` + // seat
    `<rect x="2" y="12" width="1" height="1.5"/><rect x="13" y="12" width="1" height="1.5"/>` + // feet
    `</g>`
  svgFile('stayarrwhile-icon-16.svg', 16, 16, 'StayArrwhile app icon', body)
}

console.log('wordmark box at size 100:', JSON.stringify({ w: r2(wmBox.w), h: r2(wmBox.h), top: r2(wmBox.y0), bottom: r2(wmBox.y1) }))

// ─── The app's copy ──────────────────────────────────────────────────────────
// The web app draws the same shapes with its own tokens (Wordmark.tsx), from this
// generated module. Run prettier on it afterwards (cd web && npx prettier --write
// src/components/primitives/brand.gen.ts); a test fails if it drifts.
{
  const text = WM.pieces.filter((p) => p.role === 'text').map((p) => p.d).join('')
  const brass = WM.pieces.filter((p) => p.role === 'brass').map((p) => p.d).join('')
  const ts =
    `// Generated by docs/brand/masters.cjs (F28): the wordmark's outlines (Fraunces,\n` +
    `// OFL) and the sofa's lines. Don't edit by hand: change masters.cjs and rerun it.\n` +
    `export const WORDMARK = {\n` +
    `  viewBox: '${[wmBox.x0, wmBox.y0, wmBox.w, wmBox.h].map(r2).join(' ')}',\n` +
    `  // per 100 px of font size: the ink's width and height, and its reach below the baseline\n` +
    `  width: ${r2(wmBox.w)},\n  height: ${r2(wmBox.h)},\n  descent: ${r2(wmBox.y1)},\n` +
    `  text: '${text}',\n` +
    `  brass: '${brass}',\n` +
    `}\n\n` +
    `export const SOFA = {\n` +
    `  viewBox: '0 0 130 66',\n` +
    `  lines: '${[SOFA.back, SOFA.armL, SOFA.armR, SOFA.seat, SOFA.base, SOFA.feet].join('')}',\n` +
    `  wave: '${SOFA.wave}',\n` +
    `}\n`
  fs.writeFileSync(path.join(repo, 'web/src/components/primitives/brand.gen.ts'), ts)
  console.log('wrote web/src/components/primitives/brand.gen.ts')
}
