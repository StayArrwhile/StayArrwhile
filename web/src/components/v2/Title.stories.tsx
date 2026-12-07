import type { Meta, StoryObj } from '@storybook/react-vite'
import { useState } from 'react'
import { CastRow, PersonCard } from './Cast'
import { CopyPanel, FactChips } from './CopyPanel'
import { Hero } from './Hero'
import { EpisodeRow, SeasonFacts, SeasonPicker, type SeasonCard } from './Seasons'
import { Menu, SelectBox, SplitButton, SwitchLine } from './SplitButton'
import {
  CollectionBanner,
  DetailsList,
  MetaChips,
  NextEpisode,
  PageTabs,
  Pill,
  QuietGroup,
  Steps,
  TitleLockup,
} from './Title'

// The title-page primitives (F25 phase 2, v0.3.2; field notes F24 and item
// 56): the pill, the lockup and its facts, the page's tabs, "Your copy",
// cast and crew, the details list, the season picker and episode row, the
// next episode, the request's steps, the collection banner, and the split
// button with the fields of "Add with…". Titles and people are the
// invented ones from docs/design/fixtures.md.
const meta: Meta = { title: 'Version 2/Title', parameters: { layout: 'padded' } }
export default meta
type Story = StoryObj

/** Every status is a symbol and words; `onArt` stands it on the strong scrim. */
export const Pills: Story = {
  render: () => (
    <div className="flex flex-wrap gap-2.5">
      <Pill tone="ok">In your library · cutoff met</Pill>
      <Pill tone="progress">At sea · 62%</Pill>
      <Pill tone="warn">Wanted · not here yet</Pill>
      <Pill tone="idle">Out 26 Nov</Pill>
      <Pill tone="error">Not found</Pill>
    </div>
  ),
}

/** A title's hero: the pill, the lockup scaled to its length, the facts as chips, one primary action. */
export const HeroWords: Story = {
  render: () => (
    <Hero height="tall">
      <Pill tone="ok" onArt>
        In your library · cutoff met
      </Pill>
      <TitleLockup title="Northlight" />
      <MetaChips items={['2024', '12A', '1 h 52 min', 'Drama', '★ 7.4']} />
      <SplitButton
        onClick={() => undefined}
        moreLabel="Add Northlight with…"
        onMore={() => undefined}
        size="lg"
      >
        Add
      </SplitButton>
    </Hero>
  ),
}

/** A long title is smaller, and never breaks inside a word. */
export const LongTitle: Story = {
  render: () => (
    <Hero height="short">
      <TitleLockup title="The Extraordinary Voyage of the Halcyon Road" as="h2" />
      <MetaChips items={['2026', '', undefined, 'Adventure']} />
    </Hero>
  ),
}

function Tabs() {
  const [tab, setTab] = useState('episodes')
  return (
    <PageTabs
      label="Undertow: sections"
      value={tab}
      items={[
        { value: 'episodes', label: 'Episodes' },
        { value: 'cast', label: 'Cast and details' },
        { value: 'releases', label: 'Releases', divide: true },
        { value: 'subtitles', label: 'Subtitles' },
        { value: 'history', label: 'History' },
      ]}
      renderLink={(it, props, children) => (
        <a
          href={`#${it.value}`}
          onClick={(e) => {
            e.preventDefault()
            setTab(it.value)
          }}
          {...props}
        >
          {children}
        </a>
      )}
    />
  )
}

/** A page's tabs are links; the owner's tools come after a hairline. */
export const Tabbed: Story = { render: () => <Tabs /> }

/** "Your copy" for an owner: the verdict, the score's dial, the facts, the file and its folder. */
export const YourCopy: Story = {
  render: () => (
    <div className="max-w-[760px]">
      <CopyPanel
        heading="Remux-2160p"
        verdict={{ tone: 'ok', text: 'Cutoff met' }}
        note="The best this profile asks for. Nothing more to look for."
        score={{ value: 100, of: 100 }}
        chips={[
          { text: '2160p' },
          { text: 'Blu-ray remux' },
          { text: 'HEVC' },
          { text: 'Dolby Vision' },
          { text: 'HDR10' },
          { text: 'TrueHD 7.1 Atmos' },
          { text: 'English' },
          { text: 'English subtitles', tone: 'ok' },
          { text: 'Welsh subtitles wanted', tone: 'warn' },
        ]}
        facts={[
          { label: 'Size', value: '58.2 GB' },
          { label: 'Release group', value: 'LANTERN' },
          { label: 'Imported', value: 'Fri 20 Nov, 10:58 · from Harbour' },
          { label: 'File', value: 'Northlight (2024) [Remux-2160p].mkv', mono: true, wide: true },
          { label: 'Folder', value: '/media/films/Northlight (2024)', mono: true, wide: true, copy: true },
        ]}
      />
    </div>
  ),
}

