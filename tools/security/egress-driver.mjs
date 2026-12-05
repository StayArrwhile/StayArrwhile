// The egress test's driver (field notes F27, v0.4.0). It runs in a Node
// container on the test's internal network, next to the app under test,
// and uses the app the way an owner would, through its API, so that every
// part of the app that talks to the outside world gets a chance to:
//
//   node egress-driver.mjs defaults   a new install, nothing set up: create
//                                     the owner, run every scheduled job now
//   node egress-driver.mjs fakes      every service pointed at the fakes
//                                     (TMDB, an indexer, qBittorrent,
//                                     Jellyfin), a film added with a search,
//                                     then every scheduled job now
//
// It never contacts anything but the app: the network has no way out.
// tools/security/image-checks.mjs reads what the app tried meanwhile.
const base = process.env.APP_URL ?? 'http://app:6262'
const fakes = process.env.FAKES_HOST ?? 'fakes'
const phase = process.argv[2]
const settleSeconds = Number(process.env.SETTLE_SECONDS ?? 45)
const password = `egress ${Math.random().toString(36).slice(2)} test`
let cookie = ''

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
function log(msg) {
  console.log(`egress-driver: ${msg}`)
}

async function api(method, path, body, { optional = false } = {}) {
  const res = await fetch(`${base}/api/v1${path}`, {
    method,
    headers: { Origin: base, 'Content-Type': 'application/json', ...(cookie ? { Cookie: cookie } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const set = res.headers.getSetCookie?.() ?? []
  if (set.length) cookie = set.map((c) => c.split(';')[0]).join('; ')
  const text = await res.text()
  if (!res.ok) {
    const msg = `${method} ${path}: ${res.status} ${text.slice(0, 300)}`
    if (optional) {
      log(`(went on after) ${msg}`)
      return null
    }
    throw new Error(msg)
  }
  return text ? JSON.parse(text) : null
}

async function waitHealthy() {
  for (let i = 0; i < 120; i++) {
    try {
      const r = await fetch(`${base}/api/v1/health`)
      if (r.ok) return
    } catch {
      // not up yet
    }
    await sleep(500)
  }
  throw new Error(`${base} didn't answer within a minute`)
}

async function setUp() {
  await api('POST', '/setup/owner', { displayName: 'Egress Test', username: 'egress', email: 'egress@test.invalid', password })
  const paths = await api('GET', '/setup/paths')
  await api('PUT', '/setup/paths', {
    createMissing: true,
    roots: paths.roots.map((r) => ({ kind: r.kind, path: r.path })),
    media: paths.media,
  })
  await api('POST', '/setup/complete', { libraryChoice: 'empty' })
  log('owner created, folders set')
}

async function runEverySchedule() {
  const schedules = await api('GET', '/system/schedules')
  for (const s of schedules) await api('POST', `/system/schedules/${s.kind}/run`, undefined, { optional: true })
  await api('POST', '/system/health/run', undefined, { optional: true })
  log(`ran ${schedules.length} scheduled jobs now: ${schedules.map((s) => s.kind).join(', ')}`)
}

async function connectFakes() {
  await api('PUT', '/settings/tmdb', { apiKey: 'fake-tmdb-key-0000000000000000' })
  await api('POST', '/indexers', {
    name: 'Fake Torznab',
    kind: 'torznab',
    url: `http://${fakes}:7703`,
    apiKey: 'fake-torznab-key',
    priority: 25,
    enabled: true,
    enableRss: true,
    enableSearch: true,
    categories: [2000],
  })
  await api('POST', '/clients', {
    kind: 'qbittorrent',
    name: 'Fake qBittorrent',
    host: fakes,
    port: 7705,
    username: 'admin',
    secret: 'fake-qbit-pass',
    enabled: true,
  })
  await api('POST', '/mediaservers/jellyfin', { url: `http://${fakes}:7720`, apiKey: 'fake-jellyfin-key-0000000000000000' })
  const profiles = await api('GET', '/profiles')
  // Northlight (2024) in the fake TMDB, with releases on the fake indexer.
  await api('POST', '/films', { tmdbId: 812001, monitored: true, search: true, profileId: profiles[0].id, minimumAvailability: 'released' })
  log('TMDB, an indexer, qBittorrent and Jellyfin point at the fakes; Northlight added with a search')
}

try {
  if (phase !== 'defaults' && phase !== 'fakes') throw new Error('say defaults or fakes')
  await waitHealthy()
  await setUp()
  if (phase === 'fakes') await connectFakes()
  await runEverySchedule()
  log(`waiting ${settleSeconds} s for the jobs to run`)
  await sleep(settleSeconds * 1000)
  // Once more: some jobs only have work once the first round has run.
  await runEverySchedule()
  await sleep(10_000)
  log('done')
} catch (err) {
  console.error(`egress-driver: ${err.message}`)
  process.exit(1)
}
