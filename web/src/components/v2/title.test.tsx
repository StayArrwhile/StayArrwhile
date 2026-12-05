import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { CastRow, PersonCard } from './Cast'
import { CopyPanel } from './CopyPanel'
import { EpisodeRow, SEASON_MENU_FROM, SeasonFacts, SeasonPicker, type SeasonCard } from './Seasons'
import { Menu, SplitButton, SwitchLine } from './SplitButton'
import {
  CollectionBanner,
  DetailsList,
  MetaChips,
  NextEpisode,
  PageTabs,
  Pill,
  Steps,
  TitleLockup,
} from './Title'

// The title-page primitives (F25 phase 2, v0.3.2).

describe('Pill, MetaChips and TitleLockup', () => {
  it('a pill is a symbol and words, never colour alone', () => {
    render(<Pill tone="warn">Wanted · not here yet</Pill>)
    const pill = screen.getByText('Wanted · not here yet').parentElement!
    expect(pill).toHaveTextContent('▲')
    expect(pill.querySelector('[aria-hidden="true"]')).toHaveTextContent('▲')
  })

  it('leaves out facts that are empty', () => {
    const { container } = render(<MetaChips items={['2024', '', undefined, false, '★ 7.4']} />)
    expect(container.textContent).toBe('2024★ 7.4')
    const none = render(<MetaChips items={['', null]} />)
    expect(none.container).toBeEmptyDOMElement()
  })

  it('logo art keeps the title as its name; without it the name is the heading', () => {
    const { rerender } = render(<TitleLockup title="Glass Harbour" logo="/l.png" />)
    expect(screen.getByRole('heading', { level: 1, name: 'Glass Harbour' })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: 'Glass Harbour' })).toHaveAttribute('src', '/l.png')
    rerender(<TitleLockup title="Glass Harbour" as="h2" />)
    expect(screen.getByRole('heading', { level: 2, name: 'Glass Harbour' })).toHaveAttribute('data-len', 's')
    expect(screen.queryByRole('img')).toBeNull()
  })
})

describe('PageTabs', () => {
  it('is a nav of links; the current one says so, and the tools come after a hairline', () => {
    render(
      <PageTabs
        label="Undertow: sections"
        value="cast"
        items={[
          { value: 'episodes', label: 'Episodes' },
          { value: 'cast', label: 'Cast and details' },
          { value: 'releases', label: 'Releases', divide: true },
        ]}
        renderLink={(it, props, children) => (
          <a href={`/${it.value}`} {...props}>
            {children}
          </a>
        )}
      />,
    )
    const nav = screen.getByRole('navigation', { name: 'Undertow: sections' })
    const links = within(nav).getAllByRole('link')
    expect(links.map((l) => l.textContent)).toEqual(['Episodes', 'Cast and details', 'Releases'])
    expect(links[1]).toHaveAttribute('aria-current', 'page')
    expect(links[0]).not.toHaveAttribute('aria-current')
    expect(links[2]!.previousElementSibling).toHaveAttribute('aria-hidden', 'true')
  })
})

describe('CopyPanel', () => {
  const chips = [{ text: '2160p' }, { text: 'English subtitles', tone: 'ok' as const }]
  it('says the verdict in words, with the score beside it', () => {
    render(
      <CopyPanel
        heading="Remux-2160p"
        verdict={{ tone: 'ok', text: 'Cutoff met' }}
        note="The best this profile asks for."
        score={{ value: 100, of: 100 }}
        chips={chips}
        facts={[
          { label: 'Size', value: '58.2 GB' },
          { label: 'Folder', value: '/media/films/Northlight (2024)', mono: true, wide: true, copy: true },
        ]}
      />,
    )
    expect(screen.getByText('Cutoff met')).toBeInTheDocument()
    expect(screen.getByText('Remux-2160p')).toBeInTheDocument()
    expect(screen.getByText('100')).toBeInTheDocument()
    // Only what a machine wrote is in the code face.
    expect(screen.getByText('/media/films/Northlight (2024)')).toHaveClass('font-mono')
    expect(screen.getByText('58.2 GB')).not.toHaveClass('font-mono')
    expect(screen.getByRole('button', { name: 'Copy the folder' })).toBeInTheDocument()
    expect(screen.getByText('English subtitles').textContent).toBe('●English subtitles')
  })

  it("the household's copy has no verdict, score or file; an unread file says where its facts are from", () => {
    render(
      <CopyPanel
        heading="WEBDL-1080p"
        chips={[]}
        facts={[{ label: 'Size', value: '4.1 GB' }]}
        source={{ tone: 'idle', text: "From the release name. The file itself hasn't been read yet." }}
      />,
    )
    expect(screen.queryByText('Score')).toBeNull()
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByText(/From the release name/)).toBeInTheDocument()
    expect(screen.getByText(/Nothing is known about this file yet/)).toBeInTheDocument()
  })

  it('Copy puts the folder on the clipboard and says so', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    const user = userEvent.setup()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    render(<CopyPanel heading="x" chips={[]} facts={[{ label: 'Folder', value: '/media/a', copy: true }]} />)
    await user.click(screen.getByRole('button', { name: 'Copy the folder' }))
    expect(writeText).toHaveBeenCalledWith('/media/a')
    expect(await screen.findByText('✓ Copied')).toBeInTheDocument()
  })
})