/** For the household: the watching facts only. And a file that hasn't been read yet. */
export const YourCopyOtherStates: Story = {
  render: () => (
    <div className="flex max-w-[760px] flex-col gap-4">
      <CopyPanel
        heading="WEBDL-1080p"
        chips={[
          { text: '1080p' },
          { text: 'WEB-DL' },
          { text: 'H.264' },
          { text: 'DD+ 5.1' },
          { text: 'English' },
        ]}
        facts={[{ label: 'Size', value: '4.1 GB' }]}
      />
      <CopyPanel
        heading="Bluray-1080p"
        verdict={{ tone: 'warn', text: 'Below the cutoff' }}
        note="Still looking for Remux-2160p."
        chips={[{ text: '1080p' }, { text: 'Blu-ray' }]}
        facts={[{ label: 'Size', value: '11.0 GB' }]}
        source={{ tone: 'idle', text: "From the release name. The file itself hasn't been read yet." }}
      />
      <FactChips chips={[{ text: 'WEB-DL 1080p' }, { text: 'Subs: English, Welsh' }]} />
    </div>
  ),
}

const people = [
  ['Ansel Roake', 'Director'],
  ['Mara Ellison', 'Keeper Hale'],
  ['Tomas Reeve', 'Jonah'],
  ['Ines Calder', 'Ruth'],
  ['Joss Whitlow', 'The pilot'],
  ['Corin Hale', 'Writer'],
] as const

/** Cast and crew, the director first. One tab stop; Left and Right move along it. */
export const Cast: Story = {
  render: () => (
    <div className="[--gut:0px]">
      <CastRow
        people={[...people]}
        personKey={(p) => p[0]}
        render={(p, rail) => (
          <PersonCard
            name={p[0]}
            role={p[1]}
            rail={rail}
            renderLink={(props, children) => (
              <a href="#person" {...props}>
                {children}
              </a>
            )}
          />
        )}
      />
    </div>
  ),
}

/** Details as a list you can read; the app's own settings in a quieter group. */
export const Details: Story = {
  render: () => (
    <div className="flex max-w-[348px] flex-col gap-6">
      <DetailsList
        items={[
          { label: 'In cinemas', value: '12 January 2024' },
          { label: 'Digital', value: '4 March 2024' },
          { label: 'Studio', value: <a href="#studio">Tidewater Pictures</a> },
          { label: 'Language', value: 'English' },
          { label: 'On disc', value: '' },
        ]}
      />
      <QuietGroup title="How StayArrwhile handles it" action={<a href="#edit">Edit</a>}>
        <DetailsList
          quiet
          items={[
            { label: 'Quality', value: 'Best quality, until Remux-2160p' },
            { label: 'Watching for', value: 'Upgrades: none needed' },
            { label: 'New releases', value: 'Usenet first, torrents after an hour' },
          ]}
        />
      </QuietGroup>
      <CollectionBanner
        name="The Northern Coast"
        here={2}
        total={3}
        renderLink={(props, children) => (
          <a href="#collection" {...props}>
            {children}
          </a>
        )}
      />
    </div>
  ),
}

const seasons = (n: number): SeasonCard[] => [
  ...Array.from({ length: n }, (_, i) => ({
    number: i + 1,
    name: `Season ${i + 1}`,
    count: i === n - 1 ? '3 of 8' : '6 of 6',
    state: i === n - 1 ? 'airing' : 'complete',
    tone: i === n - 1 ? ('progress' as const) : ('ok' as const),
    progress: i === n - 1 ? 0.375 : 1,
  })),
  { number: 0, name: 'Specials', count: '0 of 2', state: 'not followed', tone: 'idle', progress: 0 },
]

function Picker({ n }: { n: number }) {
  const [value, setValue] = useState(n)
  return (
    <SeasonPicker id="story" seasons={seasons(n)} value={value} onChange={setValue} panelId="story-panel" />
  )
}

/** The season picker: cards, arrows, Specials last. */
export const Seasons: Story = { render: () => <Picker n={2} /> }

/** A long-running series also gets the "Season…" menu. */
export const ManySeasons: Story = { render: () => <Picker n={15} /> }

