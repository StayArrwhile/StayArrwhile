/** The gap between the bar's links (gap-1). */
export const linkGap = 4

/**
 * How many of the links fit in the nav's width, leaving room for More
 * when some don't (v0.4.0, item 73: between about 860 and 1300 px the last
 * links ran under Search). widths are the links' own widths, more the More
 * button's.
 */
export function linksThatFit(widths: number[], more: number, avail: number): number {
  const span = (n: number) => widths.slice(0, n).reduce((a, b) => a + b, 0) + linkGap * Math.max(n - 1, 0)
  if (span(widths.length) <= avail) return widths.length
  let n = widths.length - 1
  while (n > 0 && span(n) + linkGap + more > avail) n--
  return n
}
