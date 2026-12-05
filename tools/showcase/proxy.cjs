// The showcase's window on the real world (field notes item 65).
//
// tools\media.ps1 -Showcase starts this beside a throwaway StayArrwhile and
// the fakes. It serves, on loopback only:
//
//   :7801  TMDB's API (/3/...)       real answers, with the owner's key added here
//   :7802  TMDB's images (/w500/...)  real posters and backdrops
//   :7803  MusicBrainz (/ws/2/...)    real answers, one request a second
//   :7804  Cover Art Archive          real covers
//   :7805  "Example indexer"          a fake Torznab with releases for the showcase titles
//
// Why a proxy: the app under test only ever holds a dummy TMDB key, so the
// owner's key (read from .dev/tmdb.key) never reaches its database, its logs
// or a screenshot. Every answer is cached on disk (.dev/showcase-cache, git-ignored),
// so the next release's run asks TMDB and MusicBrainz for almost nothing.
// Discover's lists (trending, popular, genre and studio rows) are built from
// tools/showcase/titles.json, so the pictures show the hand-picked titles.
//
// Nothing logged here contains the key: requests are logged by the path the
// app asked for (which carries only the dummy key, dropped before caching).
//
//   node tools/showcase/proxy.cjs --cache .dev/showcase-cache --key-file .dev/tmdb.key [--offline]
'use strict'
const http = require('http')
const fs = require('fs')
const path = require('path')
const crypto = require('crypto')

const args = process.argv.slice(2)
const opt = (name, def) => {
  const i = args.indexOf('--' + name)
  return i >= 0 ? args[i + 1] : def
}
const flag = (name) => args.includes('--' + name)
const repo = path.resolve(__dirname, '../..')
const cacheDir = path.resolve(opt('cache', path.join(repo, '.dev/showcase-cache')))
const keyFile = path.resolve(opt('key-file', path.join(repo, '.dev/tmdb.key')))
const titlesFile = path.resolve(opt('titles', path.join(__dirname, 'titles.json')))
const offline = flag('offline')
const host = '127.0.0.1'
const ports = { tmdb: 7801, img: 7802, mb: 7803, caa: 7804, indexer: 7805 }
const indexerKey = 'showcase-indexer-key'
// The same User-Agent shape the app sends (no email: the owner's choice).
const userAgent = 'StayArrwhile-showcase/1.0 ( https://github.com/stayarrwhile/stayarrwhile )'

let tmdbKey = ''
if (!offline) {
  try {
    tmdbKey = fs.readFileSync(keyFile, 'utf8').trim()
  } catch {
    console.error(`No TMDB key at ${path.relative(repo, keyFile)}: put the key there, or run with --offline on a full cache.`)
    process.exit(2)
  }
}
const titles = JSON.parse(fs.readFileSync(titlesFile, 'utf8'))
const log = (...a) => console.log(new Date().toISOString().slice(11, 19), ...a)

// --- the disk cache ---------------------------------------------------------
const hash = (s) => crypto.createHash('sha1').update(s).digest('hex')
function cachePath(kind, key) {
  return path.join(cacheDir, kind, hash(key).slice(0, 2), hash(key))
}
function cacheGet(kind, key) {
  const p = cachePath(kind, key)
  try {
    const meta = JSON.parse(fs.readFileSync(p + '.json', 'utf8'))
    return { ...meta, body: fs.readFileSync(p) }
  } catch {
    return null
  }
}
function cachePut(kind, key, status, type, body) {
  const p = cachePath(kind, key)
  fs.mkdirSync(path.dirname(p), { recursive: true })
  fs.writeFileSync(p, body)
  fs.writeFileSync(p + '.json', JSON.stringify({ status, type }))
}

// --- polite upstream access -------------------------------------------------
// A queue per upstream: TMDB at most 10 a second (its limit is about 40),
// MusicBrainz one a second (its rule), the Cover Art Archive two a second.
function pacer(gapMs) {
  let next = 0
  return async () => {
    const now = Date.now()
    const at = Math.max(now, next)
    next = at + gapMs
    if (at > now) await new Promise((r) => setTimeout(r, at - now))
  }
}
const pace = { tmdb: pacer(100), img: pacer(50), mb: pacer(1100), caa: pacer(500) }

