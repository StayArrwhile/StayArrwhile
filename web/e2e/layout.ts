import type { Page } from '@playwright/test'

/**
 * v0.2.4 (the phone pass): the layout checks the phone guards run on every
 * route. Measured in the page, on what a person can see and press:
 *
 * - overflow: the document is wider than the screen (it scrolls sideways);
 * - overlaps: two visible controls cover each other;
 * - small: a control smaller than the target size (44 px on a phone);
 * - close: two controls side by side with less than 8 px between them
 *   (joined segments, 2 px apart or less like a segmented switch's hairline,
 *   read as one control and are allowed).
 *
 * Documented exceptions (docs/DESIGN-SYSTEM.md §8, "Phone layout"):
 * - a link inside a sentence (WCAG 2.5.8's inline exception);
 * - a control wrapped in a <label> counts the label's box (a checkbox's
 *   whole row is its target);
 * - anything marked data-target-exempt="<reason>" (the reason is reported);
 * - a button marked data-overlay="card" may sit on its own card's link
 *   (Search on a wanted poster): it is on top, so a tap is never ambiguous;
 * - controls hidden until focused (the skip link) and controls scrolled out
 *   of a carousel's window are not measured.
 */
export interface LayoutReport {
  width: number
  scrollWidth: number
  overflow: string[]
  overlaps: string[]
  small: string[]
  close: string[]
}

