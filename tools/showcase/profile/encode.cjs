// Encodes <work>/raw/<name> (or the slides) into <work>/out/<name>.webp.
//   node tools/showcase/profile/encode.cjs [discover home phone autopilot slides] [--work <dir>]  (no names: every recording and the slides)
const fs = require('fs')
const c = require('./capture.cjs')
const path = require('path')
const args = process.argv.slice(2)
const opt = (n, d) => (args.includes('--' + n) ? args[args.indexOf('--' + n) + 1] : d)
// Raw frames, slides and the finished files go under --work (default the
// git-ignored .dev/profile): raw/, slides/ and out/.
const work = path.resolve(opt('work', path.join(c.repo, '.dev/profile')))
const names = args.filter((a, i) => !a.startsWith('--') && !(i > 0 && args[i - 1].startsWith('--')))
const conf = {
  discover: { width: 1600, radius: 18, fps: 30, speed: 2, quality: 0.76 },
  home: { width: 1600, radius: 18, fps: 30, speed: 2, quality: 0.76 },
  autopilot: { width: 1600, radius: 18, fps: 30, speed: 2, quality: 0.76 },
  phone: { width: 720, radius: 44, fps: 30, speed: 2 },
}
const slides = [
  ['activity', 'Activity', 'everything in flight, live'],
  ['requests', 'Requests', 'the household asks, you approve'],
  ['indexers', 'Indexers', '559 sites, searchable, FlareSolverr handled'],
  ['profiles', 'Profiles', 'nine quality profiles, ready to use'],
  ['autopilot', 'Autopilot', 'Off, Ask me or Automatic, rule by rule'],
  ['system', 'System', 'every health check, in plain words'],
  ['people', 'People', 'accounts, allowances and kids profiles'],
]
;(async () => {
  fs.mkdirSync(path.join(work, 'out'), { recursive: true })
  const browser = await c.chromium.launch({ channel: 'msedge' })
  const enc = await c.encoderPage(browser)
  for (const name of names.length ? names : [...fs.readdirSync(path.join(work, 'raw')), 'slides']) {
    let buf
    if (name === 'slides') {
      // ~2.5 s on each page, ~400 ms crossfades (8 frames at 20 fps), looping back to the first.
      const b64 = slides.map(([f]) => fs.readFileSync(path.join(work, 'slides', `${f}.jpg`)).toString('base64'))
      const items = []
      slides.forEach((s, i) => {
        const next = (i + 1) % slides.length
        items.push({ b64: b64[i], ms: 2500, caption: [s[1], s[2]] })
        for (let k = 1; k <= 8; k++) {
          const a = k / 9
          items.push({ b64: b64[i], ms: 50, mix: { b64: b64[next], a }, caption: a < 0.5 ? [s[1], s[2]] : [slides[next][1], slides[next][2]] })
        }
      })
      buf = await c.encodeFrames(enc, items, { width: 1440, radius: 18, quality: 0.8, hold: 50 })
    } else {
      const o = conf[name]
      const ts = JSON.parse(fs.readFileSync(path.join(work, 'raw', name, 'index.json'), 'utf8'))
      const frames = ts.map((t, i) => ({ t, file: path.join(work, 'raw', name, `${String(i).padStart(5, '0')}.jpg`) }))
      const items = c.resample(frames, o.fps, o.speed)
      buf = await c.encodeFrames(enc, items, { width: o.width, radius: o.radius, quality: o.quality ?? 0.8 })
      c.log(name, items.length, 'frames at', o.fps, 'fps,', (items.reduce((s, i) => s + i.ms, 0) / 1000).toFixed(1), 's')
    }
    fs.writeFileSync(path.join(work, 'out', `${name}.webp`), buf)
    c.log('wrote', name, (buf.length / 1048576).toFixed(2), 'MB')
  }
  await browser.close()
})().catch((e) => { console.error(e); process.exit(1) })
