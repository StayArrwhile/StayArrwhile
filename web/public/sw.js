// StayArrwhile service worker: makes the app installable and keeps a
// friendly page for when the server can't be reached. It never caches the
// API (everything there is live, and some of it is private), only the app
// shell and its icons.
// v2 (v0.2.0): the Popcorn Galleon replaced the gauge icons; a new name drops the
// old cache, so installed apps fetch the new icons.
// v3 (v0.3.0): the new shell (top bar, The bridge); a new name drops the old
// cache, so an installed app doesn't open on the old one when offline.
const SHELL = 'stayarr-shell-v3'
const BASE = new URL('./', self.location.href).pathname
const PRECACHE = [BASE, BASE + 'favicon.svg', BASE + 'icons/icon-192.png', BASE + 'manifest.webmanifest']

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches
      .open(SHELL)
      .then((c) => c.addAll(PRECACHE))
      .catch(() => undefined)
      .then(() => self.skipWaiting()),
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== SHELL).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  )
})

self.addEventListener('fetch', (event) => {
  const req = event.request
  if (req.method !== 'GET') return
  const url = new URL(req.url)
  if (url.origin !== self.location.origin) return
  const path = url.pathname.slice(BASE.length - 1)
  if (path.startsWith('/api/') || path.startsWith('/feeds/') || path.includes('/api/v3/')) return
  if (req.mode === 'navigate') {
    // Pages: always the network (the server decides about sign-in); the
    // cached shell only when the server is unreachable.
    event.respondWith(fetch(req).catch(() => caches.match(BASE).then((r) => r || Response.error())))
    return
  }
  if (path.startsWith('/assets/') || path.startsWith('/icons/')) {
    // Hashed assets and icons: cache first.
    event.respondWith(
      caches.match(req).then(
        (hit) =>
          hit ||
          fetch(req).then((res) => {
            if (res.ok) {
              const copy = res.clone()
              void caches.open(SHELL).then((c) => c.put(req, copy))
            }
            return res
          }),
      ),
    )
  }
})
