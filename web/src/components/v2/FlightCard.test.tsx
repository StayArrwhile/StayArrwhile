import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Flight } from './flight'
import { FlightCard, type FlightSize } from './FlightCard'

const ctx = { timeZone: 'UTC', clock24: true }
const f: Flight = {
  state: 'inflight',
  kind: 'film',
  id: 12,
  title: 'Northlight',
  href: '#n',
  progress: 0.62,
  size: 10e9,
  etaS: 720,
  client: 'qBittorrent',
  indexer: 'Jetty',
  score: 120,
  queueId: 4,
  release: 'Northlight.2024.2160p',
}

describe('FlightCard', () => {
  it('reads the same in its three sizes (one component, one set of words)', () => {
    const words = (['compact', 'full', 'row'] as FlightSize[]).map((size) => {
      const { container, unmount } = render(<FlightCard flight={f} size={size} ctx={ctx} />)
      const el = container.querySelector('[data-flight]')!
      const said = {
        state: el.getAttribute('data-flight'),
        pill: screen.getByText('At sea 62%').textContent,
        line: screen.getByText('6.2 GB of 10.0 GB · 12 min left').textContent,
        bar: screen.getByRole('progressbar').getAttribute('aria-valuetext'),
      }
      unmount()
      return said
    })
    expect(words[1]).toEqual(words[0])
    expect(words[2]).toEqual(words[0])
  })

  it('a status is a symbol and a word, never colour alone', () => {
    render(<FlightCard flight={{ ...f, state: 'delayed', reason: 'Sample only' }} ctx={ctx} />)
    expect(screen.getByText('Delayed').previousSibling?.textContent).toBe('▲')
    expect(screen.getByText('Sample only')).toBeTruthy()
  })

  it('only the full size shows the owner’s facts and the release', () => {
    const { rerender } = render(<FlightCard flight={f} size="compact" ctx={ctx} />)
    expect(screen.queryByText('Jetty')).toBeNull()
    rerender(<FlightCard flight={f} size="full" ctx={ctx} />)
    expect(screen.getByText('Jetty')).toBeTruthy()
    expect(screen.getByText('Northlight.2024.2160p')).toBeTruthy()
  })
})
