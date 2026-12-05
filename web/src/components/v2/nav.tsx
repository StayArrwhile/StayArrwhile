import type { ReactNode } from 'react'
import { cx, toneSymbol, toneText, type Tone } from '@/components/primitives'

/** A status beside a nav entry: a symbol and words, never a bare number. */
export interface NavNote {
  tone: Tone
  /** What it shows ("1 waiting", "4 at sea"). */
  text: string
  /** What a screen reader hears, when that should say more ("4 downloads at sea"). */
  said?: string
  symbol?: string
}

/** One place to go, in the top bar, The bridge's list, the tab bar or the More sheet. */
export interface NavEntry {
  /** Where it goes. Without it, `onSelect` runs (Sign out, More). */
  to?: string
  onSelect?: () => void
  label: string
  icon?: ReactNode
  current?: boolean
  note?: NavNote
}

/** Props a nav primitive hands the router's link. */
export interface NavLinkProps {
  className: string
  'aria-current'?: 'page'
  'aria-label'?: string
  title?: string
  onClick?: () => void
}

/** Lets the router supply its <Link> (stories and tests pass a plain <a>). */
export type RenderNavLink = (entry: NavEntry, props: NavLinkProps, children: ReactNode) => ReactNode

export const plainLink: RenderNavLink = (entry, props, children) => (
  <a href={entry.to} {...props}>
    {children}
  </a>
)

/** The note itself: coloured symbol and words, with the fuller words for a screen reader. */
export function Note({ note, className }: { note: NavNote; className?: string }) {
  return (
    <span className={cx('flex-none whitespace-nowrap text-xs font-semibold', toneText[note.tone], className)}>
      <span aria-hidden="true">
        {note.symbol ?? toneSymbol[note.tone]} {note.text}
      </span>
      <span className="sr-only">({note.said ?? note.text})</span>
    </span>
  )
}
