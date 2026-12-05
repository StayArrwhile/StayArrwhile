import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { HealthRow, healthReadout } from './Settings'

describe('HealthRow (item 100)', () => {
  it.each([
    ['● Reachable · 46 ms', 'ok', { tone: 'ok', symbol: '●', word: 'Reachable', measure: '46 ms' }],
    ['● Ready · 14.5 s a solve', 'ok', { tone: 'ok', symbol: '●', word: 'Ready', measure: '14.5 s a solve' }],
    ['○ Not checked yet', 'ok', { tone: 'idle', symbol: '○', word: 'Not checked yet', measure: '' }],
    ['▲ Low · 40 GB free', 'warn', { tone: 'warn', symbol: '▲', word: 'Low', measure: '40 GB free' }],
    ['◐ Through Prowlarr', 'warn', { tone: 'warn', symbol: '◐', word: 'Through Prowlarr', measure: '' }],
    ['✕ Unreachable', 'error', { tone: 'error', symbol: '✕', word: 'Unreachable', measure: '' }],
    ['OK', 'ok', { tone: 'ok', symbol: '●', word: 'OK', measure: '' }],
  ] as const)('%s reads as its symbol, word and measurement', (state, tone, want) => {
    expect(healthReadout(state, tone)).toEqual(want)
  })

  it('puts colour on the symbol and word only, and the measurement under them in grey', () => {
    render(
      <ul>
        <HealthRow tone="ok" word="● Reachable · 46 ms" title="Plex" />
        <HealthRow tone="ok" word="○ Not checked yet" title="Updates" />
      </ul>,
    )
    const word = screen.getByText('Reachable')
    expect(word.className).toContain('text-ok')
    expect(screen.getByText('46 ms').className).not.toContain('text-ok')
    // ○ is idle: grey, never OK green.
    expect(screen.getByText('Not checked yet').className).toContain('text-text-2')
    expect(screen.getByText('Not checked yet').className).not.toContain('text-ok')
  })
})