async function upstream(kind, url, label) {
  for (let attempt = 1; ; attempt++) {
    await pace[kind]()
    let res
    try {
      res = await fetch(url, { headers: { 'User-Agent': userAgent, Accept: kind === 'mb' ? 'application/json' : '*/*' } })
    } catch (err) {
      // The URL may carry the key: say which path failed, never the URL.
      if (attempt >= 3) throw new Error(`${label}: ${err.cause?.code ?? 'network error'}`)
      await new Promise((r) => setTimeout(r, 2000 * attempt))
      continue
    }
    if ((res.status === 429 || res.status === 503) && attempt < 5) {
      const wait = Math.min(30, Number(res.headers.get('retry-after')) || 2 * attempt)
      log(`${kind} ${res.status} on ${label}: backing off ${wait}s`)
      await new Promise((r) => setTimeout(r, wait * 1000))
      continue
    }
    const body = Buffer.from(await res.arrayBuffer())
    return { status: res.status, type: res.headers.get('content-type') ?? 'application/octet-stream', body }
  }
}

async function cached(kind, key, url, label) {
  const hit = cacheGet(kind, key)
  if (hit) return hit
  if (offline) return { status: 504, type: 'text/plain', body: Buffer.from('not in the showcase cache (offline)') }
  const got = await upstream(kind, url, label)
  // Keep answers that will be the same next time (404s too); not 5xx.
  if (got.status < 500 && got.status !== 429 && got.status !== 401) cachePut(kind, key, got.status, got.type, got.body)
  log(`${kind} fetched ${label} → ${got.status}`)
  return got
}

function send(res, got) {
  res.writeHead(got.status, { 'Content-Type': got.type, 'Content-Length': got.body.length })
  res.end(got.body)
}
const json = (res, status, v) => send(res, { status, type: 'application/json', body: Buffer.from(JSON.stringify(v)) })

// --- TMDB ---------------------------------------------------------------------
// The query without the app's (dummy) key, in a stable order.
function cleanQuery(u) {
  const q = new URLSearchParams(u.search)
  q.delete('api_key')
  q.sort()
  return q
}
async function tmdbGet(p, q) {
  const key = p + '?' + q.toString()
  const real = new URLSearchParams(q)
  real.set('api_key', tmdbKey)
  return cached('tmdb', key, `https://api.themoviedb.org/3${p}?${real}`, key)
}

// The showcase titles' details, for the curated lists.
const details = new Map()
async function detail(kind, id) {
  const k = `${kind}:${id}`
  if (!details.has(k)) {
    const got = await tmdbGet(`/${kind}/${id}`, new URLSearchParams('language=en-US'))
    details.set(k, got.status === 200 ? JSON.parse(got.body) : null)
  }
  return details.get(k)
}
function listItem(kind, d, withType) {
  const base = {
    adult: false, id: d.id, overview: d.overview, poster_path: d.poster_path, backdrop_path: d.backdrop_path,
    genre_ids: (d.genres ?? []).map((g) => g.id), original_language: d.original_language,
    popularity: d.popularity, vote_average: d.vote_average, vote_count: d.vote_count,
  }
  const item = kind === 'movie'
    ? { ...base, title: d.title, original_title: d.original_title, release_date: d.release_date, video: false }
    : { ...base, name: d.name, original_name: d.original_name, first_air_date: d.first_air_date, origin_country: d.origin_country ?? [] }
  if (withType) item.media_type = kind
  return item
}
// Which hand-picked titles a list shows. Lists named in titles.json's
// "lists" keep that order; anything else is every title of the kind. A
// series list is "<name>Tv" ("popularTv"): series asked for "popular" used
// to get the film list's ids looked up as series, which is how Popular
// series showed Sex and the City and a news programme (field notes 86).
async function curated(kind, listName, q) {
  const pool = kind === 'movie' ? titles.films : titles.series
  const key = kind === 'tv' && !listName.endsWith('Tv') ? `${listName}Tv` : listName
  const named = titles.lists?.[key]
  let ids = named ?? pool.map((t) => t.tmdb)
  const out = []
  for (const id of ids) {
    const d = await detail(kind, id)
    if (!d) continue
    const genres = q.get('with_genres')
    if (genres && !genres.split(/[,|]/).some((g) => (d.genres ?? []).some((x) => String(x.id) === g))) continue
    const companies = q.get('with_companies')
    if (companies && !companies.split(/[,|]/).some((c) => (d.production_companies ?? []).some((x) => String(x.id) === c))) continue
    const networks = q.get('with_networks')
    if (networks && !networks.split(/[,|]/).some((c) => (d.networks ?? []).some((x) => String(x.id) === c))) continue
    out.push(d)
  }
  return out
}
function page(results, q) {
  const n = Number(q.get('page') || 1)
  return { page: n, results: n === 1 ? results : [], total_pages: 1, total_results: results.length }
}

