import { render, screen } from '@testing-library/react'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { WORDMARK } from './brand.gen'
import { BrandLockup, Logo, Wordmark } from './Wordmark'

// F28: the sofa on its wave, the lowercase Fraunces wordmark with a brass italic
// "arr" and an anchor for the i, and "Drop anchor. Stay a while."
describe('Wordmark (F28)', () => {
  it('reads as one word, "StayArrwhile", not as its letters', () => {
    render(<Wordmark />)
    const img = screen.getByRole('img', { name: 'StayArrwhile' })
    expect(img.tagName.toLowerCase()).toBe('svg')
    // outlines, not text: a screen reader never meets "stay arr wh…le"
    expect(img.querySelector('text')).toBeNull()
    expect(img.textContent).toBe('')
  })

  it('draws the name in the text colour, and "arr" and the anchor-i in house brass', () => {
    const { container } = render(<Wordmark />)
    const fills = [...container.querySelectorAll('path')].map((p) => p.getAttribute('fill'))
    expect(fills).toEqual(['currentColor', 'var(--brass-house)'])
  })

  it('sizes from its font size, keeping its proportions', () => {
    const { container } = render(<Wordmark size={20} />)
    const svg = container.querySelector('svg')!
    const h = Number(svg.getAttribute('height'))
    const w = Number(svg.getAttribute('width'))
    expect(h).toBeGreaterThan(18)
    expect(h).toBeLessThan(21)
    expect(w / h).toBeGreaterThan(5.5)
    expect(w / h).toBeLessThan(6.5)
  })
})

describe('Logo (F28)', () => {
  it('is the sofa on its wave, decorative, drawn in tokens', () => {
    const { container } = render(<Logo />)
    const svg = container.querySelector('svg')!
    expect(svg.getAttribute('aria-hidden')).toBe('true')
    const strokes = [...svg.querySelectorAll('[stroke]')].map((e) => e.getAttribute('stroke'))
    expect(strokes).toContain('var(--text)')
    expect(strokes).toContain('var(--teal)')
    expect(svg.outerHTML).not.toMatch(/#[0-9a-f]{3,6}\b/i)
  })

  it('keeps its lines visible when small', () => {
    const small = render(<Logo height={16} />).container.querySelector('path')!
    const large = render(<Logo height={96} />).container.querySelector('path')!
    expect(Number(small.getAttribute('stroke-width'))).toBeGreaterThan(
      Number(large.getAttribute('stroke-width')),
    )
  })
})

describe('BrandLockup (F28)', () => {
  it('stacks the sofa, the name and the tagline', () => {
    render(<BrandLockup tagline />)
    expect(screen.getByRole('img', { name: 'StayArrwhile' })).toBeInTheDocument()
    expect(screen.getByText('Drop anchor. Stay a while.')).toBeInTheDocument()
  })

  it('leaves the tagline out unless asked', () => {
    render(<BrandLockup />)
    expect(screen.getByRole('img', { name: 'StayArrwhile' })).toBeInTheDocument()
    expect(screen.queryByText('Drop anchor. Stay a while.')).toBeNull()
  })
})

describe('brand.gen.ts (F28)', () => {
  it('draws the same wordmark as the brand master', () => {
    const svg = readFileSync(join(__dirname, '../../../../docs/brand/stayarrwhile-wordmark.svg'), 'utf8')
    const paths = [...svg.matchAll(/<path fill="[^"]+" d="([^"]+)"/g)].map((m) => m[1])
    // if this fails: node docs/brand/masters.cjs, then prettier on brand.gen.ts
    expect(paths).toEqual([WORDMARK.text, WORDMARK.brass])
  })
})

describe('brand tokens (F28)', () => {
  it('drops the Popcorn Galleon colours: red stays only as a status colour', () => {
    const css = readFileSync(join(__dirname, '../../styles/tokens.css'), 'utf8')
    expect(css).not.toMatch(/--brand-(red|popcorn|popcorn-shade|sail-shade)\b/)
  })
})
