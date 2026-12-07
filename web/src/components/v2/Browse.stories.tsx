import type { Meta, StoryObj } from '@storybook/react-vite'
import { useState } from 'react'
import { buttonClass } from '@/components/primitives'
import { Hero, HeroTitle } from './Hero'
import { Lede } from './Lede'
import { PeekSheet } from './PeekSheet'
import { Badge, Chip, Chips, PosterCard, StillCard, type CardBadge } from './PosterCard'
import { PreviewCard, PreviewProvider, usePreview } from './PreviewCard'
import { Rail, Row } from './Rail'
import { SegmentedControl } from './SegmentedControl'
import { Sheet } from './Sheet'
import { Skeleton } from './Skeleton'
import { TypeTile } from './TypeTile'

// The browse primitives (F25, v0.3.0): Hero, Row and Rail, the version 2
// poster, still and type tile, the preview card and peek sheet, skeletons,
// the lede and the segmented control. Artwork here is CSS geometry; the
// app shows TMDB's and the Cover Art Archive's.
const meta: Meta = { title: 'Version 2/Browse', parameters: { layout: 'padded' } }
export default meta
type Story = StoryObj

// Titles from docs/design/fixtures.md (all invented).
const titles = [
  'Undertow',
  'Northlight',
  'Fathom',
  'Halcyon Road',
  'Glass Harbour',
  'Wren',
  'Saltmarsh',
  'Signal Fires',
  'Copper Moon',
]
// The poster badge vocabulary (item 107, DESIGN-SYSTEM §13).
const badges: CardBadge[] = [
  { tone: 'idle', text: 'Not here' },
  { tone: 'ok', text: 'Here' },
  { tone: 'idle', text: 'Out 26 Nov' },
  { tone: 'progress', text: 'Unloading' },
  { tone: 'progress', text: 'Partly here' },
  { tone: 'progress', text: 'Asked' },
  { tone: 'warn', text: 'Wanted' },
  { tone: 'warn', text: 'Needs you' },
  { tone: 'progress', text: 'At sea 62%' },
]

/** One poster in each state: the badge is always a symbol and a word. */
export const Posters: Story = {
  render: () => (
    <div className="flex flex-wrap gap-4">
      {titles.map((t, i) => (
        <PosterCard
          key={t}
          title={t}
          meta={i % 2 ? '2025 · ★ 7.4' : '2 hours ago · Blu-ray 1080p'}
          artIndex={i}
          badge={badges[i % badges.length]}
          progress={i === 8 ? 0.62 : undefined}
          href="#title"
          hint="film"
        />
      ))}
    </div>
  ),
}

/** Square covers (music) and a 16:9 still (Series' Next episodes). */
export const CoversAndStills: Story = {
  render: () => (
    <div className="flex flex-wrap items-start gap-4">
      <PosterCard
        shape="square"
        title="Brightwater"
        meta="The Northern Arc"
        badge={{ tone: 'ok', text: 'Here' }}
        href="#album"
      />
      <PosterCard
        shape="square"
        title="Nightswimmer"
        meta="Halden"
        artIndex={2}
        badge={{ tone: 'warn', text: 'Wanted' }}
        href="#album"
      />
      <StillCard
        title="Undertow"
        meta="S2E5 · Low Water"
        artIndex={1}
        badge={{ tone: 'idle', text: 'Today 21:00' }}
        href="#series"
      />
    </div>
  ),
}

/** Badges and chips on their own; `onArt` puts a chip on the strong scrim. */
export const BadgesAndChips: Story = {
  render: () => (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap gap-2 rounded-card p-4" style={{ background: 'var(--play)' }}>
        {badges.map((b) => (
          <Badge key={b.text} badge={b} />
        ))}
      </div>
      <Chips>
        <Chip>2025</Chip>
        <Chip>12A</Chip>
        <Chip>1 h 58 min</Chip>
        <Chip>★ 7.5</Chip>
      </Chips>
      <div className="rounded-card p-4" style={{ background: 'var(--play)' }}>
        <Chips>
          <Chip onArt>2025</Chip>
          <Chip onArt>12A</Chip>
          <Chip onArt>Drama</Chip>
        </Chips>
      </div>
    </div>
  ),
}

function Poster({ title, i }: { title: string; i: number }) {
  const preview = usePreview(`story-${i}`, title, () => (
    <PreviewCard title={title}>
      <Chips>
        <Chip>2026</Chip>
        <Chip>Film</Chip>
        <Chip>★ 7.1</Chip>
      </Chips>
      <Badge badge={badges[i % badges.length]!} className="self-start !bg-panel-active" />
      <p className="m-0 text-[13px] leading-normal">A salvage crew dives a wreck that is not on any chart.</p>
      <div className="flex gap-2.5">
        <button type="button" className={buttonClass('primary', 'sm', 'rounded-control')}>
          Add
        </button>
        <a href="#details" className={buttonClass('ghost', 'sm', 'rounded-control border-line-strong')}>
          Details
        </a>
      </div>
    </PreviewCard>
  ))
  return (
    <PosterCard
      title={title}
      meta="2026 · ★ 7.1"
      artIndex={i}
      badge={badges[i % badges.length]}
      href="#title"
      interaction={preview.handlers}
      lifted={preview.lifted}
    />
  )
}

