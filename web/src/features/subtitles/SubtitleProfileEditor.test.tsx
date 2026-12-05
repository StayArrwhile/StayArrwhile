import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { SubtitleProfileEditor } from './SubtitleSettings'

const languages = [
  { code: 'en', name: 'English' },
  { code: 'cy', name: 'Welsh' },
  { code: 'fr', name: 'French' },
  { code: 'de', name: 'German' },
]

// 137 W1-18: after Add, the box showed one language while holding the one
// just added, and Add stayed off until another was picked and back.
describe('Add a language', () => {
  it('moves on to a language not added yet, so Add adds what the box shows', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SubtitleProfileEditor profile={null} languages={languages} onClose={() => {}} />
      </QueryClientProvider>,
    )
    const box = screen.getByLabelText('Add a language') as HTMLSelectElement
    const add = screen.getByRole('button', { name: 'Add' })
    expect(box.value).toBe('cy')
    await userEvent.click(add)
    // Welsh is in the profile; the box shows the next language, and Add adds it.
    expect(box.value).toBe('fr')
    expect(add).toHaveProperty('disabled', false)
    await userEvent.click(add)
    expect(box.value).toBe('de')
    const items = screen.getAllByRole('listitem').map((li) => li.textContent ?? '')
    expect(items.join(' | ')).toMatch(/English.*Welsh.*French/)
  })
})

// 137 W1-11: Move up, pressed until its language reached the top, became
// disabled under the keyboard and dropped focus to the page.
describe('Move up at the top', () => {
  it('keeps focus and does nothing more', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SubtitleProfileEditor profile={null} languages={languages} onClose={() => {}} />
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Add' })) // Welsh, second
    const up = screen.getByRole('button', { name: 'Move Welsh up' })
    up.focus()
    await userEvent.keyboard('{Enter}')
    const items = () => screen.getAllByRole('listitem').map((li) => li.textContent ?? '')
    expect(items()[0]).toMatch(/Welsh/)
    const moved = screen.getByRole('button', { name: 'Move Welsh up' })
    expect(moved).toHaveAttribute('aria-disabled', 'true')
    expect(document.activeElement).toBe(moved)
    await userEvent.keyboard('{Enter}')
    expect(items()[0]).toMatch(/Welsh/)
  })
})
