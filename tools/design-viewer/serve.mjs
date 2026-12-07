// Serves the D2 reference screens with dc-view.js (phase 9 design review):
//   node tools/design-viewer/serve.mjs [port]   → http://127.0.0.1:6290/
// The index lists the 21 screens; /view/<Name> renders one. Local only.
import { readFile, readdir } from 'node:fs/promises'
import { createServer } from 'node:http'
import { join, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const refs = join(here, '..', '..', 'docs', 'design', 'reference')
const port = Number(process.argv[2] ?? 6290)

const page = (name) => `<!doctype html><html lang="en"><head><meta charset="utf-8">
<title>${name}</title><script src="/dc-view.js"></script></head>
<body style="margin:0"><div id="root"></div><script>dcView('/ref/${name}.dc.html')</script></body></html>`

createServer(async (req, res) => {
  const url = new URL(req.url, 'http://x')
  try {
    if (url.pathname === '/') {
      const names = (await readdir(refs)).filter((f) => f.endsWith('.dc.html')).map((f) => f.replace('.dc.html', ''))
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' })
      res.end(`<!doctype html><title>D2 reference screens</title><ul>${names.map((n) => `<li><a href="/view/${n}">${n}</a></li>`).join('')}</ul>`)
      return
    }
    // Files are read before the headers go, so a missing one can still be a 500.
    if (url.pathname === '/dc-view.js') {
      const js = await readFile(join(here, 'dc-view.js'))
      res.writeHead(200, { 'content-type': 'text/javascript' })
      res.end(js)
      return
    }
    const v = /^\/view\/(D2[A-Za-z]+)$/.exec(url.pathname)
    if (v) {
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' })
      res.end(page(v[1]))
      return
    }
    const r = /^\/ref\/(D2[A-Za-z]+\.dc\.html)$/.exec(url.pathname)
    if (r) {
      const html = await readFile(join(refs, r[1]))
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' })
      res.end(html)
      return
    }
    // Links between reference screens (href="D2Films.dc.html").
    const l = /^\/view\/(D2[A-Za-z]+)\.dc\.html$/.exec(url.pathname) || /^\/(D2[A-Za-z]+)\.dc\.html$/.exec(url.pathname)
    if (l) {
      res.writeHead(302, { location: `/view/${l[1]}` })
      res.end()
      return
    }
    res.writeHead(404)
    res.end('not found')
  } catch (e) {
    console.error('design viewer: %s:', req.url, e)
    res.writeHead(500, { 'content-type': 'text/plain; charset=utf-8' })
    res.end("Couldn't read the reference screens. The error is in the terminal that runs the viewer.")
  }
}).listen(port, '127.0.0.1', () => console.log(`design viewer on http://127.0.0.1:${port}/`))
