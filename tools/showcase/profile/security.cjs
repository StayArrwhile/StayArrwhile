// The "Private by design" card: an excerpt of a release's real security
// report, set as GitHub would show it, in the same frame as the clips.
//   node tools/showcase/profile/security.cjs [--report dist/stayarrwhile-v0.4.3-security.md] [--work <dir>]
// Without --report, the newest report in dist/ (release.ps1 writes them in the
// main checkout's dist/: give --report from a worktree).
const fs = require('fs')
const path = require('path')
const c = require('./capture.cjs')
const args = process.argv.slice(2)
const opt = (n, d) => (args.includes('--' + n) ? args[args.indexOf('--' + n) + 1] : d)
const work = path.resolve(opt('work', path.join(c.repo, '.dev/profile')))
function newestReport() {
  const dist = path.join(c.repo, 'dist')
  const found = fs.existsSync(dist) ? fs.readdirSync(dist).filter((f) => /^stayarrwhile-v[\d.]+-security\.md$/.test(f)) : []
  if (!found.length) throw new Error('No security report in dist/: give --report <file>')
  return path.join(dist, found.sort((a, b) => fs.statSync(path.join(dist, b)).mtimeMs - fs.statSync(path.join(dist, a)).mtimeMs)[0])
}
const report = path.resolve(opt('report', '') || newestReport())
const version = (path.basename(report).match(/v[\d.]+/) || ['this release'])[0]
const md = fs.readFileSync(report, 'utf8')
const lines = md.split(/\r?\n/)
const title = lines.find((l) => l.startsWith('# ')).slice(2)
const meta = lines.find((l) => l.startsWith('Commit '))
const verdict = lines.find((l) => l.startsWith('**●')).replace(/\*\*/g, '')
const start = lines.findIndex((l) => l.startsWith('| Check |'))
const rows = []
for (let i = start + 2; lines[i] && lines[i].startsWith('|'); i++) {
  const cells = lines[i].split('|').slice(1, -1).map((s) => s.trim())
  rows.push({ check: cells[0], result: cells[1], notes: cells[4] })
}
const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/`([^`]+)`/g, '<code>$1</code>')
const fontB64 = fs.readFileSync(path.join(c.repo, 'web/node_modules/@fontsource-variable/instrument-sans/files/instrument-sans-latin-wght-normal.woff2')).toString('base64')
const monoB64 = fs.readFileSync(path.join(c.repo, 'web/node_modules/@fontsource/ibm-plex-mono/files/ibm-plex-mono-latin-500-normal.woff2')).toString('base64')
const html = `<!doctype html><html><head><meta charset="utf-8"><style>
@font-face{font-family:'Instrument Sans';src:url(data:font/woff2;base64,${fontB64}) format('woff2');font-weight:400 700}
@font-face{font-family:'Plex Mono';src:url(data:font/woff2;base64,${monoB64}) format('woff2');font-weight:500}
body{margin:0;background:#0d1117;color:#e6edf3;font-family:'Instrument Sans',sans-serif}
.doc{width:1120px;padding:44px 52px 40px;box-sizing:border-box}
.file{font:500 15px 'Plex Mono',monospace;color:#8c9a90;margin-bottom:22px;display:flex;justify-content:space-between}
h1{font-size:34px;font-weight:600;margin:0 0 10px;padding-bottom:12px;border-bottom:1px solid #30363d}
.meta{color:#9198a1;font-size:17px;margin:0 0 18px}
.verdict{font-size:20px;font-weight:600;margin:0 0 22px;color:#e6edf3}
.verdict b{color:#8fd99b}
table{border-collapse:collapse;width:100%;font-size:17px}
th,td{border:1px solid #30363d;padding:9px 14px;text-align:left;vertical-align:top}
th{background:#151b23;font-weight:600}
tr:nth-child(2n) td{background:#10151c}
td.r{white-space:nowrap;color:#8fd99b;font-weight:600}
td.n{color:#9198a1;font-size:15px}
code{font:500 15px 'Plex Mono',monospace;background:#1f2630;padding:1px 6px;border-radius:5px}
</style></head><body><div class="doc">
<div class="file"><span>${esc(path.basename(report))}</span><span>shipped with the ${version} release</span></div>
<h1>${esc(title)}</h1>
<p class="meta">${esc(meta)}</p>
<p class="verdict"><b>${esc(verdict.split(':')[0])}:</b>${esc(verdict.slice(verdict.indexOf(':') + 1))}</p>
<table><tr><th>Check</th><th>Result</th><th>Notes</th></tr>
${rows.map((r) => `<tr><td>${esc(r.check)}</td><td class="r">${esc(r.result)}</td><td class="n">${r.notes && !/^\d+$/.test(r.notes) ? esc(r.notes) : ''}</td></tr>`).join('\n')}
</table></div></body></html>`
;(async () => {
  const browser = await c.chromium.launch({ channel: 'msedge' })
  const p = await browser.newPage({ viewport: { width: 1120, height: 900 }, deviceScaleFactor: 2 })
  await p.setContent(html)
  await p.evaluate(() => document.fonts.ready)
  const shot = await p.locator('.doc').screenshot({ type: 'jpeg', quality: 95 })
  const enc = await c.encoderPage(browser)
  const buf = await c.encodeFrames(enc, [{ b64: shot.toString('base64'), ms: 1000 }], { width: 1600, radius: 18, quality: 0.9 })
  // A single-frame animation is still a valid WebP; keep it as a still for size.
  fs.mkdirSync(path.join(work, 'out'), { recursive: true })
  fs.writeFileSync(path.join(work, 'out', 'security.webp'), buf)
  c.log('security card', rows.length, 'rows', (buf.length / 1024).toFixed(0), 'KB')
  await browser.close()
})().catch((e) => { console.error(e); process.exit(1) })
