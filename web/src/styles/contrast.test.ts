import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

// Phase 9 accessibility audit: the contrast of every token pair the UI
// uses (DESIGN-SYSTEM §5: 4.5:1 for text, the small mono labels included).
// axe checks what each route renders; this checks the palette itself,
// including the accent choices and the tinted surfaces.

const css = readFileSync(join(__dirname, 'tokens.css'), 'utf8')

function block(selector: string): Record<string, string> {
  const i = css.indexOf(selector + ' {')
  if (i < 0) throw new Error(`no ${selector} block in tokens.css`)
  const body = css.slice(i, css.indexOf('}', i))
  const out: Record<string, string> = {}
  for (const m of body.matchAll(/--([a-z0-9-]+):\s*([^;]+);/g)) out[m[1]!] = m[2]!.trim()
  return out
}

const root = block(':root')

type RGBA = [number, number, number, number]

function parse(v: string): RGBA {
  const hex = /^#([0-9a-f]{6})$/i.exec(v)
  if (hex) {
    const n = parseInt(hex[1]!, 16)
    return [(n >> 16) & 255, (n >> 8) & 255, n & 255, 1]
  }
  const rgba = /^rgba?\(([^)]+)\)$/.exec(v)
  if (rgba) {
    const p = rgba[1]!.split(',').map((x) => parseFloat(x))
    return [p[0]!, p[1]!, p[2]!, p[3] ?? 1]
  }
  throw new Error(`can't read colour ${v}`)
}

/** a over b (alpha compositing onto an opaque surface). */
function over(a: RGBA, b: RGBA): RGBA {
  return [
    a[0] * a[3] + b[0] * (1 - a[3]),
    a[1] * a[3] + b[1] * (1 - a[3]),
    a[2] * a[3] + b[2] * (1 - a[3]),
    1,
  ]
}

/** CSS color-mix(in srgb, a p%, b). */
function mix(a: RGBA, p: number, b: RGBA): RGBA {
  return [a[0] * p + b[0] * (1 - p), a[1] * p + b[1] * (1 - p), a[2] * p + b[2] * (1 - p), 1]
}

function luminance([r, g, b]: RGBA): number {
  const ch = (c: number) => {
    const s = c / 255
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  }
  return 0.2126 * ch(r) + 0.7152 * ch(g) + 0.0722 * ch(b)
}

export function contrast(fg: RGBA, bg: RGBA): number {
  const a = luminance(fg)
  const b = luminance(bg)
  return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)
}

const tok = (name: string, set = root) => parse(set[name] ?? root[name]!)

/** Every surface text sits on. Translucent ones are composited the way the UI stacks them. */
function surfaces(set = root): Record<string, RGBA> {
  const panel = tok('panel', set)
  return {
    bg: tok('bg', set),
    sidebar: tok('sidebar', set),
    panel,
    'panel-active': tok('panel-active', set),
    'dial-face': tok('dial-face', set),
    hero: tok('hero', set),
    'hero-deep': tok('hero-deep', set),
    'glass over hero': over(tok('glass', set), tok('hero', set)),
    'glass over bg': over(tok('glass', set), tok('bg', set)),
    'warn-wash over panel': over(tok('warn-wash', set), panel),
    'warn 7% panel': mix(tok('warn', set), 0.07, panel),
    'error 7% panel': mix(tok('error', set), 0.07, panel),
    // Version 2 (v0.3.0): sheets, menus and preview cards.
    raised: tok('raised', set),
  }
}

/** Text tokens and the surfaces each is used on. */
const textOn: Record<string, string[] | 'all'> = {
  text: 'all',
  'text-2': 'all',
  muted: 'all',
  teal: 'all',
  ok: 'all',
  warn: 'all',
  'error-text': 'all',
  brass: 'all',
  'brass-light': 'all',
}

