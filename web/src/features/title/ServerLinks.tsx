import type { PlayLink } from '@/api/household'
import { Pill } from '@/components/v2'

const SERVER_NAME: Record<string, string> = { jellyfin: 'Jellyfin', plex: 'Plex' }

/**
 * "● On Plex" (item 105): a media server already has this title's files,
 * which StayArrwhile hasn't taken in yet. One link per kind of server, to
 * the title there; a 40 px target around the pill.
 */
export function ServerLinks({ links }: { links: PlayLink[] }) {
  const byKind = links.filter((l, i) => links.findIndex((o) => o.kind === l.kind) === i)
  return (
    <>
      {byKind.map((l) => {
        const name = SERVER_NAME[l.kind] ?? l.server
        return (
          <a
            key={l.serverId}
            href={l.url}
            target="_blank"
            rel="noreferrer"
            className="inline-flex min-h-10 items-center rounded-chip no-underline"
          >
            <Pill tone="ok" onArt>
              On {name} <span aria-hidden="true">↗</span>
              <span className="sr-only"> (opens {name})</span>
            </Pill>
          </a>
        )
      })}
    </>
  )
}
