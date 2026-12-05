// Stills and animated WebP for the README, with no image library: the
// browser encodes each frame (canvas.toDataURL('image/webp')), and this file
// packs the frames into one animated WebP (RIFF: VP8X, ANIM, then one ANMF per
// frame). Each frame after the first holds only the part of the screen that
// changed, so a clip of a moving card costs little more than a still.
'use strict'

/** Encodes a PNG or JPEG (base64) as a WebP still with rounded corners. */
async function still(encoder, b64, { quality = 0.88, radius = 24, type = 'image/png' } = {}) {
  const data = await encoder.evaluate(
    async ({ b64, q, r, type }) => {
      const img = new Image()
      img.src = `data:${type};base64,${b64}`
      await img.decode()
      const c = document.createElement('canvas')
      c.width = img.naturalWidth
      c.height = img.naturalHeight
      const g = c.getContext('2d')
      g.beginPath()
      g.roundRect(0, 0, c.width, c.height, r)
      g.clip()
      g.drawImage(img, 0, 0)
      return c.toDataURL('image/webp', q)
    },
    { b64, q: quality, r: radius, type },
  )
  return Buffer.from(data.split(',')[1], 'base64')
}

/**
 * frames: [{ b64 (JPEG), t (seconds) }] in order (shots.cjs record()); crop
 * (device px) keeps only the part the clip is about, then scale applies.
 * Returns an animated WebP that loops for ever. Frames closer together than
 * 1/fps are dropped; a frame that changes nothing lengthens the one before.
 */
async function animation(encoder, frames, { quality = 0.85, radius = 24, fps = 8, hold = 1500, scale = 1, crop = null } = {}) {
  if (!frames.length) throw new Error('no frames recorded')
  // Thin out to the frame rate: the last frame in each 1/fps slot, so the
  // final state of anything that changed is always kept.
  const t0 = frames[0].t
  const slots = new Map()
  for (const f of frames) slots.set(Math.floor((f.t - t0) * fps), f)
  const kept = [frames[0], ...[...slots.values()].filter((f) => f !== frames[0])]
  const encoded = []
  // In batches, so one evaluate call doesn't carry hundreds of frames.
  let state = null
  for (let i = 0; i < kept.length; i += 8) {
    const batch = kept.slice(i, i + 8).map((f) => f.b64)
    const out = await encoder.evaluate(
      async ({ batch, q, r, scale, first, crop }) => {
        const w = window
        const load = async (b64) => {
          const img = new Image()
          img.src = `data:image/jpeg;base64,${b64}`
          await img.decode()
          return img
        }
        const res = []
        for (const b64 of batch) {
          const img = await load(b64)
          // The part of the frame the clip is about (device px), then scaled.
          const cr = crop ?? { x: 0, y: 0, w: img.naturalWidth, h: img.naturalHeight }
          const W = Math.round(cr.w * scale)
          const H = Math.round(cr.h * scale)
          const cur = document.createElement('canvas')
          cur.width = W
          cur.height = H
          const g = cur.getContext('2d', { willReadFrequently: true })
          g.drawImage(img, cr.x, cr.y, cr.w, cr.h, 0, 0, W, H)
          const px = g.getImageData(0, 0, W, H).data
          let box = { x: 0, y: 0, w: W, h: H }
          if (w.__prev && !(first && res.length === 0)) {
            // The changed area, ignoring JPEG noise.
            const p = w.__prev
            let x0 = W, y0 = H, x1 = -1, y1 = -1
            for (let y = 0; y < H; y += 1) {
              for (let x = 0; x < W; x += 1) {
                const k = (y * W + x) * 4
                const d = Math.abs(px[k] - p[k]) + Math.abs(px[k + 1] - p[k + 1]) + Math.abs(px[k + 2] - p[k + 2])
                if (d > 30) {
                  if (x < x0) x0 = x
                  if (x > x1) x1 = x
                  if (y < y0) y0 = y
                  if (y > y1) y1 = y
                }
              }
            }
            if (x1 < 0) {
              res.push(null)
              continue
            }
            // Offsets are stored halved, so they must be even; pad a little.
            x0 = Math.max(0, (x0 - 4) & ~1)
            y0 = Math.max(0, (y0 - 4) & ~1)
            x1 = Math.min(W - 1, x1 + 4)
            y1 = Math.min(H - 1, y1 + 4)
            box = { x: x0, y: y0, w: x1 - x0 + 1, h: y1 - y0 + 1 }
          }
          w.__prev = px
          const c = document.createElement('canvas')
          c.width = box.w
          c.height = box.h
          const cg = c.getContext('2d')
          // The rounded corners of the whole picture, clipped in every piece.
          cg.beginPath()
          cg.roundRect(-box.x, -box.y, W, H, r)
          cg.clip()
          cg.drawImage(cur, box.x, box.y, box.w, box.h, 0, 0, box.w, box.h)
          res.push({ ...box, W, H, data: c.toDataURL('image/webp', q).split(',')[1] })
        }
        return res
      },
      { batch, q: quality, r: radius, scale, first: i === 0, crop },
    )
    encoded.push(...out)
    state = true
  }
  void state
  // Durations from the screencast's timestamps; the last frame holds.
  const pieces = []
  for (let i = 0; i < kept.length; i++) {
    const next = kept[i + 1]
    const ms = next ? Math.max(20, Math.round((next.t - kept[i].t) * 1000)) : hold
    if (encoded[i] === null) {
      if (pieces.length) pieces[pieces.length - 1].ms += ms
      continue
    }
    pieces.push({ ...encoded[i], ms })
  }
  return pack(pieces)
}

