import { act, fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { BridgeNav } from './BridgeNav'
import { HeroTitle, longestWord, titleLength } from './Hero'
import { PosterCard } from './PosterCard'
import { PreviewCard, PreviewProvider, REST_PREVIEW_MS, usePreview } from './PreviewCard'
import { Rail } from './Rail'
import { SegmentedControl } from './SegmentedControl'
import { Sheet } from './Sheet'
import { Skeleton } from './Skeleton'
import { StatusChip } from './StatusChip'
import { MoreSheet, TabBar } from './TabBar'
import { TopBar } from './TopBar'

const dir = join(__dirname)

describe('stories', () => {
  // Every version 2 primitive has a story, as D2's do (docs/design/f25/plan.md).
  const components = readdirSync(dir)
    .filter((f) => f.endsWith('.tsx') && !f.includes('.stories.') && !f.includes('.test.'))
    .map((f) => f.replace('.tsx', ''))
    .filter((c) => c !== 'nav')
  const stories = readdirSync(dir)
    .filter((f) => f.endsWith('.stories.tsx'))
    .map((f) => readFileSync(join(dir, f), 'utf8'))
    .join('\n')
  it.each(components)('%s appears in a story', (c) => {
    expect(stories).toMatch(new RegExp(`from '\\./${c}'`))
  })
  // The plan's list of new primitives, by name.
  it.each([
    'TopBar',
    'StatusChip',
    'BridgeNav',
    'TabBar',
    'MoreSheet',
    'Sheet',
    'Hero',
    'Row',
    'Rail',
    'PosterCard',
    'StillCard',
    'TypeTile',
    'PreviewCard',
    'PeekSheet',
    'Skeleton',
    'Lede',
    'SegmentedControl',
    // v0.3.2 (the plan's list for the title pages; AddDialog is made of
    // SplitButton, SelectBox and SwitchLine, and lives with the feature).
    'MetaChips',
    'TitleLockup',
    'CopyPanel',
    'CastRow',
    'PersonCard',
    'DetailsList',
    'SeasonPicker',
    'EpisodeRow',
    'NextEpisode',
    'SplitButton',
    'SelectBox',
    'SwitchLine',
    'Steps',
    'CollectionBanner',
    'PageTabs',
    'Pill',
    'Menu',
    // v0.3.3 (the plan's list for Home, Activity, Requests and the bridge).
    'FlightCard',
    'NeedsYouCard',
    'RequestCard',
    'InstrumentStrip',
    'SettingsGroup',
    'OnThisPage',
    'HealthRow',
  ])('%s is drawn in a story', (name) => {
    expect(stories).toMatch(new RegExp(`<${name}[\\s/>]`))
  })
})

const names = ['Undertow', 'Northlight', 'Fathom', 'Kestrel', 'Wren']

function Posters() {
  return (
    <Rail
      label="Trending"
      items={names}
      itemKey={(n) => n}
      render={(n, _i, rail) => <PosterCard title={n} href={`#${n}`} rail={rail} />}
    />
  )
}

describe('Rail', () => {
  it('is one tab stop: only the current card can be tabbed to', () => {
    render(<Posters />)
    const links = screen.getAllByRole('link')
    expect(links.map((l) => l.getAttribute('tabindex'))).toEqual(['0', '-1', '-1', '-1', '-1'])
    expect(screen.getByRole('list', { name: 'Trending' })).toBeInTheDocument()
  })

  it('moves with the arrow keys, Home and End, and stops at the ends', async () => {
    const user = userEvent.setup()
    render(<Posters />)
    const links = screen.getAllByRole('link')
    Element.prototype.scrollIntoView = vi.fn()
    links[0]!.focus()
    await user.keyboard('{ArrowRight}')
    expect(links[1]).toHaveFocus()
    expect(links.map((l) => l.getAttribute('tabindex'))).toEqual(['-1', '0', '-1', '-1', '-1'])
    await user.keyboard('{End}')
    expect(links[4]).toHaveFocus()
    await user.keyboard('{ArrowRight}')
    expect(links[4]).toHaveFocus()
    await user.keyboard('{Home}')
    expect(links[0]).toHaveFocus()
    await user.keyboard('{ArrowLeft}')
    expect(links[0]).toHaveFocus()
  })

  it('lets Tab leave the rail in one press', async () => {
    const user = userEvent.setup()
    render(
      <>
        <Posters />
        <button type="button">After</button>
      </>,
    )
    await user.tab()
    expect(screen.getAllByRole('link')[0]).toHaveFocus()
    await user.tab()
    expect(screen.getByRole('button', { name: 'After' })).toHaveFocus()
  })

  it('remembers where it was when focus comes back', async () => {
    const user = userEvent.setup()
    render(
      <>
        <Posters />
        <button type="button">After</button>
      </>,
    )
    Element.prototype.scrollIntoView = vi.fn()
    await user.tab()
    await user.keyboard('{ArrowRight}{ArrowRight}')
    await user.tab()
    await user.tab({ shift: true })
    expect(screen.getAllByRole('link')[2]).toHaveFocus()
  })
})

function Card({ name }: { name: string }) {
  const preview = usePreview(name, name, () => (
    <PreviewCard title={name}>
      <button type="button">Add {name}</button>
    </PreviewCard>
  ))
  return <PosterCard title={name} href={`#${name}`} interaction={preview.handlers} lifted={preview.lifted} />
}

describe('PreviewCard', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())
  const mouse = { pointerType: 'mouse' }

  it('opens after the pointer has rested for 350 ms, not before', () => {
    render(
      <PreviewProvider>
        <Card name="Fathom" />
      </PreviewProvider>,
    )
    const poster = screen.getByRole('link', { name: 'Fathom' })
    fireEvent.pointerEnter(poster, mouse)
    act(() => void vi.advanceTimersByTime(REST_PREVIEW_MS - 10))
    expect(screen.queryByRole('group', { name: 'About Fathom' })).toBeNull()
    act(() => void vi.advanceTimersByTime(20))
    expect(screen.getByRole('group', { name: 'About Fathom' })).toBeInTheDocument()
    expect(poster).toHaveAttribute('data-lifted', 'true')
  })

  it('sweeping across posters sets nothing off', () => {
    render(
      <PreviewProvider>
        <Card name="Fathom" />
        <Card name="Kestrel" />
      </PreviewProvider>,
    )
    for (const name of ['Fathom', 'Kestrel', 'Fathom']) {
      const poster = screen.getByRole('link', { name })
      fireEvent.pointerEnter(poster, mouse)
      act(() => void vi.advanceTimersByTime(200))
      fireEvent.pointerLeave(poster, mouse)
    }
    act(() => void vi.advanceTimersByTime(1000))
    expect(screen.queryByRole('group')).toBeNull()
  })

  it('closes when the pointer leaves', () => {
    render(
      <PreviewProvider>
        <Card name="Fathom" />
      </PreviewProvider>,
    )
    const poster = screen.getByRole('link', { name: 'Fathom' })
    fireEvent.pointerEnter(poster, mouse)
    act(() => void vi.advanceTimersByTime(REST_PREVIEW_MS))
    fireEvent.pointerLeave(poster, mouse)
    act(() => void vi.advanceTimersByTime(200))
    expect(screen.queryByRole('group', { name: 'About Fathom' })).toBeNull()
  })

  it('never opens for a finger', () => {
    render(
      <PreviewProvider>
        <Card name="Fathom" />
      </PreviewProvider>,
    )
    fireEvent.pointerEnter(screen.getByRole('link', { name: 'Fathom' }), { pointerType: 'touch' })
    act(() => void vi.advanceTimersByTime(1000))
    expect(screen.queryByRole('group')).toBeNull()
  })

  it('opens at once on keyboard focus, Escape closes it and focus stays on the poster', () => {
    render(
      <PreviewProvider>
        <Card name="Fathom" />
      </PreviewProvider>,
    )
    const poster = screen.getByRole('link', { name: 'Fathom' })
    act(() => poster.focus())
    expect(screen.getByRole('group', { name: 'About Fathom' })).toBeInTheDocument()
    fireEvent.keyDown(poster, { key: 'Escape' })
    expect(screen.queryByRole('group', { name: 'About Fathom' })).toBeNull()
    expect(poster).toHaveFocus()
  })

  it('Down moves into the card and Escape comes back to the poster', () => {
    render(
      <PreviewProvider>
        <Card name="Fathom" />
      </PreviewProvider>,
    )
    const poster = screen.getByRole('link', { name: 'Fathom' })
    act(() => poster.focus())
    fireEvent.keyDown(poster, { key: 'ArrowDown' })
    const add = screen.getByRole('button', { name: 'Add Fathom' })
    expect(add).toHaveFocus()
    fireEvent.keyDown(add, { key: 'Escape' })
    expect(poster).toHaveFocus()
    expect(screen.queryByRole('group', { name: 'About Fathom' })).toBeNull()
  })

  it('follows its poster while it is open: Ask becomes Asked, and the card stays', () => {
    function AskCard() {
      const [asked, setAsked] = useState(false)
      const preview = usePreview('Fathom', 'Fathom', () => (
        <PreviewCard title="Fathom">
          {asked ? (
            <button type="button" key="asked">
              Asked
            </button>
          ) : (
            <button type="button" key="ask" onClick={() => setAsked(true)}>
              Ask
            </button>
          )}
        </PreviewCard>
      ))
      return <PosterCard title="Fathom" href="#f" interaction={preview.handlers} lifted={preview.lifted} />
    }
    render(
      <PreviewProvider>
        <AskCard />
      </PreviewProvider>,
    )
    act(() => screen.getByRole('link', { name: 'Fathom' }).focus())
    const card = screen.getByRole('group', { name: 'About Fathom' })
    const ask = within(card).getByRole('button', { name: 'Ask' })
    act(() => ask.focus())
    // The pressed button is replaced, so focus goes nowhere: the card stays
    // and shows what the poster now says.
    fireEvent.click(ask)
    expect(
      within(screen.getByRole('group', { name: 'About Fathom' })).getByRole('button', { name: 'Asked' }),
    ).toBeInTheDocument()
    act(() => void vi.advanceTimersByTime(1000))
    expect(screen.getByRole('group', { name: 'About Fathom' })).toBeInTheDocument()
  })

  it('opens nothing when it is off (a phone: a tap peeks instead)', () => {
    render(
      <PreviewProvider off>
        <Card name="Fathom" />
      </PreviewProvider>,
    )
    const poster = screen.getByRole('link', { name: 'Fathom' })
    fireEvent.pointerEnter(poster, mouse)
    act(() => void vi.advanceTimersByTime(1000))
    act(() => poster.focus())
    expect(screen.queryByRole('group')).toBeNull()
  })
})

