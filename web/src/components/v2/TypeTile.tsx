import type { HTMLAttributes, ReactNode } from 'react'
import { cx } from '@/components/primitives'
import type { RailItemProps } from './Rail'

export interface TypeTileProps {
  /** The studio's or network's name, in type: no logo art. */
  name: string
  /** A quiet line under it ("9 films here"). */
  note?: string
  rail?: RailItemProps
  renderLink?: (props: HTMLAttributes<HTMLElement> & { className: string }, children: ReactNode) => ReactNode
  href?: string
  className?: string
}

/**
 * A type tile (version 2): a studio or a network as its name in display
 * type on a plain panel. No logos: an unknown logo on an unknown ground
 * can't promise its contrast.
 */
export function TypeTile({ name, note, rail, renderLink, href, className }: TypeTileProps) {
  const body = (
    <>
      <span
        className="line-clamp-2 font-display text-[15px] font-extrabold uppercase leading-[1.1]"
        style={{ fontStretch: '112%' }}
      >
        {name}
      </span>
      {note ? <span className="t-small mt-1.5 block">{note}</span> : null}
    </>
  )
  const { onFocus, ...rest } = rail ?? ({} as Partial<RailItemProps>)
  const props = {
    ...rest,
    onFocus: onFocus ? () => onFocus() : undefined,
    'data-tile': '',
    className: cx(
      'flex h-[92px] w-[168px] flex-none flex-col items-center justify-center rounded-card border border-line bg-panel px-3.5 text-center text-text no-underline phone:w-[216px]',
      'transition-colors duration-[var(--dur-quick)] hover:border-line-strong hover:bg-panel-active hover:text-text',
      className,
    ),
  }
  if (renderLink) return <>{renderLink(props, body)}</>
  return href ? (
    <a href={href} {...props}>
      {body}
    </a>
  ) : (
    <span {...props}>{body}</span>
  )
}