// "Because you have …" (a title's recommendations, or its similar titles):
// the showcase's own titles of that kind, those sharing a genre with it
// first, never the title itself. TMDB's own answer brought in titles the
// pictures shouldn't show (Butterflies Are Free, Tromeo & Juliet; item 86).
async function alike(kind, id, q) {
  const self = await detail(kind, Number(id))
  const genres = new Set((self?.genres ?? []).map((g) => g.id))
  const all = (await curated(kind, kind === 'movie' ? 'alike' : 'alikeTv', q)).filter((d) => d.id !== Number(id))
  const shares = (d) => (d.genres ?? []).some((g) => genres.has(g.id))
  return [...all.filter(shares), ...all.filter((d) => !shares(d))]
}

// List endpoints the app's Discover and Home read, answered from the showcase list.
const lists = [
  [/^\/trending\/all\/(day|week)$/, async (m, q) => {
    const films = (await curated('movie', 'trending', q)).map((d) => listItem('movie', d, true))
    const shows = (await curated('tv', 'trendingTv', q)).map((d) => listItem('tv', d, true))
    const mixed = []
    for (let i = 0; i < Math.max(films.length, shows.length); i++) {
      if (films[i]) mixed.push(films[i])
      if (shows[i]) mixed.push(shows[i])
    }
    return page(mixed, q)
  }],
  [/^\/trending\/movie\/(day|week)$/, async (m, q) => page((await curated('movie', 'trending', q)).map((d) => listItem('movie', d, true)), q)],
  [/^\/trending\/tv\/(day|week)$/, async (m, q) => page((await curated('tv', 'trendingTv', q)).map((d) => listItem('tv', d, true)), q)],
  [/^\/movie\/(popular|now_playing|upcoming|top_rated)$/, async (m, q) => page((await curated('movie', m[1], q)).map((d) => listItem('movie', d)), q)],
  [/^\/tv\/(popular|on_the_air|airing_today|top_rated)$/, async (m, q) => page((await curated('tv', m[1], q)).map((d) => listItem('tv', d)), q)],
  [/^\/discover\/movie$/, async (m, q) => page((await curated('movie', 'discover', q)).map((d) => listItem('movie', d)), q)],
  [/^\/discover\/tv$/, async (m, q) => page((await curated('tv', 'discoverTv', q)).map((d) => listItem('tv', d)), q)],
  [/^\/(movie|tv)\/(\d+)\/(recommendations|similar)$/, async (m, q) => page((await alike(m[1], m[2], q)).map((d) => listItem(m[1], d)), q)],
]

async function serveTMDB(req, res) {
  const u = new URL(req.url, 'http://x')
  const p = u.pathname.replace(/^\/3/, '')
  const q = cleanQuery(u)
  for (const [re, build] of lists) {
    const m = p.match(re)
    if (m) return json(res, 200, await build(m, q))
  }
  return send(res, await tmdbGet(p, q))
}

async function serveImage(req, res) {
  const u = new URL(req.url, 'http://x')
  const m = u.pathname.match(/^\/([a-z0-9]+)\/([A-Za-z0-9_.-]+)$/)
  if (!m) return json(res, 404, { error: 'not an image path' })
  return send(res, await cached('img', u.pathname, `https://image.tmdb.org/t/p${u.pathname}`, u.pathname))
}

