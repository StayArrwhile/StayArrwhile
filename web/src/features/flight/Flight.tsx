import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { urlBase } from '@/api/client'
import { imageUrl } from '@/api/films'
import { coverUrl } from '@/api/music'
import { FlightCard, type Flight, type FlightSize, type WordsContext } from '@/components/v2'
import { TitleLink } from '@/features/discover/TitleLink'
import { useShell } from '@/features/shell/ShellContext'

/** The clock a flight's words use: the server's time zone and the owner's 12/24 h choice. */
export function useFlightCtx(): WordsContext {
  const { summary, now } = useShell()
  return { timeZone: summary?.timeZone ?? 'UTC', clock24: summary?.ui.clock24 ?? true, now }
}

/** The poster (or an album's cover) for a flight. */
export function flightImage(f: Flight): string | undefined {
  const base = urlBase()
  if (f.kind === 'album') return f.id ? coverUrl(base, f.id) : undefined
  return imageUrl(base, 'w185', f.posterPath)
}

/**
 * A flight on a page (v0.3.3): FlightCard with its poster, its words in the
 * server's time zone, and its title as a link. A film or series opens over
 * the page (as every poster does); an album goes to its artist.
 */
export function FlightView({
  flight,
  size,
  actions,
  children,
  className,
}: {
  flight: Flight
  size?: FlightSize
  actions?: ReactNode
  children?: ReactNode
  className?: string
}) {
  const ctx = useFlightCtx()
  return (
    <FlightCard
      flight={flight}
      size={size}
      ctx={ctx}
      image={flightImage(flight)}
      actions={actions}
      className={className}
      renderLink={({ className: cls, children: kids }) =>
        flight.kind !== 'album' && flight.tmdbId ? (
          <TitleLink kind={flight.kind} tmdbId={flight.tmdbId} className={cls}>
            {kids}
          </TitleLink>
        ) : (
          <Link to={flight.href} className={cls}>
            {kids}
          </Link>
        )
      }
    >
      {children}
    </FlightCard>
  )
}
