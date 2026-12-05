// Seeds a fresh StayArrwhile for the showcase pictures, through its own API
// (tools\showcase\showcase.ps1 runs it; see README.md beside this file).
//
// Titles get their files the way a real library does: each is grabbed from
// the "Example indexer" and the fake qBittorrent "downloads" it, then the app
// imports it. The fake client moves a download on a little each time it is
// asked how far along it is; this script asks often, so a download that
// would take twenty minutes at the app's own pace lands in seconds.
//
//   node tools/showcase/seed.cjs --base http://127.0.0.1:6464
'use strict'
const fs = require('fs')
const path = require('path')
const { Api, sleep, until } = require('./api.cjs')

const args = process.argv.slice(2)
const base = args[args.indexOf('--base') + 1] || 'http://127.0.0.1:6464'
const titles = JSON.parse(fs.readFileSync(path.join(__dirname, 'titles.json'), 'utf8'))
// Invented accounts on a throwaway instance; nothing here is anyone's password.
const ownerPassword = 'showcase-owner-password'
const memberPassword = (u) => `showcase password for ${u}`
const qbit = { url: 'http://127.0.0.1:7705', user: 'admin', pass: 'fake-qbit-pass' }
const log = (...a) => console.log(new Date().toISOString().slice(11, 19), ...a)

// --- the fake qBittorrent, asked directly to move downloads on --------------
let qbitCookie = ''
async function qbitPolls(n) {
  if (!qbitCookie) {
    const res = await fetch(qbit.url + '/api/v2/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded', Referer: qbit.url },
      body: `username=${qbit.user}&password=${qbit.pass}`,
    })
    qbitCookie = (res.headers.getSetCookie?.() ?? []).map((c) => c.split(';')[0]).join('; ')
  }
  for (let i = 0; i < n; i++) await fetch(qbit.url + '/api/v2/torrents/info', { headers: { Cookie: qbitCookie } })
}

// --- the stand-in files' audio -------------------------------------------------
// The fake ffprobe answers from recordings whose audio is English (with
// French and German on a 1080p Blu-ray), whatever the title. The import
// holds a file whose audio is in none of the languages its profile wants, and
// the autopilot then blocks the release and searches again, until only the
// showcase's sample-only release is left. The default profiles want a title's
// original language or one TMDB says it is spoken in. So a title whose
// languages don't include English (Dark, Spirited Away) is given a profile
// that takes any language in titles.json ("profile"), and this checks every
// imported title before anything is added, so a new one says so at once
// rather than leave the seed waiting.
async function standInAudioFits(kind, t, language) {
  const lang = String(language || 'original').toLowerCase()
  if (lang === 'any' || lang === 'english') return
  const d = await (await fetch(`http://127.0.0.1:7801/3/${kind}/${t.tmdb}?language=en-US`)).json()
  const spoken = [d.original_language, ...(d.spoken_languages ?? []).map((l) => l.iso_639_1)].filter(Boolean)
  if (lang === 'original' ? spoken.includes('en') : false) return
  throw new Error(
    `${t.name}: its profile wants ${lang === 'original' ? `its own languages (${spoken.join(', ') || 'unknown'})` : lang}, ` +
      'and the showcase\'s stand-in files have English audio, so its import would be held. ' +
      'In tools/showcase/titles.json, give it a profile that takes any language: "profile": "Any" (or "Anime 1080p" for anime).',
  )
}

const decisionsOf = (r) => (Array.isArray(r) ? r : r?.decisions ?? [])
const rejected = (d) => (d.rejections ?? []).length > 0
// Pick a release by the order of preferences given (substrings of its title),
// or the app's own recommendation.
function pick(decisions, prefer) {
  for (const p of prefer) {
    const d = decisions.find((x) => x.candidate.title.includes(p) && !rejected(x))
    if (d) return d
  }
  for (const p of prefer) {
    const d = decisions.find((x) => x.candidate.title.includes(p))
    if (d) return d
  }
  return decisions.find((d) => d.recommended) ?? decisions.find((d) => !rejected(d)) ?? decisions[0]
}

