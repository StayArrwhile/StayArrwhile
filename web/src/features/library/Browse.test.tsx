import { act, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { BrowseProvider, usePeek } from './Browse'

// A phone: a tap opens the peek sheet.
vi.mock('@/features/shell/useIsPhone', () => ({ useTapToPeek: () => true }))

/** A poster whose title changes when its action is used, as a refetch after Ask does. */
function Poster({ asked, onAsk }: { asked: boolean; onAsk: () => void }) {
  const peek = usePeek('film-1', () => ({
    title: 'Northlight',
    facts: <span>{asked ? '✓ Asked' : '○ Not here'}</span>,
    actions: () =>
      asked ? (
        <button type="button">✓ Asked</button>
      ) : (
        <button type="button" onClick={onAsk}>
          Ask
        </button>
      ),
  }))
  return (
    <a href="/title/film/1" onClick={(e) => (e.preventDefault(), peek?.())}>
      Northlight poster
    </a>
  )
}

function Page() {
  const [asked, setAsked] = useState(false)
  return (
    <BrowseProvider>
      <Poster asked={asked} onAsk={() => setAsked(true)} />
    </BrowseProvider>
  )
}

describe('the peek sheet (138 W2-1)', () => {
  it('follows the poster after Ask, so it offers ✓ Asked rather than Ask again', () => {
    render(<Page />)
    fireEvent.click(screen.getByText('Northlight poster'))
    const ask = screen.getByRole('button', { name: 'Ask' })
    act(() => ask.click())
    expect(screen.queryByRole('button', { name: 'Ask' })).toBeNull()
    expect(screen.getByRole('button', { name: '✓ Asked' })).toBeTruthy()
    expect(screen.getByText('✓ Asked', { selector: 'span' })).toBeTruthy()
  })
})
