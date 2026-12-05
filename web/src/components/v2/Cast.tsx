import type { HTMLAttributes, ReactNode } from 'react'
import { cx } from '@/components/primitives'
import { Rail, type RailItemProps } from './Rail'

export type PersonLinkProps = HTMLAttributes<HTMLElement> & { className: string }

export interface PersonCardProps {
  name: string
  /** "Director", or the character they play. */
  role?: string
  /** Their photograph. Without one, their initial. */
  image?: string
  /** One tab stop for the rail this card is in. */
  rail?: RailItemProps
  /** Lets the router supply its <Link> to their page. */
  renderLink?: (props: PersonLinkProps, children: ReactNode) => ReactNode
  className?: string
}

/**
 * One of the cast or crew (version 2): a round photograph, the name and
 * what they did. The whole card is one link to their page, named by its
 * own words ("Ansel Roake, Director").
 */
export function PersonCard({ name, role, image, rail, renderLink, className }: PersonCardProps) {
  const body = (
    <>
      <span className="lift relative mx-auto block h-[72px] w-[72px] overflow-hidden rounded-full border border-line bg-panel-active phone:h-20 phone:w-20">
        {image ? (
          <img
            src={image}
            alt=""
            loading="lazy"
            decoding="async"
            className="absolute inset-0 h-full w-full object-cover"
          />
        ) : (
          <span
            aria-hidden="true"
            className="absolute inset-0 flex items-center justify-center font-display text-[22px] font-bold text-text-2"
          >
            {[...name][0]?.toUpperCase() ?? '?'}
          </span>
        )}
      </span>{' '}
      <span className="mt-2 block text-[13.5px] font-semibold leading-tight text-text">{name}</span>{' '}
      {role ? <span className="mt-0.5 block text-[12.5px] leading-snug text-text-2">{role}</span> : null}
    </>
  )
  const { onFocus, ...railRest } = rail ?? ({} as Partial<RailItemProps>)
  const props: PersonLinkProps = {
    ...railRest,
    onFocus: () => onFocus?.(),
    className: cx(
      'lift-on flex w-[92px] flex-none flex-col text-center text-text no-underline hover:text-text',
      className,
    ),
  }
  return renderLink ? renderLink(props, body) : <span {...props}>{body}</span>
}

/**
 * Cast and crew as a rail of faces (version 2), in the order it is given:
 * the page puts the director first. One tab stop; Left and Right move
 * along it.
 */
export function CastRow<T>({
  label = 'Cast and crew',
  people,
  personKey,
  render,
  className,
}: {
  label?: string
  people: T[]
  personKey: (p: T) => string | number
  render: (p: T, rail: RailItemProps) => ReactNode
  className?: string
}) {
  return (
    <Rail
      label={label}
      items={people}
      itemKey={personKey}
      render={(p, _i, rail) => render(p, rail)}
      className={className}
    />
  )
}