export async function layoutProblems(page: Page, minTarget = 44): Promise<LayoutReport> {
  return page.evaluate((min) => {
    const vw = document.documentElement.clientWidth
    const vh = window.innerHeight
    const sel =
      'a[href], button, input:not([type=hidden]), select, textarea, summary, [role=button], [role=switch], [role=tab], [role=checkbox], [role=radio], [role=slider], [role=link], [role=menuitem], [role=option]'
    const describe = (el: Element) => {
      const name =
        el.getAttribute('aria-label') ||
        (el as HTMLElement).innerText?.trim().replace(/\s+/g, ' ').slice(0, 40) ||
        el.getAttribute('title') ||
        el.getAttribute('name') ||
        ''
      return `${el.tagName.toLowerCase()}${el.id ? '#' + el.id : ''} "${name}"`
    }
    type Box = { l: number; t: number; r: number; b: number }
    // The part of an element its scrolling or clipping ancestors leave visible.
    const visibleBox = (el: Element): Box | null => {
      const r = el.getBoundingClientRect()
      let box: Box = { l: r.left, t: r.top, r: r.right, b: r.bottom }
      for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
        const cs = getComputedStyle(p)
        if (cs.overflowX !== 'visible' || cs.overflowY !== 'visible') {
          const pr = p.getBoundingClientRect()
          box = {
            l: Math.max(box.l, pr.left),
            t: Math.max(box.t, pr.top),
            r: Math.min(box.r, pr.right),
            b: Math.min(box.b, pr.bottom),
          }
        }
        if (cs.position === 'fixed') break
      }
      return box.r - box.l > 1 && box.b - box.t > 1 ? box : null
    }
    const isFixed = (el: Element) => {
      for (let p: Element | null = el; p; p = p.parentElement) {
        const pos = getComputedStyle(p).position
        if (pos === 'fixed' || pos === 'sticky') return true
      }
      return false
    }
    const shown = (el: Element) => {
      const cs = getComputedStyle(el)
      if (cs.visibility === 'hidden' || cs.display === 'none' || Number(cs.opacity) === 0) return false
      // Clipped away until focused (the skip link's sr-only pattern).
      if (/^rect\(0(px)?,? 0(px)?,? 0(px)?,? 0(px)?\)$/.test(cs.clip)) return false
      if (el.closest('[aria-hidden=true], [inert]')) return false
      const r = el.getBoundingClientRect()
      // The sr-only pattern (1 px, clipped): not something you can see or press.
      return r.width > 2 && r.height > 2
    }
    const inSentence = (el: Element) => {
      if (el.tagName !== 'A') return false
      if (getComputedStyle(el).display !== 'inline') return false
      const parent = el.parentElement
      if (!parent) return false
      // Text of its own around it: the link is part of a sentence.
      const own = Array.from(parent.childNodes)
        .filter((n) => n !== el)
        .map((n) => n.textContent ?? '')
        .join('')
        .trim()
      return own.length > 0
    }
    const items: Array<{ el: Element; box: Box; fixed: boolean; target: Element }> = []
    for (const el of Array.from(document.querySelectorAll(sel))) {
      if (!shown(el)) continue
      if (
        (el as HTMLElement).closest('[role=listbox] [role=option], [role=listbox] [role=option] *') &&
        el.getAttribute('role') !== 'option'
      )
        continue
      // A control inside another control (a button in a link card) is the
      // outer one's business.
      const outer = el.parentElement?.closest(sel)
      if (outer && outer !== el && el.tagName !== 'INPUT') continue
      const label = el.closest('label')
      const target = label && (el.tagName === 'INPUT' || el.getAttribute('role') === 'switch') ? label : el
      const box = visibleBox(target)
      if (!box) continue
      items.push({ el, box, fixed: isFixed(el), target })
    }
    const small: string[] = []
    for (const it of items) {
      const exempt = it.el.closest('[data-target-exempt]')
      if (exempt || inSentence(it.el)) continue
      const r = it.target.getBoundingClientRect()
      // Measure the whole control, not the part a scroller shows (a carousel
      // card half off screen is still a full-size target).
      if (Math.round(r.width) < min || Math.round(r.height) < min) {
        small.push(`${describe(it.el)} is ${Math.round(r.width)}×${Math.round(r.height)}`)
      }
    }
    const overlaps: string[] = []
    const close: string[] = []
    for (let i = 0; i < items.length; i++) {
      for (let j = i + 1; j < items.length; j++) {
        const a = items[i]!
        const b = items[j]!
        if (a.fixed !== b.fixed) continue // content scrolls under the fixed bars by design
        if (a.target.contains(b.target) || b.target.contains(a.target)) continue
        const onCard = (x: Element, y: Element) =>
          x.getAttribute('data-overlay') === 'card' && !!x.parentElement?.contains(y)
        if (onCard(a.el, b.el) || onCard(b.el, a.el)) continue
        const w = Math.min(a.box.r, b.box.r) - Math.max(a.box.l, b.box.l)
        const h = Math.min(a.box.b, b.box.b) - Math.max(a.box.t, b.box.t)
        if (w > 1 && h > 1) {
          overlaps.push(`${describe(a.el)} overlaps ${describe(b.el)} (${Math.round(w)}×${Math.round(h)})`)
        } else if ((h > 1 && -w > 2.5 && -w < 7.5) || (w > 1 && -h > 2.5 && -h < 7.5)) {
          close.push(`${describe(a.el)} is ${Math.round(h > 1 ? -w : -h)} px from ${describe(b.el)}`)
        }
      }
    }
    const overflow: string[] = []
    const sw = document.documentElement.scrollWidth
    if (sw > vw) {
      // Name the widest culprits: elements that reach past the right edge.
      const culprits = Array.from(document.body.querySelectorAll('*'))
        .filter((el) => {
          const r = el.getBoundingClientRect()
          return r.right > vw + 1 && r.width > 0 && shown(el) && !el.closest('[data-scroll-x]')
        })
        .filter((el, _, all) => !all.some((o) => o !== el && o.contains(el)))
        .slice(0, 6)
        .map((el) => `${describe(el)} reaches ${Math.round(el.getBoundingClientRect().right)}`)
      overflow.push(`document is ${sw} px wide at ${vw} px`, ...culprits)
    }
    void vh
    return { width: vw, scrollWidth: sw, overflow, overlaps, small, close }
  }, minTarget)
}