/**
 * A row: a heading, a note, See all, and a rail. Left and Right move along
 * the rail, Tab leaves it. Rest the pointer on a poster for 350 ms, or
 * focus it, and its preview card opens; Escape closes it.
 */
export const RowWithARailAndPreviews: Story = {
  parameters: { layout: 'fullscreen' },
  render: () => (
    <PreviewProvider>
      <div className="flex flex-col gap-[var(--row-gap)] py-8">
        <Row title="Trending this week" more={<a href="#all">See all ›</a>}>
          <Rail
            label="Trending this week"
            items={[...titles, ...titles]}
            itemKey={(_t, i) => i}
            render={(t, i, rail) => (
              <span className="contents">
                <RailPoster title={t} i={i} rail={rail} />
              </span>
            )}
          />
        </Row>
        <Row title="Studios and networks">
          <Rail
            label="Studios and networks"
            items={['Tidewater Pictures', 'Channel North', 'Pier Hall Films', 'Lantern Animation']}
            itemKey={(t) => t}
            render={(t, i, rail) => (
              <TypeTile name={t} note={`${9 - i * 2} films here`} href="#studio" rail={rail} />
            )}
          />
        </Row>
      </div>
    </PreviewProvider>
  ),
}

function RailPoster({
  title,
  i,
  rail,
}: {
  title: string
  i: number
  rail: Parameters<typeof PosterCard>[0]['rail']
}) {
  const preview = usePreview(`rail-${i}`, title, () => (
    <PreviewCard title={title}>
      <p className="m-0 text-[13px] leading-normal">The facts and the one action, before you commit.</p>
    </PreviewCard>
  ))
  return (
    <PosterCard
      title={title}
      meta="2025 · ★ 7.4"
      artIndex={i}
      badge={badges[i % badges.length]}
      href="#title"
      rail={rail}
      interaction={preview.handlers}
      lifted={preview.lifted}
    />
  )
}

/** A preview card with its poster, outside a rail. */
export const PreviewOnAPoster: Story = {
  render: () => (
    <PreviewProvider>
      <div className="flex min-h-[520px] gap-4">
        <Poster title="Fathom" i={2} />
        <Poster title="Kestrel" i={4} />
      </div>
    </PreviewProvider>
  ),
}

/** The preview card on its own. */
export const PreviewCardAlone: Story = {
  render: () => (
    <PreviewCard title="Fathom">
      <Chips>
        <Chip>2026</Chip>
        <Chip>12A</Chip>
        <Chip>2 h 4 min</Chip>
      </Chips>
      <Badge badge={{ tone: 'idle', text: 'Out 26 Nov' }} className="self-start !bg-panel-active" />
      <p className="m-0 text-[13px] leading-normal">A salvage crew dives a wreck that is not on any chart.</p>
    </PreviewCard>
  ),
}

function Peek() {
  const [open, setOpen] = useState(true)
  return (
    <div className="min-h-[520px]">
      <button
        type="button"
        onClick={() => setOpen(true)}
        className={buttonClass('secondary', 'md', 'rounded-control')}
      >
        Tap a poster
      </button>
      <PeekSheet
        open={open}
        onOpenChange={setOpen}
        title="Fathom"
        facts={
          <>
            <Chips>
              <Chip>2026</Chip>
              <Chip>12A</Chip>
              <Chip>★ 7.1</Chip>
            </Chips>
            <Badge badge={{ tone: 'idle', text: 'Out 26 Nov' }} className="!bg-panel-active" />
          </>
        }
        actions={
          <>
            <button type="button" className={buttonClass('primary', 'md', 'rounded-control')}>
              Add
            </button>
            <a href="#details" className={buttonClass('ghost', 'md', 'rounded-control border-line-strong')}>
              Details
            </a>
          </>
        }
      >
        A salvage crew dives a wreck that is not on any chart.
      </PeekSheet>
    </div>
  )
}

/** The peek sheet: the preview card for a touch screen. */
export const PeekSheetOpen: Story = { render: () => <Peek /> }

function SheetDemo({ from }: { from: 'bottom' | 'side' | 'center' }) {
  const [open, setOpen] = useState(true)
  return (
    <div className="min-h-[520px]">
      <button
        type="button"
        onClick={() => setOpen(true)}
        className={buttonClass('secondary', 'md', 'rounded-control')}
      >
        Open the sheet
      </button>
      <Sheet
        open={open}
        onOpenChange={setOpen}
        title="Filters"
        from={from}
        footer={
          <button
            type="button"
            onClick={() => setOpen(false)}
            className={buttonClass('primary', 'md', 'flex-1 rounded-control')}
          >
            Show 42 films
          </button>
        }
      >
        <p className="t-body m-0">
          A sheet is a dialog on the raised surface: focus moves in, Escape closes it, and focus goes back to
          what opened it.
        </p>
      </Sheet>
    </div>
  )
}