describe('token contrast (WCAG 1.4.3, 4.5:1)', () => {
  for (const accent of ['', "[data-accent='teal']", "[data-accent='signal']", "[data-accent='mint']"]) {
    const set = accent ? { ...root, ...block(`:root${accent}`) } : root
    const label = accent || 'brass (house)'
    it(`every text token on every surface · accent ${label}`, () => {
      const fails: string[] = []
      for (const [fg, on] of Object.entries(textOn)) {
        const s = surfaces(set)
        for (const [name, bg] of Object.entries(s)) {
          if (on !== 'all' && !on.includes(name)) continue
          const c = contrast(tok(fg, set), bg)
          if (c < 4.5) fails.push(`${fg} on ${name}: ${c.toFixed(2)}`)
        }
      }
      expect(fails).toEqual([])
    })
    it(`brass-ink on the primary button · accent ${label}`, () => {
      for (const b of ['brass', 'brass-light']) {
        expect(contrast(tok('brass-ink', set), tok(b, set)), b).toBeGreaterThanOrEqual(4.5)
      }
    })
    it(`Play stays cream and distinct from Add · accent ${label}`, () => {
      // v0.2.6 (field notes 53): play-ink on every Play state, and the
      // cream far from the accent fill, under every accent.
      for (const b of ['play', 'play-light', 'play-press']) {
        expect(contrast(tok('play-ink', set), tok(b, set)), b).toBeGreaterThanOrEqual(4.5)
      }
      const [r1, g1, b1] = tok('play', set)
      const [r2, g2, b2] = tok('brass', set)
      expect(Math.hypot(r1 - r2, g1 - g2, b1 - b2)).toBeGreaterThan(80)
    })
  }

  it('error (not error-text) is never used for text', () => {
    // --error is for borders, fills and dials; it is under 4.5:1 on some
    // surfaces, so text uses --error-text. Scan the source to keep it so.
    const offenders: string[] = []
    const walk = (dir: string) => {
      for (const f of readdirSync(dir)) {
        const p = join(dir, f)
        if (statSync(p).isDirectory()) walk(p)
        else if (/\.(tsx|ts)$/.test(f) && !f.endsWith('.test.ts')) {
          const src = readFileSync(p, 'utf8')
          if (/\btext-error\b(?!-)/.test(src) || /color:\s*['"]?var\(--error\)/.test(src)) offenders.push(p)
        }
      }
    }
    walk(join(__dirname, '..'))
    expect(offenders).toEqual([])
  })
})

// Version 2 (F25, v0.3.0): text on artwork. The fixture's art is flat
// colour and real backdrops aren't, so this checks the worst case: each
// scrim composited over pure white artwork.
describe('scrims over white artwork (WCAG 1.4.3)', () => {
  const white: RGBA = [255, 255, 255, 1]
  const under = (alpha: number): RGBA => over([10, 15, 14, alpha], white)
  const strong = over(tok('scrim-strong'), white)

  it('the strong scrim gives every text and status colour 4.5:1', () => {
    const fails: string[] = []
    for (const accent of ['', "[data-accent='teal']", "[data-accent='signal']", "[data-accent='mint']"]) {
      const set = accent ? { ...root, ...block(`:root${accent}`) } : root
      for (const fg of ['text', 'text-2', 'teal', 'ok', 'warn', 'error-text', 'brass', 'brass-light']) {
        const c = contrast(tok(fg, set), strong)
        if (c < 4.5) fails.push(`${fg} on scrim-strong over white${accent}: ${c.toFixed(2)}`)
      }
    }
    expect(fails).toEqual([])
    // The numbers the tokens file quotes.
    expect(contrast(tok('text'), strong)).toBeGreaterThan(9)
    expect(contrast(tok('text-2'), strong)).toBeGreaterThan(6)
  })

  it('muted never sits on artwork', () => {
    // 3.9:1 even on the strong scrim: labels on artwork use text-2.
    expect(contrast(tok('muted'), strong)).toBeLessThan(4.5)
    const offenders: string[] = []
    const walk = (dir: string) => {
      for (const f of readdirSync(dir)) {
        const p = join(dir, f)
        if (statSync(p).isDirectory()) walk(p)
        else if (/\.tsx$/.test(f) && !/\.(test|stories)\./.test(f)) {
          const src = readFileSync(p, 'utf8')
          if (/bg-scrim-(strong|soft)[^"'`]*text-muted|text-muted[^"'`]*bg-scrim-(strong|soft)/.test(src)) {
            offenders.push(p)
          }
        }
      }
    }
    walk(join(__dirname, '..'))
    expect(offenders).toEqual([])
  })

  it('the soft scrim is for display titles only (3:1), and nothing small uses it', () => {
    const soft = over(tok('scrim-soft'), white)
    expect(contrast(tok('text'), soft)).toBeGreaterThanOrEqual(3)
    expect(contrast(tok('text'), soft)).toBeLessThan(4.5)
    // No component puts words on it: chips, badges and buttons on artwork
    // all use the strong scrim.
    const users: string[] = []
    const walk = (dir: string) => {
      for (const f of readdirSync(dir)) {
        const p = join(dir, f)
        if (statSync(p).isDirectory()) walk(p)
        else if (/\.tsx$/.test(f) && !f.includes('.test.') && /bg-scrim-soft/.test(readFileSync(p, 'utf8'))) {
          users.push(p)
        }
      }
    }
    walk(join(__dirname, '..'))
    expect(users).toEqual([])
  })

  /** A linear gradient token's alpha at x (0 to 1), from its colour stops. */
  const alphaAt = (name: string, x: number): number => {
    const stops = [
      ...root[name]!.matchAll(/(var\(--scrim-strong\)|var\(--bg\)|rgba?\([^)]*\))\s+(\d+)%/g),
    ].map((m) => ({
      a: m[1] === 'var(--scrim-strong)' ? tok('scrim-strong')[3] : m[1] === 'var(--bg)' ? 1 : parse(m[1]!)[3],
      at: Number(m[2]) / 100,
    }))
    expect(stops.length, `${name} stops`).toBeGreaterThan(1)
    for (let i = 1; i < stops.length; i++) {
      const [p0, p1] = [stops[i - 1]!, stops[i]!]
      if (x <= p1.at) return x <= p0.at ? p0.a : p0.a + ((x - p0.at) / (p1.at - p0.at)) * (p1.a - p0.a)
    }
    return stops.at(-1)!.a
  }

  it("the side scrim keeps a hero's words at 4.5:1 across the 52% they keep to", () => {
    // Hero's words box is the left 52% from 900 px (components/v2/Hero.tsx).
    const hero = readFileSync(join(__dirname, '..', 'components', 'v2', 'Hero.tsx'), 'utf8')
    expect(hero).toContain('wide:w-[min(560px,calc(52%-var(--gut)))]')
    for (const x of [0, 0.2, 0.44, 0.5, 0.52]) {
      const bg = under(alphaAt('scrim-left', x))
      expect(contrast(tok('text'), bg), `text at ${x * 100}%`).toBeGreaterThanOrEqual(4.5)
    }
  })

  it('the bar scrim keeps the top bar readable over a hero', () => {
    // The bar's words sit in the top 62% of the band (64 of 92 px).
    for (const y of [0, 0.3, 0.6]) {
      const bg = under(alphaAt('scrim-bar', y))
      for (const fg of ['text', 'text-2', 'brass']) {
        expect(contrast(tok(fg), bg), `${fg} at ${y * 100}%`).toBeGreaterThanOrEqual(4.5)
      }
    }
  })

  it('the rising scrim holds a title (large type, 3:1) where it stands', () => {
    // Below 900 px the title starts no higher than half way up the hero.
    for (const y of [0.5, 0.58, 0.8, 1]) {
      const bg = under(alphaAt('scrim-up', y))
      expect(contrast(tok('text'), bg), `title at ${y * 100}%`).toBeGreaterThanOrEqual(3)
    }
  })
})