function Episodes() {
  const [open, setOpen] = useState<number | null>(3)
  return (
    <div className="flex flex-col gap-4">
      <NextEpisode
        when="Tonight, 21:00"
        title="Next: S2E5 · Low Water"
        note="It will be picked up automatically when it airs."
      />
      <NextEpisode ended when="Ended" title="The last episode aired on 12 November 2025" />
      <SeasonFacts
        lead="Most episodes here"
        facts={['1080p web', 'H.264', 'DD+ 5.1', 'subtitles in 3 languages']}
        languages={['English', 'French', 'Welsh']}
      />
      <ul className="m-0 list-none p-0">
        <EpisodeRow
          number={3}
          title="Salt in the Wiring"
          line="6 November · 53 min"
          status={{ tone: 'ok', text: 'Here' }}
          overview="The power fails across the quay on the night the insurers arrive."
          open={open === 3}
          onToggle={() => setOpen(open === 3 ? null : 3)}
        >
          <DetailsList
            items={[
              { label: 'Size', value: '2.2 GB' },
              { label: 'Release group', value: 'GULL · 92' },
            ]}
          />
        </EpisodeRow>
        <EpisodeRow
          number={4}
          title="Harbour Lights"
          line="13 November · 52 min"
          status={{ tone: 'ok', text: 'Here' }}
          differs="720p web"
          overview="A cargo of lamps that nobody ordered arrives on the night ferry, and the harbourmaster's ledger has a page torn out."
          open={open === 4}
          onToggle={() => setOpen(open === 4 ? null : 4)}
        />
        <EpisodeRow
          number={5}
          title="Low Water"
          line="Tonight at 21:00"
          status={{ tone: 'idle', text: 'Airs tonight' }}
          backdrop="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 9'%3E%3Crect width='16' height='9' fill='%230e2b33'/%3E%3C/svg%3E"
          upcoming
          open={open === 5}
          onToggle={() => setOpen(open === 5 ? null : 5)}
        />
      </ul>
    </div>
  )
}

/** The next episode, what the season shares, and episodes as rows that open (one differs; one has no still). */
export const EpisodeRows: Story = { render: () => <Episodes /> }

/** A request's four steps: each is a tick or a ring and its word. */
export const RequestSteps: Story = {
  render: () => (
    <div className="flex flex-col gap-5">
      <Steps step={1} title="Saltmarsh" />
      <Steps step={3} title="Ferryman" />
      <Steps step={4} title="Kite Season" />
    </div>
  ),
}

function Form() {
  const [follow, setFollow] = useState(true)
  const [search, setSearch] = useState(true)
  return (
    <div className="flex max-w-[420px] flex-col gap-4">
      <SelectBox
        label="Quality profile"
        defaultValue="2"
        options={[
          { value: '1', label: 'HD-1080p (the default)' },
          { value: '2', label: 'UHD-2160p' },
        ]}
        help="Not the default (HD-1080p), which one click on Add uses."
      />
      <SwitchLine
        checked={follow}
        onCheckedChange={setFollow}
        title="Follow it"
        note="Look for it, and upgrade it"
      />
      <SwitchLine
        checked={follow && search}
        onCheckedChange={setSearch}
        disabled={!follow}
        title="Start looking as soon as it's added"
        note={follow ? undefined : 'It will be listed but not looked for.'}
      />
      <SwitchLine
        checked
        onCheckedChange={() => undefined}
        disabled
        title="Season 1"
        note="10 episodes"
        status={<Pill tone="ok">Here</Pill>}
      />
      <div className="flex flex-wrap items-center gap-3">
        <SplitButton
          onClick={() => undefined}
          moreLabel="Add Fathom with…"
          onMore={() => undefined}
          label="Add Fathom"
        >
          Add
        </SplitButton>
        <SplitButton
          variant="secondary"
          onClick={() => undefined}
          moreLabel="Approve Fathom with…"
          onMore={() => undefined}
        >
          Approve
        </SplitButton>
        <Menu
          label="More for Fathom"
          size="md"
          items={[
            { label: 'Search releases', onSelect: () => undefined },
            {
              label: 'Automatic search',
              onSelect: () => undefined,
              disabled: true,
              note: 'Nothing is missing, so there is nothing to search for',
            },
            { label: 'Edit', onSelect: () => undefined },
            { label: 'Remove from library…', onSelect: () => undefined, danger: true },
          ]}
        />
      </div>
    </div>
  )
}

/** The split button, a menu, and the fields of "Add with…". */
export const AddWith: Story = { render: () => <Form /> }