function chunk(fourcc, payload) {
  const head = Buffer.alloc(8)
  head.write(fourcc, 0, 'ascii')
  head.writeUInt32LE(payload.length, 4)
  return Buffer.concat([head, payload, payload.length % 2 ? Buffer.alloc(1) : Buffer.alloc(0)])
}
const u24 = (v) => {
  const b = Buffer.alloc(3)
  b.writeUIntLE(v, 0, 3)
  return b
}
// The image chunks (ALPH, VP8, VP8L) of a still WebP.
function imageChunks(webp) {
  if (webp.toString('ascii', 0, 4) !== 'RIFF' || webp.toString('ascii', 8, 12) !== 'WEBP') throw new Error('not a WebP')
  const out = []
  let alpha = false
  for (let at = 12; at + 8 <= webp.length; ) {
    const id = webp.toString('ascii', at, at + 4)
    const len = webp.readUInt32LE(at + 4)
    const end = at + 8 + len + (len % 2)
    if (id === 'ALPH' || id === 'VP8 ' || id === 'VP8L') out.push(webp.subarray(at, end))
    if (id === 'ALPH' || id === 'VP8L') alpha = true
    at = end
  }
  return { data: Buffer.concat(out), alpha }
}
function pack(pieces) {
  const W = pieces[0].W
  const H = pieces[0].H
  let alpha = false
  const frames = pieces.map((p) => {
    const { data, alpha: a } = imageChunks(Buffer.from(p.data, 'base64'))
    alpha ||= a
    // Alpha-blend each piece over the one before (flags 0): its transparent
    // corners stay transparent, everything else replaces what was there.
    const head = Buffer.concat([u24(p.x / 2), u24(p.y / 2), u24(p.w - 1), u24(p.h - 1), u24(Math.min(p.ms, 0xffffff)), Buffer.from([0])])
    return chunk('ANMF', Buffer.concat([head, data]))
  })
  const vp8x = Buffer.concat([Buffer.from([0x02 | (alpha ? 0x10 : 0), 0, 0, 0]), u24(W - 1), u24(H - 1)])
  const anim = Buffer.from([0, 0, 0, 0, 0, 0]) // transparent background, loop for ever
  const body = Buffer.concat([Buffer.from('WEBP', 'ascii'), chunk('VP8X', vp8x), chunk('ANIM', anim), ...frames])
  const riff = Buffer.alloc(8)
  riff.write('RIFF', 0, 'ascii')
  riff.writeUInt32LE(body.length, 4)
  return Buffer.concat([riff, body])
}

module.exports = { still, animation }