async function main() {
  const api = new Api(base)
  // 1. First-run setup (a run that stopped part way signs in and carries on).
  const status = await api.get('/setup/status')
  if (!status.needsOwner) {
    await api.post('/auth/login', { username: titles.owner.username, password: ownerPassword })
  } else {
    await api.post('/setup/owner', { displayName: titles.owner.displayName, username: titles.owner.username, password: ownerPassword })
  }
  const paths = await api.get('/setup/paths')
  await api.put('/setup/paths', {
    createMissing: true,
    roots: [
      { kind: 'film', path: '/media/films' },
      { kind: 'tv', path: '/media/series' },
      { kind: 'music', path: '/media/music' },
    ],
    media: paths.media,
  })
  // A dummy key: the proxy adds the real one (README.md, "The TMDB key").
  await api.put('/settings/tmdb', { apiKey: 'showcase0proxy0adds0the0real0key' })
  if (!status.completed) await api.post('/setup/complete', { libraryChoice: 'empty' })
  // The scheduled searches would grab more while the pictures are taken (and
  // a second copy of what's already at sea): the seed decides what's in flight.
  for (const s of await api.get('/system/schedules')) {
    if (['rss_sync', 'missing_search', 'upgrade_search'].includes(s.kind)) {
      await api.patch(`/system/schedules/${s.kind}`, { intervalS: s.intervalS, enabled: false })
    }
  }
  // The fake client's files are a few MB: don't take them for samples.
  const mm = await api.get('/settings/media-management')
  await api.put('/settings/media-management', { ...mm.settings, sampleSizeMb: 1 })
  log('set up')

  // 2. The indexer, FlareSolverr and the download client (all fakes on loopback).
  if (!(await api.get('/indexers')).length) await api.post('/indexers', {
    name: titles.indexer.name, kind: 'torznab', url: 'http://127.0.0.1:7805', apiKey: 'showcase-indexer-key',
    priority: 25, enabled: true, enableRss: true, enableSearch: true,
    categories: [2000, 2040, 2045], tvCategories: [5000, 5040, 5045], musicCategories: [3000, 3010, 3040],
  })
  try {
    const o = await api.get('/indexers/options')
    await api.put('/indexers/options', { ...o, flaresolverr: { ...o.flaresolverr, url: 'http://127.0.0.1:7707' } })
  } catch (err) {
    log(`FlareSolverr not set: ${err.message}`)
  }
  if (!(await api.get('/clients')).length) await api.post('/clients', { kind: 'qbittorrent', name: 'qBittorrent', host: '127.0.0.1', port: 7705, username: qbit.user, secret: qbit.pass, enabled: true })
  // The fake OpenSubtitles.com (invented account), so System's checks are all green.
  try {
    await api.put('/subtitles/providers/opensubtitles', { enabled: true, username: 'harbourh', apiKey: 'fake-opensubtitles-key', password: 'fake-os-pass' })
  } catch (err) {
    log(`OpenSubtitles not set: ${err.message}`)
  }
  log('indexer, client and subtitles added')

  // 3. The titles.
  const profiles = await api.get('/profiles?kind=all')
  const profile = (name) => {
    const id = profiles.find((p) => p.name === name)?.id
    if (!id) throw new Error(`titles.json names the profile "${name}", which this install doesn't have`)
    return id
  }
  const seriesDefault = (await api.get('/profiles/defaults')).seriesProfileId || undefined
  // Every film and series the seed imports, checked before anything is added.
  const imported = (t) => t.state === 'docked' || t.state === 'flight'
  for (const [kind, list] of [['movie', titles.films], ['tv', titles.series]]) {
    for (const t of list.filter(imported)) {
      const id = t.profile ? profile(t.profile) : kind === 'tv' ? seriesDefault : undefined
      await standInAudioFits(kind, t, profiles.find((p) => p.id === id)?.language ?? 'original')
    }
  }
  const haveFilms = new Map((await api.get('/films?limit=500')).items.map((x) => [x.tmdbId, x.id]))
  const haveSeries = new Map((await api.get('/series?limit=500')).items.map((x) => [x.tmdbId, x.id]))
  const films = []
  for (const [i, f] of titles.films.entries()) {
    // Every third film in 4K, so the library has a mix (unless titles.json names its profile).
    const uhd = f.profile ? /2160p/.test(f.profile) : i % 3 === 0
    const profileId = profile(f.profile ?? (uhd ? 'UHD-2160p' : 'HD-1080p'))
    const id = haveFilms.get(f.tmdb) ?? (await api.post('/films', { tmdbId: f.tmdb, monitored: true, search: false, profileId, minimumAvailability: 'released' })).id
    films.push({ ...f, id, uhd })
  }
  const series = []
  for (const s of titles.series) {
    const profileId = s.profile ? profile(s.profile) : undefined
    const id = haveSeries.get(s.tmdb) ?? (await api.post('/series', { tmdbId: s.tmdb, monitored: true, search: false, monitor: 'latestSeason', profileId })).id
    series.push({ ...s, id })
  }
  log(`${films.length} films and ${series.length} series added`)
  for (const a of titles.artists ?? []) {
    // With a name, the artist is added at once; its albums and covers come
    // from MusicBrainz in the background, one request a second.
    await api.post('/music/artists', { mbid: a.mbid, name: a.name, monitored: true, monitor: 'none', search: false })
  }

  // 4. The library: grab, "download", import. Dune: Part Two last, so it's the newest arrival.
  const grabFilm = async (f, prefer) => {
    const d = pick(decisionsOf(await api.get(`/films/${f.id}/releases`)), prefer)
    await api.post(`/films/${f.id}/releases/grab`, { guid: d.candidate.guid, indexerId: d.candidate.indexerId })
    return d.candidate.title
  }
  const grabSeason = async (s) => {
    // The latest season that has aired (from the proxy's TMDB, as the indexer's releases are).
    const tv = await (await fetch(`http://127.0.0.1:7801/3/tv/${s.tmdb}?language=en-US`)).json()
    const today = new Date().toISOString().slice(0, 10)
    const aired = tv.seasons.filter((x) => x.season_number > 0 && x.episode_count > 0 && x.air_date && x.air_date <= today)
    const season = aired[aired.length - 1].season_number
    const r = await api.get(`/series/${s.id}/releases?season=${season}`)
    const d = pick(decisionsOf(r), [`.S${String(season).padStart(2, '0')}.1080p`, `.S${String(season).padStart(2, '0')}.2160p`])
    await api.post(`/series/${s.id}/releases/grab`, { guid: d.candidate.guid, indexerId: d.candidate.indexerId })
    return d.candidate.title
  }
  const preferFor = (f) => (f.uhd ? ['2160p.UHD.BluRay.REMUX', '2160p.WEB-DL.DDP5.1.Atmos'] : ['1080p.BluRay', '1080p.WEB-DL'])
  const landed = async () => {
    await qbitPolls(300)
    let held = ''
    await until('the library to land', async () => {
      await qbitPolls(5)
      const q = await api.get('/queue')
      const items = Array.isArray(q) ? q : q.items ?? q.records ?? []
      const stuck = items.find((x) => x.status === 'blocked' && x.blocked)
      if (stuck) held = `${stuck.itemTitle}: ${stuck.blocked.title}. ${stuck.blocked.detail}`
      return held || items.length === 0
    }, { timeout: 240_000, every: 2000 })
    // A hold the seed didn't stage: say why at once, rather than wait out the timeout.
    if (held) throw new Error(`an import the seed didn't stage is held in Needs you: ${held}`)
  }
  // The headline film (titles.json "latest") lands on its own, last, so it's
  // Home's latest arrival.
  const latest = films.find((f) => f.tmdb === titles.latest)
  for (const s of series.filter((x) => x.state === 'docked')) log('grabbed', await grabSeason(s))
  for (const f of films.filter((x) => x.state === 'docked' && x !== latest)) {
    log('grabbed', await grabFilm(f, preferFor(f)))
    // A few polls each, so they arrive one after another.
    await qbitPolls(12)
  }
  await landed()
  if (latest) {
    await sleep(1500)
    log('grabbed', await grabFilm(latest, preferFor(latest)))
    await landed()
  }
  log('library imported')

  // 5. One import held up (its release is only a sample): it waits in Needs you.
  for (const f of films.filter((x) => x.state === 'held')) {
    log('grabbed (held)', await grabFilm(f, ['-QUAY']))
  }
  await qbitPolls(300)

  // 6. The household, and what they asked for.
  for (const h of titles.household) {
    const username = h.name.toLowerCase()
    const made = await api.post('/users', { displayName: h.name, username, role: h.role, password: memberPassword(username) })
    void made
    if (!h.asks.length) continue
    const as = new Api(base)
    await as.post('/auth/login', { username, password: memberPassword(username) })
    for (const a of h.asks) await as.post('/requests', { kind: a.kind, tmdbId: a.tmdb, source: 'discover' })
  }
  log('household added')

  // 7. Downloads at sea, at different points of the voyage (the app moves
  // them on slowly from here: 0.4% every 5 seconds, so they stay at sea
  // for the 10 minutes or so the pictures take).
  const flights = [...films.filter((x) => x.state === 'flight'), ...series.filter((x) => x.state === 'flight')]
  // Every torrent carries its real size now (see proxy.cjs); asking does no harm.
  await fetch('http://127.0.0.1:7805/_showcase/real-sizes?apikey=showcase-indexer-key')
  // Polls after each grab, at 0.4% a poll: the first ends near 45%, the last near 8%.
  const spread = [37, 30, 25, 20]
  for (const [i, x] of flights.entries()) {
    const title = x.uhd !== undefined ? await grabFilm(x, ['2160p.WEB-DL.DDP5.1.Atmos', '1080p.WEB-DL']) : await grabSeason(x)
    log('at sea', title)
    await qbitPolls(spread[i] ?? 10)
  }
  // Run the health checks now: until they have run once, Home counts them
  // as "System checks need a look". Then let the harbour board catch up.
  await api.post('/system/health/run')
  await sleep(8000)
  log('seeded')
}

// Exit as soon as seeding is done: a keep-alive socket, or a call the fake
// qBittorrent is slow to answer (item 85), used to hold Node open after
// "seeded", and showcase.ps1 waited for it (field notes item 80).
main().then(
  () => process.exit(0),
  (err) => {
    console.error(err.message)
    process.exit(1)
  },
)