describe('CastRow and PersonCard', () => {
  it('keeps the order it is given, and each card is one link named by its words', () => {
    const people = [
      { id: 1, name: 'Ansel Roake', role: 'Director' },
      { id: 2, name: 'Mara Ellison', role: 'Keeper Hale' },
    ]
    render(
      <CastRow
        people={people}
        personKey={(p) => p.id}
        render={(p, rail) => (
          <PersonCard
            name={p.name}
            role={p.role}
            rail={rail}
            renderLink={(props, children) => (
              <a href={`/person/${p.id}`} {...props}>
                {children}
              </a>
            )}
          />
        )}
      />,
    )
    const links = within(screen.getByRole('list', { name: 'Cast and crew' })).getAllByRole('link')
    expect(links.map((l) => l.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
      'A Ansel Roake Director',
      'M Mara Ellison Keeper Hale',
    ])
    // One tab stop for the row.
    expect(links.map((l) => l.getAttribute('tabindex'))).toEqual(['0', '-1'])
  })
})

describe('DetailsList, NextEpisode, Steps and CollectionBanner', () => {
  it('a details list skips what is empty', () => {
    render(
      <DetailsList
        items={[{ label: 'Digital', value: '4 March 2024' }, { label: 'On disc', value: '' }, false, null]}
      />,
    )
    expect(screen.getByText('Digital')).toBeInTheDocument()
    expect(screen.queryByText('On disc')).toBeNull()
  })

  it('the next episode is a named region', () => {
    render(
      <NextEpisode when="Tonight, 21:00" title="Next: S2E5 · Low Water" note="Picked up when it airs." />,
    )
    const region = screen.getByRole('region', { name: 'Next episode' })
    expect(region).toHaveTextContent('Tonight, 21:00')
    expect(region).toHaveTextContent('Next: S2E5 · Low Water')
  })

  it("a request's steps read without colour", () => {
    render(<Steps step={3} title="Ferryman" />)
    expect(screen.getByRole('img', { name: 'Ferryman: step 3 of 4, found' })).toHaveTextContent(
      '✓ Asked✓ Approved✓ Found○ Ready',
    )
  })

  it('the collection banner says how many are in the library', () => {
    const link = (props: { className: string }, children: React.ReactNode) => (
      <a href="/collection/1" {...props}>
        {children}
      </a>
    )
    const { rerender } = render(
      <CollectionBanner name="The Northern Coast" here={2} total={3} renderLink={link} />,
    )
    expect(screen.getByRole('link')).toHaveTextContent('The Northern Coast · 2 of 3 in the library')
    rerender(<CollectionBanner name="Tidewater Tales" here={2} total={2} renderLink={link} />)
    expect(screen.getByRole('link')).toHaveTextContent('Tidewater Tales · all 2 in the library')
    rerender(<CollectionBanner name="Tidewater Tales" here={1} total={0} renderLink={link} />)
    expect(screen.getByRole('link')).toHaveTextContent('Tidewater Tales · 1 in the library')
  })
})

