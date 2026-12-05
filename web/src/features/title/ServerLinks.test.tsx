import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { PlayLink } from '@/api/household'
import { ServerLinks } from './ServerLinks'

const link = (serverId: number, kind: 'plex' | 'jellyfin', url: string): PlayLink => ({
  serverId,
  kind,
  server: kind === 'plex' ? 'Harbour House' : 'Den',
  url,
})

describe('"On Plex" beside files on disk that are not in the library (item 105)', () => {
  it('links to the title on each kind of server once, as a symbol and a word', () => {
    render(
      <ServerLinks
        links={[
          link(1, 'plex', 'http://plex.test/web#!/a'),
          link(2, 'plex', 'http://plex2.test/web#!/b'),
          link(3, 'jellyfin', 'http://jf.test/web/#/details?id=c'),
        ]}
      />,
    )
    const links = screen.getAllByRole('link')
    expect(links).toHaveLength(2)
    expect(screen.getByRole('link', { name: /^On Plex/ })).toHaveAttribute('href', 'http://plex.test/web#!/a')
    expect(screen.getByRole('link', { name: /^On Jellyfin/ })).toHaveAttribute('target', '_blank')
    expect(links[0]).toHaveTextContent('●')
  })
})