describe('SegmentedControl', () => {
  function Views() {
    const [v, setV] = useState('rows')
    return (
      <SegmentedControl
        label="View"
        value={v}
        onChange={setV}
        items={[
          { value: 'rows', label: 'Rows' },
          { value: 'grid', label: 'Grid', name: 'Poster grid' },
          { value: 'table', label: 'Table', name: 'Dense table' },
        ]}
      />
    )
  }
  it('is a group of buttons, the chosen one pressed', async () => {
    const user = userEvent.setup()
    render(<Views />)
    const group = screen.getByRole('group', { name: 'View' })
    expect(within(group).getByRole('button', { name: 'Rows' })).toHaveAttribute('aria-pressed', 'true')
    await user.click(within(group).getByRole('button', { name: 'Dense table' }))
    expect(within(group).getByRole('button', { name: 'Dense table' })).toHaveAttribute('aria-pressed', 'true')
    expect(within(group).getByRole('button', { name: 'Rows' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('is a nav of links with aria-current when each choice has an address', () => {
    render(
      <SegmentedControl
        label="Indexers pages"
        value="settings"
        items={[
          { value: 'indexers', label: 'Indexers', href: '/indexers' },
          { value: 'settings', label: 'Indexer settings', href: '/settings/indexers' },
        ]}
        renderLink={(it, props, children) => (
          <a href={it.href} {...props}>
            {children}
          </a>
        )}
      />,
    )
    const nav = screen.getByRole('navigation', { name: 'Indexers pages' })
    expect(within(nav).getByRole('link', { name: 'Indexer settings' })).toHaveAttribute(
      'aria-current',
      'page',
    )
    expect(within(nav).getByRole('link', { name: 'Indexers' })).not.toHaveAttribute('aria-current')
  })
})

describe('Sheet', () => {
  function Demo() {
    const [open, setOpen] = useState(false)
    return (
      <>
        <button type="button" onClick={() => setOpen(true)}>
          Filters
        </button>
        <Sheet open={open} onOpenChange={setOpen} title="Filters">
          <button type="button">Inside</button>
        </Sheet>
      </>
    )
  }
  it('is a named dialog, and Escape closes it and gives focus back to what opened it', async () => {
    const user = userEvent.setup()
    render(<Demo />)
    const opener = screen.getByRole('button', { name: 'Filters' })
    await user.click(opener)
    expect(screen.getByRole('dialog', { name: 'Filters' })).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(opener).toHaveFocus()
  })
})

describe('shell primitives', () => {
  it('TopBar marks the current page and names its search button', () => {
    render(
      <TopBar
        mode="solid"
        home={<a href="#home">StayArrwhile home</a>}
        items={[
          { to: '/', label: 'Home' },
          { to: '/discover', label: 'Discover', current: true },
        ]}
        onSearch={() => undefined}
        searchKey="Ctrl K"
        searchShortcut="Control+K"
        account={<button type="button">Account</button>}
      />,
    )
    const nav = screen.getByRole('navigation', { name: 'Main' })
    expect(within(nav).getByRole('link', { name: 'Discover' })).toHaveAttribute('aria-current', 'page')
    expect(within(nav).getByRole('link', { name: 'Home' })).not.toHaveAttribute('aria-current')
    expect(screen.getByRole('button', { name: /^Search/ })).toHaveAttribute('aria-keyshortcuts', 'Control+K')
  })

  it('StatusChip says what is going on in words, or that all is calm', () => {
    const { rerender } = render(
      <StatusChip
        parts={[
          { tone: 'progress', count: 4, words: 'at sea' },
          { tone: 'warn', count: 3, words: 'need you' },
        ]}
      >
        <p>tray</p>
      </StatusChip>,
    )
    expect(
      screen.getByRole('button', { name: 'Status: 4 at sea, 3 need you. Open the tray' }),
    ).toBeInTheDocument()
    rerender(
      <StatusChip parts={[]}>
        <p>tray</p>
      </StatusChip>,
    )
    expect(screen.getByRole('button', { name: 'Status: All calm. Open the tray' })).toHaveTextContent(
      '● Calm',
    )
  })

  it('BridgeNav groups its pages, marks the current one and says its notes in words', () => {
    render(
      <BridgeNav
        groups={[
          {
            label: 'Now',
            items: [
              { to: '/activity', label: 'Activity', current: true },
              {
                to: '/requests',
                label: 'Requests',
                note: { tone: 'warn', text: '1 waiting', said: '1 request waiting' },
              },
            ],
          },
        ]}
      />,
    )
    const nav = screen.getByRole('navigation', { name: 'The bridge' })
    expect(within(nav).getByRole('group', { name: 'Now' })).toBeInTheDocument()
    expect(within(nav).getByRole('link', { name: 'Activity' })).toHaveAttribute('aria-current', 'page')
    const requests = within(nav).getByRole('link', { name: /Requests/ })
    expect(requests).toHaveTextContent('▲ 1 waiting')
    expect(requests).toHaveTextContent('(1 request waiting)')
  })

  it('TabBar has links and a More button; the current tab carries aria-current', async () => {
    const user = userEvent.setup()
    const more = vi.fn()
    render(
      <TabBar
        items={[
          { to: '/', label: 'Home', current: true },
          { to: '/activity', label: 'Activity', badge: { count: 4, said: '4 at sea' } },
          { label: 'More', onSelect: more, expanded: false },
        ]}
      />,
    )
    const nav = screen.getByRole('navigation', { name: 'Main' })
    expect(within(nav).getByRole('link', { name: 'Home' })).toHaveAttribute('aria-current', 'page')
    expect(within(nav).getByRole('link', { name: /Activity/ })).toHaveTextContent('(4 at sea)')
    await user.click(within(nav).getByRole('button', { name: 'More' }))
    expect(more).toHaveBeenCalled()
  })

  it('MoreSheet lists its groups and closes when something is chosen', async () => {
    const user = userEvent.setup()
    const out = vi.fn()
    const change = vi.fn()
    render(
      <MoreSheet
        open
        onOpenChange={change}
        groups={[
          { items: [{ to: '/requests', label: 'Requests' }] },
          { label: 'The bridge', items: [{ to: '/indexers', label: 'Indexers' }] },
          { label: 'H', items: [{ label: 'Sign out', onSelect: out }] },
        ]}
      />,
    )
    const sheet = screen.getByRole('dialog', { name: 'More' })
    expect(within(sheet).getByRole('group', { name: 'The bridge' })).toBeInTheDocument()
    await user.click(within(sheet).getByRole('button', { name: 'Sign out' }))
    expect(out).toHaveBeenCalled()
    expect(change).toHaveBeenCalledWith(false)
  })
})

describe('Hero and Skeleton', () => {
  it('sizes a title by its length', () => {
    expect(titleLength('Kestrel')).toBe('s')
    expect(titleLength('The Lighthouse Keepers')).toBe('m')
    expect(titleLength('The Unlikely Voyage of the Saltwater Kings')).toBe('l')
    render(<HeroTitle>The Lighthouse Keepers</HeroTitle>)
    expect(screen.getByRole('heading', { level: 2, name: 'The Lighthouse Keepers' })).toHaveAttribute(
      'data-len',
      'm',
    )
  })

  it('tells the title its longest word, so it is sized to fit one line of its column', () => {
    expect(longestWord('Northlight')).toBe(10)
    expect(longestWord('The Harbour Crossing')).toBe(8)
    expect(longestWord('Up')).toBe(4)
    expect(longestWord('Saltwater-Kings')).toBe(9)
    render(<HeroTitle>Northlight</HeroTitle>)
    expect(screen.getByRole('heading', { name: 'Northlight' }).style.getPropertyValue('--hero-word')).toBe(
      '10',
    )
  })

  it('keeps the name for screen readers when logo art stands in', () => {
    render(<HeroTitle logo="/logo.png">Northlight</HeroTitle>)
    expect(screen.getByRole('img', { name: 'Northlight' })).toBeInTheDocument()
  })

  it('skeletons are decorative', () => {
    const { container } = render(
      <>
        <Skeleton shape="row" />
        <Skeleton shape="hero" />
        <Skeleton shape="text" />
      </>,
    )
    for (const el of container.querySelectorAll('[data-skeleton]')) {
      expect(el).toHaveAttribute('aria-hidden', 'true')
    }
  })
})

describe('PosterCard', () => {
  it('says its status as a symbol and a word, and speaks as one sentence', () => {
    render(
      <PosterCard
        title="Fathom"
        meta="2026 · ★ 7.1"
        badge={{ tone: 'idle', text: 'Out 26 Nov' }}
        hint="film"
        href="#fathom"
      />,
    )
    // Its name is what it shows, in reading order, then the hint: every
    // word on the card is in the name (WCAG 2.5.3, label in name).
    const link = screen.getByRole('link', { name: 'Fathom, Out 26 Nov, 2026 · ★ 7.1, film' })
    expect(link).toHaveTextContent('○')
    expect(link).toHaveTextContent('Out 26 Nov')
    // No button under the poster: the card is one link.
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('has every word it shows in its name, in order (label in name)', () => {
    render(
      <>
        <PosterCard
          title="Fathom"
          meta="2026 · ★ 7.1"
          badge={{ tone: 'idle', text: 'Out 26 Nov' }}
          hint="film"
          href="#fathom"
        />
        <PosterCard title="Kestrel" badge={{ tone: 'ok', text: 'Docked' }} hint="2024 film" href="#kestrel" />
        <PosterCard title="Undertow" meta="S2E5 · Low Water" href="#undertow" />
      </>,
    )
    // What axe's label-content-name-mismatch rule does (checked in the
    // browser by the e2e suite): the card's own text, without what is
    // hidden from a screen reader and without punctuation, must be one
    // run of words inside its name. The parts need spaces between them.
    const words = (t: string) =>
      t
        .toLowerCase()
        .replace(/[^a-z0-9· ]/g, '')
        .replace(/ +/g, ' ')
        .trim()
    const links = screen.getAllByRole('link')
    expect(links).toHaveLength(3)
    for (const link of links) {
      const copy = link.cloneNode(true) as HTMLElement
      copy.querySelectorAll('[aria-hidden="true"]').forEach((n) => n.remove())
      expect(words(link.getAttribute('aria-label')!)).toContain(words(copy.textContent!))
    }
    expect(links.map((l) => l.getAttribute('aria-label'))).toEqual([
      'Fathom, Out 26 Nov, 2026 · ★ 7.1, film',
      'Kestrel, Docked, 2024 film',
      'Undertow, S2E5 · Low Water',
    ])
  })
})
