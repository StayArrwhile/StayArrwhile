import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { Definition } from '@/api/indexers'
import { Sheet } from '@/components/v2'
import { NO_FILTERS, type Filters } from './picker'
import { SitePicker } from './SitePicker'

function site(p: Partial<Definition> & { id: string }): Definition {
  return {
    name: p.id,
    description: '',
    language: 'en-US',
    type: 'public',
    links: [`https://${p.id}.example/`],
    source: 'bundled',
    file: `${p.id}.yml`,
    modes: ['search'],
    login: 'none',
    captcha: false,
    flaresolverr: false,
    settings: [],
    categories: [2000, 5000],
    ...p,
  }
}

const defs = [
  site({
    id: 'ext-to',
    name: 'EXT',
    links: ['https://ext.to/'],
    flaresolverr: true,
    description: 'A public index.',
  }),
  site({ id: '1337x', name: '1337x', flaresolverr: true }),
  site({ id: 'yts', name: 'YTS', categories: [2000] }),
  site({
    id: 'pier',
    name: 'Pier',
    type: 'private',
    login: 'cookie',
    settings: [{ name: 'cookie', type: 'text', label: 'Cookie', default: '', secret: true, options: [] }],
  }),
  site({ id: 'marina', name: 'Marina', type: 'private', login: 'post' }),
]

function Picker({ onPick = () => undefined, sheet }: { onPick?: (d: Definition) => void; sheet?: boolean }) {
  const [query, setQuery] = useState('')
  const [filters, setFilters] = useState<Filters>(NO_FILTERS)
  const [open, setOpen] = useState(true)
  const body = (
    <SitePicker
      defs={defs}
      query={query}
      onQuery={setQuery}
      filters={filters}
      onFilters={setFilters}
      onPick={onPick}
      onAddress={() => undefined}
    />
  )
  if (!sheet) return body
  return (
    <Sheet open={open} onOpenChange={setOpen} title="Add indexer" from="center">
      {body}
    </Sheet>
  )
}

const box = () => screen.getByRole('combobox', { name: 'Find a site' })
const names = (group: string) =>
  within(screen.getByRole('group', { name: group }))
    .getAllByRole('option')
    .map(
      (o) =>
        o.querySelector('[id$="-name"]')!.textContent + (o.querySelector('[id$="-n"]')?.textContent ?? ''),
    )

describe('SitePicker', () => {
  it('opens with focus in the search, the Popular row first, then every site', () => {
    render(<Picker />)
    expect(box()).toHaveFocus()
    expect(names('Popular')).toEqual(['EXT ▲needs FlareSolverr', '1337x ▲needs FlareSolverr', 'YTS'])
    expect(screen.getByRole('option', { name: 'Pier needs Cookie' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('5 sites')
  })

  it('filters as you type, best match first, and hides the Popular row while searching', async () => {
    render(<Picker />)
    await userEvent.type(box(), 'ext')
    expect(await screen.findByRole('group', { name: 'Matching sites' })).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Popular' })).toBeNull()
    expect(screen.getAllByRole('option').map((o) => o.id.split('-a-')[1])).toEqual(['ext-to'])
    expect(screen.getByRole('status')).toHaveTextContent('1 of 5 sites')
  })

  it('type and media toggles narrow the list; Private alone hides the Popular row', async () => {
    render(<Picker />)
    const kind = screen.getByRole('group', { name: 'Kind of site' })
    await userEvent.click(within(kind).getByRole('button', { name: 'Private' }))
    expect(within(kind).getByRole('button', { name: 'Private' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByRole('group', { name: 'Popular' })).toBeNull()
    expect(names('All sites, A to Z')).toEqual(['Marina ▲needs Sign-in', 'Pier ▲needs Cookie'])
    await userEvent.click(within(kind).getByRole('button', { name: 'Public' }))
    expect(screen.getByRole('group', { name: 'Popular' })).toBeInTheDocument()
    await userEvent.click(within(kind).getByRole('button', { name: 'Private' }))
    await userEvent.click(within(kind).getByRole('button', { name: 'Public' }))
    const has = screen.getByRole('group', { name: 'What it has' })
    await userEvent.click(within(has).getByRole('button', { name: 'TV' }))
    expect(names('Popular')).toEqual(['EXT ▲needs FlareSolverr', '1337x ▲needs FlareSolverr'])
  })

  it('the arrows move through the options with focus in the search box; Enter picks', async () => {
    const onPick = vi.fn()
    render(<Picker onPick={onPick} />)
    expect(box()).not.toHaveAttribute('aria-activedescendant')
    await userEvent.keyboard('{ArrowDown}')
    const first = within(screen.getByRole('group', { name: 'Popular' })).getByRole('option', {
      name: 'EXT needs FlareSolverr',
    })
    expect(box()).toHaveAttribute('aria-activedescendant', first.id)
    expect(first).toHaveAttribute('aria-selected', 'true')
    await userEvent.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}')
    expect(box()).toHaveFocus()
    expect(document.getElementById(box().getAttribute('aria-activedescendant')!)).toHaveTextContent(/^1337x/)
    await userEvent.keyboard('{ArrowUp}{Enter}')
    expect(onPick).toHaveBeenCalledWith(expect.objectContaining({ id: 'yts' }))
  })

  it('a search highlights its best match, so Enter picks it', async () => {
    const onPick = vi.fn()
    render(<Picker onPick={onPick} />)
    await userEvent.type(box(), 'pier{Enter}')
    expect(onPick).toHaveBeenCalledWith(expect.objectContaining({ id: 'pier' }))
  })

  it('Escape clears the search, then closes the sheet', async () => {
    render(<Picker sheet />)
    expect(screen.getByRole('dialog', { name: 'Add indexer' })).toBeInTheDocument()
    await userEvent.type(box(), 'mar')
    await userEvent.keyboard('{Escape}')
    expect(box()).toHaveValue('')
    expect(screen.getByRole('dialog', { name: 'Add indexer' })).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('dialog', { name: 'Add indexer' })).toBeNull()
  })

  it('says when nothing matches, with a way out', async () => {
    render(<Picker />)
    await userEvent.type(box(), 'zzz')
    expect(await screen.findByText(/No site matches “zzz”/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Clear the search and filters' }))
    expect(box()).toHaveValue('')
    expect(box()).toHaveFocus()
  })
})
