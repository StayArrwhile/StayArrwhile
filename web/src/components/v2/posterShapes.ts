import type { CSSProperties } from 'react'

export type CardShape = 'poster' | 'square' | 'still'

/**
 * Placeholder art (CSS geometry) for a title without a picture, one set per
 * card shape. Every shape stays inside the art box (v0.4.0, item 75): the
 * fourth one used to be a circle 170% wide that reached below the box.
 * It was clipped on screen, but axe read it as the background of the words
 * under the card (1.59:1). Heights are explicit, in % of the box, so a
 * circle keeps its shape: on a 2:3 poster a circle 62% wide is 41.3% high.
 */
export const SHAPES: Record<CardShape, CSSProperties[]> = {
  poster: [
    { width: '62%', height: '41.3%', borderRadius: '50%', top: '10%', left: '19%' },
    { width: '100%', height: '43%', borderRadius: '999px 999px 0 0', top: '30%', left: '0' },
    { width: '70%', height: '46.7%', borderRadius: '50%', top: '8%', left: '15%' },
    { width: '100%', height: '58%', borderRadius: '50% 50% 0 0 / 60% 60% 0 0', top: '42%', left: '0' },
  ],
  square: [
    { width: '62%', height: '62%', borderRadius: '50%', top: '10%', left: '19%' },
    { width: '100%', height: '50%', borderRadius: '999px 999px 0 0', top: '30%', left: '0' },
    { width: '70%', height: '70%', borderRadius: '50%', top: '8%', left: '15%' },
    { width: '100%', height: '58%', borderRadius: '50% 50% 0 0 / 60% 60% 0 0', top: '42%', left: '0' },
  ],
  // 16:9: a circle 40% wide is 71% high.
  still: [
    { width: '40%', height: '71%', borderRadius: '50%', top: '14%', left: '30%' },
    { width: '100%', height: '55%', borderRadius: '999px 999px 0 0', top: '45%', left: '0' },
    { width: '45%', height: '80%', borderRadius: '50%', top: '10%', left: '27.5%' },
    { width: '100%', height: '58%', borderRadius: '50% 50% 0 0 / 60% 60% 0 0', top: '42%', left: '0' },
  ],
}
