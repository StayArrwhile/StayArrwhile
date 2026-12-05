import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FilterBar } from './FilterBar'

const realMatchMedia = window.matchMedia

function phoneScreen(phone: boolean) {
  window.matchMedia = ((query: string) => ({
    ...realMatchMedia(query),
    matches: phone && query.includes('max-width'),
    media: query,
  })) as typeof window.matchMedia
}

afterEach(() => {
  window.matchMedia = realMatchMedia
})

/** A page with one filter (a title field) whose state lives in the page. */
function Page({ onClear = () => {} }: { onClear?: () => void }) {
  const [term, setTerm] = useState('')
  return (
    <>
      <FilterBar
        active={term ? 1 : 0}
        onClear={() => {
          setTerm('')
          onClear()
        }}
        result="Show 3 films"
      >
        <label htmlFor="t">Title</label>
        <input id="t" value={term} onChange={(e) => setTerm(e.target.value)} />
      </FilterBar>
      <p>Filtering by “{term}”</p>
    </>
  )
}

describe('FilterBar', () => {
  it('is the ordinary filter row from 640 px', () => {
    phoneScreen(false)
    render(<Page />)
    expect(screen.getByLabelText('Title')).toBeVisible()
    expect(screen.queryByRole('button', { name: /Filters/ })).toBeNull()
  })

  it('folds into a Filters button and sheet on a phone, keeping the filters', async () => {
    phoneScreen(true)
    const user = userEvent.setup()
    const cleared = vi.fn()
    render(<Page onClear={cleared} />)
    expect(screen.queryByLabelText('Title')).toBeNull()

    await user.click(screen.getByRole('button', { name: 'Filters' }))
    const sheet = screen.getByRole('dialog', { name: 'Filters' })
    await user.type(screen.getByLabelText('Title'), 'Halcyon')
    expect(screen.getByText('Filtering by “Halcyon”')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Show 3 films' }))
    expect(sheet).not.toBeInTheDocument()

    // The button says how many are on, and the filter is still set.
    const button = screen.getByRole('button', { name: 'Filters, 1 on' })
    expect(button).toHaveFocus()
    await user.click(button)
    expect(screen.getByLabelText('Title')).toHaveValue('Halcyon')
    await user.keyboard('{Escape}')

    await user.click(screen.getByRole('button', { name: 'Clear' }))
    expect(cleared).toHaveBeenCalledOnce()
    expect(screen.getByRole('button', { name: 'Filters' })).toBeInTheDocument()
  })
})
