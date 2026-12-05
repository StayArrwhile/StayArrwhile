import { describe, expect, it } from 'vitest'
import { SHAPES } from './posterShapes'

const pct = (v: unknown) => Number(String(v).replace('%', ''))

describe('placeholder shapes (item 75)', () => {
  it('stay inside the art box, so nothing reads as the background of the words under it', () => {
    for (const [shape, list] of Object.entries(SHAPES)) {
      for (const [i, s] of list.entries()) {
        const where = `${shape} ${i}`
        expect(pct(s.top), where).toBeGreaterThanOrEqual(0)
        expect(pct(s.left), where).toBeGreaterThanOrEqual(0)
        expect(pct(s.top) + pct(s.height), `${where}: bottom`).toBeLessThanOrEqual(100)
        expect(pct(s.left) + pct(s.width), `${where}: right`).toBeLessThanOrEqual(100)
      }
    }
  })

  it('keep a circle round on each card shape', () => {
    // width × the box's width = height × the box's height, for a 50% radius.
    const ratio = { poster: 2 / 3, square: 1, still: 16 / 9 }
    for (const [shape, list] of Object.entries(SHAPES)) {
      for (const s of list.filter((x) => x.borderRadius === '50%')) {
        expect(pct(s.width) / pct(s.height), shape).toBeCloseTo(1 / ratio[shape as keyof typeof ratio], 1)
      }
    }
  })
})
