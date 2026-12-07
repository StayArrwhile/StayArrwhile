/* F25 proposal · fills the mock screens and runs the motion demo.
   All titles and people are the invented ones from docs/design/fixtures.md.
   Artwork is CSS geometry: there are no images. */
(function () {
  'use strict'

  // key: [title, year, kind, colour 1, colour 2, shape]
  var TITLES = {
    north: ['Northlight', '2024', 'Film', '#4fa07a', '#0f2f2a', 'sun'],
    undertow: ['Undertow', '2025', 'Series', '#c2408a', '#2a1a5e', 'half'],
    glass: ['Glass Harbour', '2025', 'Film', '#7a4cc0', '#1b1c52', 'disc'],
    copper: ['Copper Moon', '2026', 'Film', '#c9772e', '#3a1a0e', 'disc'],
    paper: ['Paper Planets', '2025', 'Series', '#3c7bd6', '#14204d', 'ring'],
    bright: ['Brightwater', '2026', 'Album', '#2fb5a3', '#0c3b3a', 'bars'],
    ferry: ['Ferryman', '2025', 'Film', '#56707f', '#141d24', 'block'],
    eleven: ['Eleven Bells', '2022', 'Series', '#d2a531', '#3d2a07', 'bars'],
    kestrel: ['Kestrel', '2024', 'Film', '#b5533c', '#2a0f0c', 'sun'],
    salt: ['Saltwater Kings', '2024', 'Series', '#2a8fb5', '#0b2a3d', 'half'],
    moth: ['Moth & Lantern', '2026', 'Album', '#8a6fd0', '#1f1640', 'ring'],
    quiet: ['The Quiet Year', '2023', 'Film', '#7d8a5a', '#20261a', 'block'],
    static: ['The Long Static', '2021', 'Film', '#8c8c96', '#1c1c24', 'bars'],
    fathom: ['Fathom', '2026', 'Film', '#1f5fa8', '#081a33', 'disc'],
    orbit: ['Low Orbit', '2026', 'Series', '#4a4fb8', '#0d0f2e', 'ring'],
    wren: ['Wren', '2025', 'Film', '#b08a4f', '#2b1f0e', 'half'],
    halcyon: ['Halcyon Road', '2026', 'Film', '#e07a4a', '#40170d', 'sun'],
    marsh: ['Saltmarsh', '2026', 'Film', '#5e9a6a', '#12261a', 'half'],
    thunder: ['Little Thunder', '2024', 'Film', '#e3b23c', '#5a2a0a', 'disc'],
    kite: ['Kite Season', '2025', 'Film', '#48b0d9', '#123247', 'block'],
    signal: ['Signal Fires', '2023', 'Series', '#d9622b', '#2b0f08', 'sun'],
  }
  var SYMBOL = { ok: '●', teal: '◐', warn: '▲', idle: '○', err: '✕' }

  var ICONS = {
    home: '<path d="M3 10.5 12 3l9 7.5"/><path d="M5 9.5V20h14V9.5"/>',
    discover: '<path d="M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8z"/><path d="M19 15v4M17 17h4"/>',
    library: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 9h18M8 5l-2 4M13 5l-2 4M18 5l-2 4"/>',
    activity: '<path d="M3 12h4l3-7 4 14 3-7h4"/>',
    more: '<circle cx="5" cy="12" r="1.2"/><circle cx="12" cy="12" r="1.2"/><circle cx="19" cy="12" r="1.2"/>',
    inbox: '<path d="M3 13l3-8h12l3 8v6H3z"/><path d="M3 13h5l1 3h6l1-3h5"/>',
    calendar: '<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M3 10h18M8 3v4M16 3v4"/>',
    search: '<circle cx="11" cy="11" r="6.5"/><path d="M16 16l5 5"/>',
    gear: '<circle cx="12" cy="12" r="3"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M19 5l-2 2M7 17l-2 2"/>',
    helm: '<circle cx="12" cy="12" r="6.5"/><circle cx="12" cy="12" r="1.8"/><path d="M12 2v8.2M12 13.8V22M2 12h8.2M13.8 12H22M4.9 4.9l5.8 5.8M13.3 13.3l5.8 5.8M19.1 4.9l-5.8 5.8M10.7 13.3l-5.8 5.8"/>',
    play: '<path d="M7 4.5v15l12-7.5z" fill="currentColor" stroke="none"/>',
    back: '<path d="M14 6l-6 6 6 6"/>',
    next: '<path d="M10 6l6 6-6 6"/>',
    down: '<path d="M6 10l6 6 6-6"/>',
    copy: '<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3"/>',
    pause: '<path d="M8 5v14M16 5v14"/>',
    radar: '<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="4"/><path d="M12 12l6-6"/>',
    sliders: '<path d="M4 7h10M18 7h2M4 17h2M10 17h10"/><circle cx="16" cy="7" r="2"/><circle cx="8" cy="17" r="2"/>',
    server: '<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/>',
    link: '<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>',
    bell: '<path d="M6 16V11a6 6 0 0 1 12 0v5l2 2H4z"/><path d="M10 21h4"/>',
    users: '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20a6.5 6.5 0 0 1 13 0"/><path d="M16 5a3.5 3.5 0 0 1 0 7M18 14.5a6.5 6.5 0 0 1 3.5 5.5"/>',
    folder: '<path d="M3 6h7l2 2h9v11H3z"/>',
  }

  function el(tag, cls, html) {
    var n = document.createElement(tag)
    if (cls) n.className = cls
    if (html != null) n.innerHTML = html
    return n
  }

  function paintArt(node, key, withTitle) {
    var t = TITLES[key]
    if (!t) return
    node.style.setProperty('--c1', t[3])
    node.style.setProperty('--c2', t[4])
    node.dataset.shape = t[5]
    if (withTitle !== false && !node.querySelector('b')) node.appendChild(el('b', '', t[0]))
  }

  function seg(node) {
    var pct = Number(node.dataset.pct || 0)
    var on = Math.round(pct / 5)
    var out = ''
    for (var i = 0; i < 20; i++) out += '<i' + (i < on ? ' class="on"' : '') + '></i>'
    node.innerHTML = out
    node.setAttribute('role', 'img')
    node.setAttribute('aria-label', pct + ' percent')
  }

  // data-posters="key|tone|badge|meta|pct; key|…"
  function rail(node) {
    var size = node.dataset.size === 'sm' ? ' sm' : ''
    var shape = node.dataset.card === 'still' ? 'still' : 'poster' + size
    node.dataset.posters.split(';').forEach(function (raw) {
      var f = raw.trim().split('|')
      var t = TITLES[f[0]]
      if (!t) return
      var card = el('div', shape + (f[5] ? ' ' + f[5] : ''))
      var art = el('span', 'art')
      paintArt(art, f[0])
      if (f[1]) art.appendChild(el('span', 'badge tone-' + f[1], '<span aria-hidden="true">' + SYMBOL[f[1]] + '</span> ' + f[2]))
      if (f[4]) {
        var bar = el('span', 'seg bar')
        bar.dataset.pct = f[4]
        seg(bar)
        art.appendChild(bar)
      }
      card.appendChild(art)
      if (node.dataset.captions !== 'off') {
        card.appendChild(el('span', 'cap', node.dataset.card === 'still' && f[6] ? f[6] : t[0]))
        card.appendChild(el('span', 'meta', f[3] || t[1] + ' · ' + t[2]))
      }
      node.appendChild(card)
    })
  }

  function hydrate(root) {
    root.querySelectorAll('[data-posters]').forEach(rail)
    root.querySelectorAll('[data-art]').forEach(function (n) { paintArt(n, n.dataset.art, n.dataset.title !== 'off') })
    root.querySelectorAll('.seg[data-pct]:not(.bar)').forEach(seg)
    root.querySelectorAll('.spark[data-v]').forEach(function (n) {
      n.innerHTML = n.dataset.v.split(',').map(function (v) { return '<i style="height:' + Math.max(8, Number(v) * 10) + '%"></i>' }).join('')
    })
    root.querySelectorAll('i[data-ic]').forEach(function (n) {
      var svg = '<svg class="ic" viewBox="0 0 24 24" aria-hidden="true">' + (ICONS[n.dataset.ic] || '') + '</svg>'
      n.outerHTML = svg
    })
    root.querySelectorAll('.face[data-n]').forEach(function (n) {
      var name = n.dataset.n
      var h = 0
      for (var i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) % 360
      n.style.setProperty('--c1', 'hsl(' + h + ' 38% 46%)')
      n.style.setProperty('--c2', 'hsl(' + ((h + 40) % 360) + ' 42% 22%)')
      n.textContent = name.split(' ').map(function (p) { return p[0] }).join('').slice(0, 2)
      n.setAttribute('aria-hidden', 'true')
    })
  }

  // Each mock frame is drawn at its real width (1280 or 390) and zoomed to fit.
  function fit() {
    document.querySelectorAll('.stage').forEach(function (stage) {
      var frame = stage.querySelector('.frame')
      if (!frame) return
      var w = frame.classList.contains('phone') ? 390 : 1280
      var z = Math.min(1, stage.clientWidth / (w + 2))
      // On a narrow screen a 1280 px mock would be unreadable: hold it at half size and let it scroll.
      if (w === 1280) z = Math.max(z, 0.5)
      frame.style.zoom = z
    })
  }

  // ---- motion demo -------------------------------------------------
  function motionOff() {
    return document.documentElement.dataset.motion === 'off' || window.matchMedia('(prefers-reduced-motion: reduce)').matches
  }
  function transition(change) {
    if (document.startViewTransition && !motionOff()) return document.startViewTransition(change)
    change()
    return null
  }

  function demo() {
    var vt = document.getElementById('vt')
    if (!vt) return
    var big = document.getElementById('vt-poster')
    var title = document.getElementById('vt-title')
    var meta = document.getElementById('vt-meta')
    var backdrop = document.getElementById('vt-backdrop')
    var back = document.getElementById('vt-back')
    var origin = null
    var BACKDROPS = { north: 'bd-north', glass: 'bd-harbour', undertow: 'bd-undertow', signal: 'bd-signal', kestrel: 'bd-signal' }

    vt.querySelectorAll('.vt-row .poster').forEach(function (p) {
      p.addEventListener('click', function () {
        var key = p.dataset.key
        var t = TITLES[key]
        origin = p
        var art = p.querySelector('.art')
        art.style.viewTransitionName = 'vt-poster'
        transition(function () {
          art.style.viewTransitionName = ''
          big.innerHTML = ''
          paintArt(big, key)
          big.style.viewTransitionName = 'vt-poster'
          title.textContent = t[0]
          meta.textContent = t[1] + ' · ' + t[2]
          backdrop.className = 'backdrop pan ' + (BACKDROPS[key] || 'bd-harbour')
          vt.dataset.view = 'detail'
        })
        back.focus({ preventScroll: true })
      })
    })
    back.addEventListener('click', function () {
      var art = origin && origin.querySelector('.art')
      var tr = transition(function () {
        big.style.viewTransitionName = ''
        if (art) art.style.viewTransitionName = 'vt-poster'
        vt.dataset.view = 'row'
      })
      var done = function () { if (art) art.style.viewTransitionName = '' }
      if (tr && tr.finished) tr.finished.then(done, done)
      else done()
      if (origin) origin.focus({ preventScroll: true })
    })

    var sk = document.getElementById('sk')
    var again = document.getElementById('sk-again')
    if (sk && again) {
      again.addEventListener('click', function () {
        sk.dataset.state = 'loading'
        window.setTimeout(function () { sk.dataset.state = 'loaded' }, 1500)
      })
    }

    var sw = document.getElementById('motion-switch')
    var say = document.getElementById('motion-say')
    if (sw) {
      sw.addEventListener('change', function () {
        document.documentElement.dataset.motion = sw.checked ? 'off' : 'on'
        if (say) say.textContent = sw.checked ? 'Motion is off: everything below changes at once and the hero holds still.' : 'Motion is on.'
      })
    }
    if (say && !document.startViewTransition) {
      say.textContent = 'This browser has no View Transitions, so the poster demo cuts instead of moving. The app would do the same.'
    }
  }

  document.addEventListener('DOMContentLoaded', function () {
    hydrate(document)
    fit()
    demo()
    if (window.ResizeObserver) new ResizeObserver(fit).observe(document.body)
    else window.addEventListener('resize', fit)
  })
})()
