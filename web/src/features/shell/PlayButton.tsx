import { useQuery } from '@tanstack/react-query'
import { playLinksQuery } from '@/api/household'
import { buttonClass, type ButtonSize, type ButtonVariant } from '@/components/primitives'

const NAME: Record<string, string> = { jellyfin: 'Jellyfin', plex: 'Plex' }

/**
 * "Play" hands off to Jellyfin or Plex (StayArrwhile never plays media).
 * Shows the preferred server's link, or one per server when the owner
 * chose "Ask each time". Nothing shows until a server has the title.
 */
export function PlayButton({
  kind,
  id,
  label,
  variant = 'play',
  size = 'lg',
  className,
}: {
  kind: 'film' | 'series'
  id: number
  label?: string
  variant?: ButtonVariant
  size?: ButtonSize
  className?: string
}) {
  const q = useQuery(playLinksQuery(kind, id))
  const links = q.data?.links ?? []
  if (links.length === 0) return null
  const prefer = q.data?.prefer ?? 'jellyfin'
  const shown = prefer === 'ask' ? links : [links.find((l) => l.kind === prefer) ?? links[0]!]
  return (
    <>
      {shown.map((l) => (
        <a
          key={l.serverId}
          href={l.url}
          target="_blank"
          rel="noreferrer"
          className={buttonClass(variant, size, className)}
        >
          <svg aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="currentColor">
            <path d="M7 4v16l13-8z" />
          </svg>
          {label ?? 'Play'} on {NAME[l.kind] ?? l.server}
        </a>
      ))}
    </>
  )
}