async function serveMB(req, res) {
  const u = new URL(req.url, 'http://x')
  const q = new URLSearchParams(u.search)
  q.sort()
  const key = u.pathname + '?' + q
  return send(res, await cached('mb', key, `https://musicbrainz.org${u.pathname}?${q}`, key))
}

async function serveCAA(req, res) {
  const u = new URL(req.url, 'http://x')
  return send(res, await cached('caa', u.pathname, `https://coverartarchive.org${u.pathname}`, u.pathname))
}

// --- "Example indexer": a Torznab feed for the showcase titles -----------------
// Releases are made up from each title's name and year, in the usual scene
// shapes, so a manual search shows real choices and real reasons. Torrents carry
// the releases' real sizes: the fake qBittorrent writes a big file's first 64 KB
// and marks the rest sparse, so a 44 GB film costs 64 KB of disk.
const groups = ['FLUX', 'NTb', 'SPARKS', 'FraMeSToR', 'HONE', 'CiNEPHiLES', 'EDITH', 'playWEB']
function dotted(s) {
  return s.normalize('NFKD').replace(/[̀-ͯ]/g, '').replace(/[:'’,!?&]/g, '').replace(/[^A-Za-z0-9]+/g, '.').replace(/^\.|\.$/g, '')
}
function filmReleases(f, d) {
  const n = `${dotted(d.title)}.${(d.release_date || '').slice(0, 4)}`
  const g = (i) => groups[(f.tmdb + i) % groups.length]
  const rel = (title, gb, seeders, hours, extra = {}) => ({ title, size: Math.round(gb * 2 ** 30), seeders, hours, tmdb: f.tmdb, cat: gb > 30 ? 2045 : 2040, ...extra })
  return [
    rel(`${n}.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-${g(0)}`, 61.2, 38, 30),
    rel(`${n}.2160p.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-${g(1)}`, 44.6, 214, 70),
    rel(`${n}.1080p.BluRay.x264.DTS-HD.MA.5.1-${g(2)}`, 12.4, 302, 400),
    rel(`${n}.1080p.WEB-DL.DDP5.1.H.264-${g(3)}`, 6.2, 512, 90),
    rel(`${n}.720p.WEBRip.x264.AAC-${g(4)}`, 2.1, 9, 900),
    rel(`${n}.GERMAN.DL.2160p.WEB.H265-${g(5)}`, 38.9, 22, 110),
    rel(`${n}.HDCAM.x264-${g(6)}`, 1.4, 61, 2000),
    rel(`${n}.2160p.WEB-DL.HC.KORSUB.H265-${g(7)}`, 33.8, 40, 140),
    // A release that's only a sample inside: its import is held up and lands in Needs you.
    rel(`${n}.1080p.WEB-DL.DDP5.1.H.264-QUAY`, 5.9, 75, 20, { sampleOnly: true }),
  ]
}
function seriesReleases(s, d) {
  const n = dotted(d.name)
  const out = []
  const today = new Date().toISOString().slice(0, 10)
  const seasons = (d.seasons ?? []).filter((x) => x.season_number > 0 && x.episode_count > 0 && x.air_date && x.air_date <= today).slice(-2)
  for (const season of seasons) {
    const ss = String(season.season_number).padStart(2, '0')
    out.push({ title: `${n}.S${ss}.2160p.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-${groups[s.tmdb % 8]}`, size: 48 * 2 ** 30, seeders: 120, hours: 300, cat: 5045, pack: season })
    out.push({ title: `${n}.S${ss}.1080p.WEB-DL.DDP5.1.H.264-NTb`, size: 22 * 2 ** 30, seeders: 340, hours: 280, cat: 5040, pack: season })
    for (let e = 1; e <= Math.min(season.episode_count ?? 0, 10); e++) {
      const ee = String(e).padStart(2, '0')
      out.push({ title: `${n}.S${ss}E${ee}.1080p.WEB-DL.DDP5.1.H.264-${groups[(s.tmdb + e) % 8]}`, size: 2.4 * 2 ** 30, seeders: 90 + e, hours: 200, cat: 5040 })
    }
  }
  return out
}
let releaseCache = null
async function allReleases() {
  if (releaseCache) return releaseCache
  const out = []
  for (const f of titles.films) {
    const d = await detail('movie', f.tmdb)
    if (d) out.push(...filmReleases(f, d))
  }
  for (const s of titles.series) {
    const d = await detail('tv', s.tmdb)
    if (d) out.push(...seriesReleases(s, d))
  }
  for (const a of titles.albums ?? []) {
    const n = `${a.artist} - ${a.album} (${a.year})`
    out.push({ title: `${n} [FLAC 24-96]`, size: 1.1 * 2 ** 30, seeders: 45, hours: 500, cat: 3040, music: a })
    out.push({ title: `${n} [FLAC]`, size: 420 * 2 ** 20, seeders: 88, hours: 700, cat: 3040, music: a })
    out.push({ title: `${n} [MP3 320]`, size: 140 * 2 ** 20, seeders: 130, hours: 800, cat: 3010, music: a })
  }
  out.forEach((r, i) => {
    r.i = i
    r.size = Math.round(r.size)
  })
  releaseCache = out
  return out
}
const words = (s) => s.toLowerCase().normalize('NFKD').replace(/[̀-ͯ]/g, '').replace(/[^a-z0-9]+/g, ' ').trim().split(' ').filter(Boolean)
function matches(r, q) {
  const t = q.get('t')
  const tv = r.cat >= 5000 && r.cat < 6000
  const music = r.cat >= 3000 && r.cat < 4000
  if (t === 'movie' && (tv || music)) return false
  if (t === 'tvsearch' && !tv) return false
  if (t === 'music' && !music) return false
  const tmdb = Number(q.get('tmdbid') || 0)
  if (tmdb && r.tmdb && r.tmdb !== tmdb) return false
  const have = new Set(words(r.title))
  const want = words([q.get('q'), q.get('artist'), q.get('album')].filter(Boolean).join(' '))
  if (want.length && !want.every((w) => have.has(w))) return false
  if (t === 'tvsearch' && q.get('season')) {
    const ss = 'S' + String(q.get('season')).padStart(2, '0')
    if (!r.title.includes(ss)) return false
    if (q.get('ep') && !r.title.includes(ss + 'E' + String(q.get('ep')).padStart(2, '0'))) return false
  }
  return true
}
function bencodeTorrent(name, files) {
  const s = (x) => `${Buffer.byteLength(x)}:${x}`
  let info = 'd'
  if (files.length === 1 && !files[0].path.includes('/')) {
    info += `${s('length')}i${files[0].size}e`
    name = files[0].path
  } else {
    info += `${s('files')}l` + files.map((f) => `d${s('length')}i${f.size}e${s('path')}l${f.path.split('/').map(s).join('')}ee`).join('') + 'e'
  }
  info += `${s('name')}${s(name)}${s('piece length')}i262144e${s('pieces')}${s('x'.repeat(20))}e`
  return Buffer.from(`d${s('announce')}${s('http://tracker.invalid/announce')}${s('info')}${info}e`)
}
// Every torrent carries its release's real size, so the library reads "12.4 GB"
// and the harbour board "6.2 GB of 44.6 GB", not "2.1 MB". The fake client
// writes files of 8 MB and more sparse (64 KB on disk). /_showcase/real-sizes
// is still answered, for seeds that ask for it.
let realSizes = true
function filesOf(r) {
  const each = (n, small) => (realSizes ? Math.round(r.size / n) : small)
  if (r.sampleOnly) return [{ path: `Sample/${r.title.toLowerCase()}.sample.mkv`, size: 40 * 2 ** 20 }]
  if (r.pack) {
    const ss = 'S' + String(r.pack.season_number).padStart(2, '0')
    return Array.from({ length: Math.min(r.pack.episode_count ?? 1, 10) }, (_, e) => ({ path: `${r.title.replace(`.${ss}.`, `.${ss}E${String(e + 1).padStart(2, '0')}.`)}.mkv`, size: each(Math.min(r.pack.episode_count ?? 1, 10), 2 * 2 ** 20) }))
  }
  if (r.music) return Array.from({ length: 4 }, (_, k) => ({ path: `${String(k + 1).padStart(2, '0')} - Track ${k + 1}.flac`, size: 2 ** 20 }))
  return [{ path: `${r.title}.mkv`, size: each(1, 2 * 2 ** 20) }]
}
const esc = (s) => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')

async function serveIndexer(req, res) {
  const u = new URL(req.url, 'http://x')
  const q = u.searchParams
  const base = `http://${req.headers.host}`
  if (q.get('apikey') !== indexerKey) {
    res.writeHead(200, { 'Content-Type': 'application/xml' })
    return res.end('<?xml version="1.0" encoding="UTF-8"?><error code="100" description="Incorrect user credentials"/>')
  }
  if (u.pathname === '/_showcase/real-sizes') {
    realSizes = true
    return json(res, 200, { realSizes })
  }
  const dl = u.pathname.match(/^\/download\/(\d+)$/)
  if (dl) {
    const r = (await allReleases())[Number(dl[1])]
    if (!r) return json(res, 404, {})
    const files = filesOf(r)
    const body = bencodeTorrent(r.title, files)
    res.writeHead(200, { 'Content-Type': 'application/x-bittorrent', 'Content-Disposition': `attachment; filename="${r.title}.torrent"` })
    return res.end(body)
  }
  res.writeHead(200, { 'Content-Type': 'application/rss+xml' })
  if (q.get('t') === 'caps') {
    return res.end('<?xml version="1.0" encoding="UTF-8"?><caps><server title="Example indexer"/><limits max="100" default="100"/>' +
      '<searching><search available="yes" supportedParams="q"/><tv-search available="yes" supportedParams="q,season,ep"/>' +
      '<movie-search available="yes" supportedParams="q,tmdbid"/><music-search available="yes" supportedParams="q,artist,album"/></searching>' +
      '<categories><category id="2000" name="Movies"><subcat id="2040" name="Movies/HD"/><subcat id="2045" name="Movies/UHD"/></category>' +
      '<category id="5000" name="TV"><subcat id="5040" name="TV/HD"/><subcat id="5045" name="TV/UHD"/></category>' +
      '<category id="3000" name="Audio"><subcat id="3010" name="Audio/MP3"/><subcat id="3040" name="Audio/Lossless"/></category></categories></caps>')
  }
  const now = Date.now()
  const items = (await allReleases()).filter((r) => matches(r, q)).map((r) =>
    `<item><title>${esc(r.title)}</title><guid>${base}/details/${r.i}</guid><link>${base}/download/${r.i}?apikey=${indexerKey}</link>` +
    `<comments>${base}/details/${r.i}</comments><pubDate>${new Date(now - r.hours * 3600e3).toUTCString()}</pubDate><size>${r.size}</size>` +
    `<torznab:attr name="size" value="${r.size}"/><torznab:attr name="category" value="${r.cat}"/>` +
    `<torznab:attr name="seeders" value="${r.seeders}"/><torznab:attr name="peers" value="${r.seeders + 3}"/>` +
    (r.tmdb ? `<torznab:attr name="tmdbid" value="${r.tmdb}"/>` : '') + '</item>')
  res.end('<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><title>Example indexer</title>' + items.join('') + '</channel></rss>')
}

// --- serve ----------------------------------------------------------------------
function listen(name, port, handler) {
  http
    .createServer((req, res) => {
      handler(req, res).catch((err) => {
        log(`${name}: ${err.message}`)
        if (!res.headersSent) json(res, 502, { error: 'showcase proxy: upstream failed' })
        else res.end()
      })
    })
    .listen(port, host, () => log(`${name} on http://${host}:${port}`))
}
listen('tmdb', ports.tmdb, serveTMDB)
listen('images', ports.img, serveImage)
listen('musicbrainz', ports.mb, serveMB)
listen('coverart', ports.caa, serveCAA)
listen('indexer', ports.indexer, serveIndexer)
log(offline ? 'offline: cache only' : `cache in ${path.relative(repo, cacheDir) || cacheDir}`)