const cards = (n: number): SeasonCard[] => [
  ...Array.from({ length: n }, (_, i) => ({
    number: i + 1,
    name: `Season ${i + 1}`,
    count: '6 of 6',
    state: 'complete',
    tone: 'ok' as const,
    progress: 1,
  })),
  { number: 0, name: 'Specials', count: '0 of 2', state: 'not followed', tone: 'idle', progress: 0 },
]

function Picker({ n, start }: { n: number; start: number }) {
  const [value, setValue] = useState(start)
  return <SeasonPicker id="p" seasons={cards(n)} value={value} onChange={setValue} panelId="panel" />
}

describe('SeasonPicker', () => {
  it('is a tab list: one tab stop, arrows move and choose, Home and End jump', async () => {
    const user = userEvent.setup()
    render(<Picker n={3} start={3} />)
    const tabs = screen.getAllByRole('tab')
    expect(tabs.map((t) => t.textContent?.replace(/\s+/g, ' '))).toEqual([
      'Season 1 6 of 6 · ● complete',
      'Season 2 6 of 6 · ● complete',
      'Season 3 6 of 6 · ● complete',
      'Specials 0 of 2 · ○ not followed',
    ])
    expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('Season 3')
    expect(tabs.filter((t) => t.tabIndex === 0)).toHaveLength(1)
    tabs[2]!.focus()
    await user.keyboard('{ArrowLeft}')
    expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('Season 2')
    await user.keyboard('{End}')
    expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('Specials')
    await user.keyboard('{Home}')
    expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('Season 1')
    expect(screen.getByRole('tab', { selected: true })).toHaveAttribute('aria-controls', 'panel')
  })

  it('arrows step through, and stop at the ends', async () => {
    const user = userEvent.setup()
    render(<Picker n={2} start={1} />)
    expect(screen.getByRole('button', { name: 'Previous season' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'Next season' }))
    await user.click(screen.getByRole('button', { name: 'Next season' }))
    expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('Specials')
    expect(screen.getByRole('button', { name: 'Next season' })).toBeDisabled()
  })

  it('a long-running series also gets the Season menu', async () => {
    const user = userEvent.setup()
    const few = render(<Picker n={SEASON_MENU_FROM - 2} start={1} />)
    expect(screen.queryByLabelText('Season…')).toBeNull()
    few.unmount()
    render(<Picker n={15} start={15} />)
    const menu = screen.getByLabelText('Season…')
    expect(within(menu).getAllByRole('option')).toHaveLength(16)
    await user.selectOptions(menu, '4')
    expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('Season 4')
  })
})

describe('EpisodeRow', () => {
  function Row() {
    const [open, setOpen] = useState(false)
    return (
      <ul>
        <EpisodeRow
          number={3}
          title="Salt in the Wiring"
          line="6 November · 53 min"
          status={{ tone: 'ok', text: 'Here' }}
          differs="720p web"
          overview="The power fails across the quay."
          open={open}
          onToggle={() => setOpen(!open)}
          actions={<button type="button">Search</button>}
        >
          <p>2.2 GB</p>
        </EpisodeRow>
      </ul>
    )
  }
  it('opens for the synopsis and the file, and its controls stay outside the toggle', async () => {
    const user = userEvent.setup()
    render(<Row />)
    const toggle = screen.getByRole('button', { name: /Salt in the Wiring/ })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toggle).toHaveTextContent('Here')
    expect(toggle).toHaveTextContent('720p web · differs from the rest of the season')
    expect(screen.queryByText('2.2 GB')).toBeNull()
    expect(toggle).not.toContainElement(screen.getByRole('button', { name: 'Search' }))
    await user.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('2.2 GB')).toBeVisible()
  })
})