/** A sheet from the bottom (a phone), down the side (a computer) and in the middle (a title). */
export const SheetFromTheBottom: Story = { render: () => <SheetDemo from="bottom" /> }
export const SheetDownTheSide: Story = { render: () => <SheetDemo from="side" /> }
export const SheetInTheMiddle: Story = { render: () => <SheetDemo from="center" /> }

/**
 * Hero: artwork edge to edge, the words on a scrim. The second is the
 * worst case, bright artwork: the words still read.
 */
export const HeroOnDarkAndBrightArtwork: Story = {
  parameters: { layout: 'fullscreen' },
  render: () => (
    <div className="flex flex-col gap-6">
      {[
        'linear-gradient(180deg, var(--hero) 0%, var(--hero-deep) 100%)',
        'repeating-linear-gradient(60deg, var(--play) 0 40px, var(--play-light) 40px 80px)',
      ].map((bg) => (
        <div key={bg} className="relative">
          <span aria-hidden="true" className="absolute inset-0" style={{ background: bg }} />
          <Hero height="short" className="!bg-transparent">
            <Badge badge={{ tone: 'ok', text: 'Docked 2 hours ago' }} className="h-[26px] !text-[13px]" />
            <HeroTitle>Glass Harbour</HeroTitle>
            <Chips>
              <Chip onArt>2025</Chip>
              <Chip onArt>12A</Chip>
              <Chip onArt>1 h 58 min</Chip>
            </Chips>
            <p className="t-lead m-0 max-w-[56ch] max-wide:hidden">
              A harbourmaster's daughter finds that her father's ledgers don't add up.
            </p>
            <div className="flex gap-2.5">
              <a href="#play" className={buttonClass('play', 'lg', 'rounded-control')}>
                Play on Plex
              </a>
              <a href="#details" className={buttonClass('onart', 'lg', 'rounded-control')}>
                Details
              </a>
            </div>
          </Hero>
        </div>
      ))}
    </div>
  ),
}

/** A hero's title scales by its length: 64, 52 and 40 px. */
export const HeroTitleByLength: Story = {
  render: () => (
    <div className="flex flex-col gap-4">
      <HeroTitle>Kestrel</HeroTitle>
      <HeroTitle>The Lighthouse Keepers</HeroTitle>
      <HeroTitle>The Unlikely Voyage of the Saltwater Kings</HeroTitle>
    </div>
  ),
}

/** Skeletons: a hero, a row, cards, a still, a tile and text. They shimmer unless motion is off. */
export const Skeletons: Story = {
  render: () => (
    <div className="flex flex-col gap-6">
      <span role="status" className="sr-only">
        Loading…
      </span>
      <Skeleton shape="hero" className="!h-[160px] !rounded-card" />
      <Skeleton shape="row" count={6} />
      <div className="flex gap-4">
        <Skeleton shape="card" />
        <Skeleton shape="square" />
        <Skeleton shape="still" />
        <Skeleton shape="tile" />
      </div>
      <Skeleton shape="text" lines={3} className="w-80" />
    </div>
  ),
}

/** The lede: the sentence that opens a page, and its quiet form under a title. */
export const Ledes: Story = {
  render: () => (
    <div className="flex flex-col gap-4">
      <Lede>Four downloads are at sea at 52 MB/s. Two things need you.</Lede>
      <div className="flex flex-col gap-2">
        <h1 className="t-page m-0">Films</h1>
        <Lede quiet>416 films. 4 are wanted, 1 is at sea and 2 aren't out yet.</Lede>
      </div>
    </div>
  ),
}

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

/** A segmented control: buttons for a choice on the page, links between addresses. */
export const SegmentedControls: Story = {
  render: () => (
    <div className="flex flex-col items-start gap-6">
      <Views />
      <SegmentedControl
        label="Library"
        value="/films"
        items={[
          { value: '/films', label: 'Films', href: '#films' },
          { value: '/series', label: 'Series', href: '#series' },
          { value: '/music', label: 'Music', href: '#music' },
        ]}
        renderLink={(it, props, children) => (
          <a href={it.href} {...props}>
            {children}
          </a>
        )}
      />
    </div>
  ),
}

/** Type tiles: a studio or network as its name. No logos. */
export const TypeTiles: Story = {
  render: () => (
    <div className="flex flex-wrap gap-4">
      <TypeTile name="Tidewater Pictures" note="9 films here" href="#studio" />
      <TypeTile name="Channel North" note="6 series here" href="#network" />
      <TypeTile name="The Lantern Animation Company of the North" note="1 film here" href="#studio" />
    </div>
  ),
}
