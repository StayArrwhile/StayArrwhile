import fixtures from '@fixtures/fixtures.json'
import type { Meta, StoryObj } from '@storybook/react-vite'
import { AddCard, PosterCard } from './PosterCard'

const meta: Meta<typeof PosterCard> = {
  title: 'Primitives/PosterCard',
  component: PosterCard,
  args: { title: 'Glass Harbour', status: 'Bluray-1080p · 11.2 GB', tag: { text: '✓ 1080p', tone: 'ok' } },
}
export default meta
type Story = StoryObj<typeof PosterCard>

export const Imported: Story = {}
export const Downloading: Story = {
  args: {
    title: 'Undertow',
    status: 'S2E4 · eta 00:48 · qBit',
    progress: 0.62,
    tag: { text: '↓ 62%', tone: 'progress' },
    artIndex: 1,
  },
}
export const Wanted: Story = {
  args: {
    title: 'Northlight',
    status: '0 accepted · retry 2h',
    tag: { text: '▲ WANTED', tone: 'warn' },
    artIndex: 2,
  },
}
export const Request: Story = {
  args: {
    title: 'Halcyon Road',
    status: 'approved · digital Tue 24',
    tag: { text: 'REQ · MIA', tone: 'idle' },
    artIndex: 3,
  },
}
export const Placeholder: Story = { args: { placeholder: true, title: '' } }
/** Square artwork for albums (phase 8). */
export const Album: Story = {
  args: {
    square: true,
    title: 'Nightswimmer',
    status: 'The Northern Arc · out Wed 25 Nov',
    tag: { text: '◷ WED 25 NOV', tone: 'idle' },
    artIndex: 4,
  },
}

/** The Downloading rail from the fixtures. */
export const Rail: Story = {
  render: () => (
    <div className="flex gap-4 overflow-x-auto pb-2">
      {fixtures.downloading.map((d, i) => (
        <PosterCard
          key={d.title}
          title={d.title}
          status={`${d.detail} · eta ${d.eta}`}
          progress={d.progress}
          tag={{ text: `↓ ${Math.round(d.progress * 100)}%`, tone: 'progress' }}
          artIndex={i}
        />
      ))}
    </div>
  ),
}

export const EmptyRail: Story = {
  render: () => (
    <div className="flex gap-4 overflow-x-auto pb-2">
      <AddCard label="Add a title" note="opens search" onClick={() => {}} />
      {Array.from({ length: 4 }, (_, i) => (
        <PosterCard key={i} title="" placeholder artIndex={i} />
      ))}
    </div>
  ),
}

/** Discover (F2): 128×192 below 640 px, with the household's state as symbol and word. */
export const Discover: Story = {
  args: {
    compact: true,
    title: 'Saltmarsh',
    status: '2026 · ★ 7.3',
    tag: { text: '◐ ASKED', tone: 'progress' },
    artIndex: 1,
  },
}

/**
 * v0.2.4: `fluid` fills its column at 2:3 below 640 px, so a phone grid has
 * two posters a row (Films, Series). 176 px wide from 640 px.
 */
export const FluidPhoneGrid: Story = {
  render: () => (
    <div className="grid w-[358px] grid-cols-2 gap-4">
      {['Wren', 'Kite Season', 'Little Thunder', 'Saltmarsh'].map((t, i) => (
        <PosterCard
          key={t}
          fluid
          title={t}
          status="2026 · not monitored"
          artIndex={i}
          tag={i % 3 === 0 ? { text: '▲ WANTED', tone: 'warn' } : undefined}
        />
      ))}
    </div>
  ),
}