describe('EpisodeRow pictures and SeasonFacts (item 103)', () => {
  const row = (p: { still?: string; backdrop?: string }) =>
    render(
      <ul>
        <EpisodeRow
          number={7}
          title="Ebb"
          line="12 Nov · 59 min"
          status={{ tone: 'ok', text: 'Here' }}
          open={false}
          onToggle={() => {}}
          {...p}
        />
      </ul>,
    )
  it('shows the still, else the backdrop, else a tile with the number', () => {
    const { container, unmount } = row({ still: '/s.jpg', backdrop: '/b.jpg' })
    expect(container.querySelector('[data-episode-picture]')).toHaveAttribute('data-episode-picture', 'still')
    unmount()
    const b = row({ backdrop: '/b.jpg' })
    expect(b.container.querySelector('[data-episode-picture]')).toHaveAttribute(
      'data-episode-picture',
      'backdrop',
    )
    b.unmount()
    const t = row({})
    const tile = t.container.querySelector('[data-episode-picture]')
    expect(tile).toHaveAttribute('data-episode-picture', 'tile')
    expect(tile).toHaveTextContent('7')
  })
  it('a still that fails to load falls back to the backdrop', () => {
    const { container } = row({ still: '/s.jpg', backdrop: '/b.jpg' })
    fireEvent.error(container.querySelector('img')!)
    expect(container.querySelector('[data-episode-picture]')).toHaveAttribute(
      'data-episode-picture',
      'backdrop',
    )
  })
  it('says the number once: the tile shows it, the title keeps it only for screen readers (item 106)', () => {
    const t = row({})
    const title = t.container.querySelector('[data-episode-title]')!
    expect(title.querySelector('.sr-only')).toHaveTextContent('7')
    t.unmount()
    // With a picture, the number is on the title line.
    const s = row({ still: '/s.jpg' })
    expect(s.container.querySelector('[data-episode-title] .sr-only')).toBeNull()
    // Every picture failed: the tile shows the number, so the title hides it again.
    fireEvent.error(s.container.querySelector('img')!)
    expect(s.container.querySelector('[data-episode-picture]')).toHaveAttribute(
      'data-episode-picture',
      'tile',
    )
    expect(s.container.querySelector('[data-episode-title] .sr-only')).toHaveTextContent('7')
  })
  it('says the season once and lists the languages on Show', async () => {
    const user = userEvent.setup()
    render(
      <SeasonFacts
        lead="All 8 episodes"
        facts={['1080p web', 'subtitles in 2 languages']}
        languages={['English', 'Welsh']}
      />,
    )
    expect(screen.getByText(/1080p web · subtitles in 2 languages/)).toBeVisible()
    expect(screen.getByText('English, Welsh')).not.toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Show the languages' }))
    expect(screen.getByText('English, Welsh')).toBeVisible()
  })
})

describe('SplitButton, Menu and SwitchLine', () => {
  it('is two buttons, each with its own name', async () => {
    const user = userEvent.setup()
    const add = vi.fn()
    const more = vi.fn()
    render(
      <SplitButton label="Add Fathom" moreLabel="Add Fathom with…" onClick={add} onMore={more}>
        Add
      </SplitButton>,
    )
    await user.click(screen.getByRole('button', { name: 'Add Fathom' }))
    await user.click(screen.getByRole('button', { name: 'Add Fathom with…' }))
    expect(add).toHaveBeenCalledTimes(1)
    expect(more).toHaveBeenCalledTimes(1)
  })

  it('a menu puts what removes last, after a separator, and says why an item is off', async () => {
    const user = userEvent.setup()
    const edit = vi.fn()
    render(
      <Menu
        label="More for Fathom"
        items={[
          { label: 'Remove from library…', onSelect: () => undefined, danger: true },
          {
            label: 'Automatic search',
            onSelect: () => undefined,
            disabled: true,
            note: 'Nothing is missing',
          },
          { label: 'Edit', onSelect: edit },
        ]}
      />,
    )
    await user.click(screen.getByRole('button', { name: 'More for Fathom' }))
    const items = screen.getAllByRole('menuitem')
    expect(items.map((i) => i.textContent)).toEqual([
      'Automatic searchNothing is missing',
      'Edit',
      'Remove from library…',
    ])
    expect(items[0]).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByRole('separator')).toBeInTheDocument()
    await user.click(items[1]!)
    expect(edit).toHaveBeenCalled()
  })

  it('a switch is named by its line alone; on or off is its state', async () => {
    const user = userEvent.setup()
    const change = vi.fn()
    render(<SwitchLine checked={false} onCheckedChange={change} title="Follow it" note="Look for it" />)
    const sw = screen.getByRole('switch', { name: 'Follow it' })
    // Not 'Follow it, off': a screen reader says the state after the name.
    expect(sw).toHaveAttribute('aria-checked', 'false')
    expect(sw).toHaveAccessibleDescription('Look for it')
    await user.click(sw)
    expect(change).toHaveBeenCalledWith(true)
  })
})
