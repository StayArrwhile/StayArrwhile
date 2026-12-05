// A small client for StayArrwhile's /api/v1, for the showcase seed and shots:
// a signed-in session (cookie) and the Origin header the API asks for.
'use strict'

class Api {
  constructor(base) {
    this.base = base.replace(/\/$/, '')
    this.cookie = ''
  }
  async call(method, path, body, { ok = true } = {}) {
    const headers = { Origin: this.base, Accept: 'application/json' }
    if (body !== undefined) headers['Content-Type'] = 'application/json'
    if (this.cookie) headers.Cookie = this.cookie
    const res = await fetch(this.base + '/api/v1' + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
    const set = res.headers.getSetCookie?.() ?? []
    if (set.length) {
      const jar = new Map(this.cookie.split('; ').filter(Boolean).map((c) => c.split('=', 2)))
      for (const c of set) {
        const [kv] = c.split(';')
        const i = kv.indexOf('=')
        jar.set(kv.slice(0, i), kv.slice(i + 1))
      }
      this.cookie = [...jar].map(([k, v]) => `${k}=${v}`).join('; ')
    }
    const text = await res.text()
    if (ok && !res.ok) throw new Error(`${method} ${path}: ${res.status} ${text.slice(0, 300)}`)
    let data = null
    try {
      data = text ? JSON.parse(text) : null
    } catch {
      data = text
    }
    return ok ? data : { status: res.status, data }
  }
  get(p) {
    return this.call('GET', p)
  }
  post(p, b) {
    return this.call('POST', p, b ?? {})
  }
  put(p, b) {
    return this.call('PUT', p, b ?? {})
  }
  patch(p, b) {
    return this.call('PATCH', p, b ?? {})
  }
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
async function until(what, fn, { timeout = 60_000, every = 500 } = {}) {
  const end = Date.now() + timeout
  let last
  for (;;) {
    try {
      const v = await fn()
      if (v) return v
    } catch (err) {
      last = err
    }
    if (Date.now() > end) throw new Error(`timed out waiting for ${what}${last ? `: ${last.message}` : ''}`)
    await sleep(every)
  }
}

module.exports = { Api, sleep, until }
