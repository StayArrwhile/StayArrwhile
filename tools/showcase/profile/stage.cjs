// Stages the autopilot story the "autopilot" clip records, on the running
// showcase instance (field notes item 87):
//   1. the VPN guard: the fake qBittorrent is bound to wg0, wg0 drops (the
//      guard pauses every torrent), then comes back (it resumes them);
//   2. stuck downloads on Ask me, with the shortest rule the app takes
//      (5 minutes, no grace), and one download stuck with no seeders, so
//      Home's Needs you asks about it with Rescue now.
// It waits for that card (about 6 minutes: the rule runs on the real clock).
//   node tools/showcase/profile/stage.cjs      (SHOWCASE_BASE, default http://127.0.0.1:6464)
// Only the showcase's fakes are touched (qBittorrent's on 7705).
const { Api } = require('../api.cjs')
const titles = require('../titles.json')

const base = process.env.SHOWCASE_BASE || 'http://127.0.0.1:6464'
const qbit = 'http://127.0.0.1:7705'
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const log = (...a) => console.log(new Date().toISOString().slice(11, 19), ...a)
const fake = (p) => fetch(`${qbit}/_fake/${p}`, { method: 'POST' }).then((r) => {
  if (!r.ok) throw new Error(`the fake qBittorrent said ${r.status} to ${p}`)
})

;(async () => {
  const api = new Api(base)
  await api.post('/auth/login', { username: titles.owner.username, password: 'showcase-owner-password' })
  const s = await api.get('/autopilot/settings')

  await fake('interfaces?bound=wg0&up=wg0,eth0')
  await api.call('PUT', '/autopilot/settings', { ...s, vpn: { ...s.vpn, mode: 'auto', clientInterface: true } })
  await api.post('/autopilot/vpn')
  await fake('interfaces?bound=wg0&up=eth0')
  await api.post('/autopilot/vpn')
  log('VPN down: the guard paused the torrents')
  await sleep(6000)
  await fake('interfaces?bound=wg0&up=wg0,eth0')
  await api.post('/autopilot/vpn')
  log('VPN back: the guard resumed them')
  await sleep(4000)

  await api.call('PUT', '/autopilot/settings', {
    ...s,
    vpn: { ...s.vpn, mode: 'auto', clientInterface: true },
    stalled: { ...s.stalled, mode: 'ask', noSeedersMin: 5, graceMin: 0 },
  })
  const q = await api.get('/queue')
  const items = Array.isArray(q) ? q : (q.items ?? q.records ?? [])
  const pick = items.find((i) => /Poor Things|Oppenheimer|Barbie/i.test(JSON.stringify(i))) ?? items[0]
  if (!pick) throw new Error('nothing is downloading to get stuck: did the seed run?')
  const name = pick.releaseTitle ?? pick.release ?? pick.downloadTitle ?? pick.title
  await fake(`stick?name=${encodeURIComponent(name)}&state=stalledDL&seeds=0`)
  log('stuck with no seeders:', pick.title ?? name)
  for (let i = 0; i < 96; i++) {
    const cards = await api.get('/autopilot/cards')
    const list = Array.isArray(cards) ? cards : (cards.items ?? cards.cards ?? [])
    if (list.some((c) => /stuck/i.test(JSON.stringify(c)))) {
      log('Needs you asks about it: staged')
      return
    }
    await sleep(5000)
  }
  throw new Error('no "stuck" card after 8 minutes')
})().catch((e) => {
  console.error(e)
  process.exit(1)
})
