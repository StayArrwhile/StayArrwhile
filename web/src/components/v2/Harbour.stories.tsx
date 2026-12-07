import type { Meta, StoryObj } from '@storybook/react-vite'
import { Button, Dial } from '@/components/primitives'
import type { Flight } from './flight'
import { FlightCard } from './FlightCard'
import { Instrument, InstrumentStrip, NeedsYouCard, RequestCard, Trace } from './Instruments'
import { Page, PageHead, Section } from './Page'
import { SplitButton } from './SplitButton'

// The harbour's primitives (F25 phase 3, v0.3.3): one FlightCard in its
// three sizes (the same download on Home, the tray, Activity, Requests and
// its title's page), Needs you and request cards, the instrument strip,
// and a bridge page's head. Titles and people are the invented ones from
// docs/design/fixtures.md.
const meta: Meta = { title: 'Version 2/Harbour', parameters: { layout: 'padded' } }
export default meta
type Story = StoryObj

// The fixtures' clock, so the docked cards say today and yesterday (item 92).
const ctx = { timeZone: 'UTC', clock24: true, now: Date.UTC(2026, 10, 20, 10, 58) }
const atSea: Flight = {
  state: 'inflight',
  kind: 'film',
  id: 12,
  tmdbId: 812001,
  title: 'Northlight',
  href: '#northlight',
  progress: 0.62,
  etaS: 720,
  speedBps: 52_000_000,
  size: 60e9,
  sizeLeft: 22.8e9,
  quality: 'Remux-2160p',
  queueId: 41,
  client: 'qBittorrent',
  indexer: 'Jetty',
  score: 120,
  release: 'Northlight.2024.2160p.UHD.BluRay.REMUX-GRP',
}
const link = ({ className, children }: { className: string; children: React.ReactNode }) => (
  <a href="#northlight" className={className}>
    {children}
  </a>
)

/** The same download in all three sizes: the words are the same in each. */
export const ThreeSizes: Story = {
  render: () => (
    <div className="flex max-w-[640px] flex-col gap-4">
      <FlightCard flight={atSea} size="compact" ctx={ctx} renderLink={link} />
      <FlightCard
        flight={atSea}
        size="full"
        ctx={ctx}
        renderLink={link}
        actions={
          <>
            <Button variant="secondary" size="sm">
              Pause
            </Button>
            <Button variant="quiet" size="sm">
              Remove
            </Button>
          </>
        }
      />
      <FlightCard flight={atSea} size="row" ctx={ctx} />
    </div>
  ),
}

/** Every harbour state, compact. */
export const States: Story = {
  render: () => (
    <div className="grid max-w-[960px] grid-cols-2 gap-3">
      {(
        [
          {
            ...atSea,
            state: 'waiting',
            progress: undefined,
            reason: 'Waiting for a free slot in qBittorrent',
          },
          atSea,
          { ...atSea, paused: true },
          { ...atSea, state: 'taxiing', progress: 0.4, etaS: 60 },
          { ...atSea, state: 'delayed', reason: 'Sample only' },
          {
            ...atSea,
            state: 'landed',
            progress: undefined,
            quality: '2160p',
            at: Date.UTC(2026, 10, 20, 9, 5),
          },
          {
            ...atSea,
            state: 'landed',
            progress: undefined,
            upgrade: 'REPACK',
            at: Date.UTC(2026, 10, 19, 22, 20),
          },
          {
            ...atSea,
            state: 'lost',
            progress: undefined,
            reason: 'Something went wrong: it couldn’t be added.',
          },
        ] as Flight[]
      ).map((f, i) => (
        <FlightCard key={i} flight={f} size="compact" ctx={ctx} renderLink={link} />
      ))}
    </div>
  ),
}

/** What waits on a person, with its fix in place; and a request waiting for a yes. */
export const NeedsYou: Story = {
  render: () => (
    <div className="grid max-w-[960px] grid-cols-2 gap-3">
      <NeedsYouCard
        tone="error"
        title="Sample only"
        subject="Tinplate Coble"
        detail="The download holds only a sample of the film."
        image=""
        actions={
          <>
            <Button variant="primary" size="sm">
              Block and search again
            </Button>
            <Button variant="secondary" size="sm">
              Inspect files
            </Button>
          </>
        }
      />
      <RequestCard
        title="Saltmarsh"
        facts="Film · 2026 · 15"
        who="Asked by Sam · 2 h ago"
        status="2 of 5 films this week · With HD-1080p"
        actions={
          <>
            <SplitButton
              label="Approve: Saltmarsh"
              moreLabel="Approve Saltmarsh with…"
              onClick={() => {}}
              onMore={() => {}}
            >
              Approve
            </SplitButton>
            <Button variant="secondary">Decline</Button>
          </>
        }
      />
    </div>
  ),
}

/** The instruments in one strip: only limits keep dials; speed is a trace. */
export const Instruments: Story = {
  render: () => (
    <InstrumentStrip title="● Fair · 412 of 416 followed titles here">
      <Instrument
        label="Library pressure"
        value="4 wanted"
        note="2 below cutoff · 0 failed"
        visual={<Dial value={88} size={72} ticks={11} variant="barometer" label="Library pressure" />}
      />
      <Instrument
        label="Disk /media"
        value="4.1 TB free"
        note="7.9 of 12.0 TB used"
        visual={<Dial value={66} size={72} ticks={11} tone="brass" label="Disk" />}
      />
      <Instrument
        label="Speed"
        value="52.0 MB/s"
        note="The last half hour"
        visual={<Trace samples={[0, 0, 4, 12, 30, 52, 48, 50, 52, 51, 40, 52]} />}
      />
      <Instrument label="Indexers" value="3 of 4" note="1 resting; it comes back by itself." tone="warn" />
    </InstrumentStrip>
  ),
}

/** A bridge page: its title, the sentence that says how things stand, and its save rule. */
export const BridgePage: Story = {
  render: () => (
    <Page>
      <PageHead
        title="General"
        lede="Your server's name, the interface and its clock."
        saves="Changes save as you make them."
      />
      <Section title="Interface" note="what the household sees">
        <p className="t-body m-0 text-text-2">The fields of the section go here.</p>
      </Section>
    </Page>
  ),
}
