import type { Meta, StoryObj } from '@storybook/react-vite'
import { useState } from 'react'
import {
  BellIcon,
  CalendarIcon,
  DiscoverIcon,
  FolderIcon,
  GearIcon,
  HelmIcon,
  HomeIcon,
  InboxIcon,
  LibraryIcon,
  LinkIcon,
  Logo,
  MoreIcon,
  PulseIcon,
  RadarIcon,
  ServerIcon,
  SlidersIcon,
  UsersIcon,
  Wordmark,
} from '@/components/primitives'
import { BridgeNav, type BridgeGroup } from './BridgeNav'
import { StatusChip, TrayLine } from './StatusChip'
import { MoreSheet, TabBar, type TabEntry } from './TabBar'
import { barSurface, TopBar, type TopBarProps } from './TopBar'

// The shell's primitives (F25, v0.3.0): the top bar with its status chip,
// The bridge's list, the phone's tab bar and the More sheet.
const meta: Meta = { title: 'Version 2/Shell', parameters: { layout: 'fullscreen' } }
export default meta
type Story = StoryObj

const places = ['Home', 'Discover', 'Films', 'Series', 'Music', 'Coming up']
const groups: BridgeGroup[] = [
  {
    label: 'Now',
    items: [
      {
        to: '#activity',
        label: 'Activity',
        icon: <PulseIcon size={18} />,
        current: true,
        note: { tone: 'progress', text: '4 at sea', said: '4 downloads at sea' },
      },
      {
        to: '#requests',
        label: 'Requests',
        icon: <InboxIcon size={18} />,
        note: { tone: 'warn', text: '1 waiting', said: '1 request waiting' },
      },
    ],
  },
  {
    label: 'Set up',
    items: [
      {
        to: '#indexers',
        label: 'Indexers',
        icon: <RadarIcon size={18} />,
        note: { tone: 'warn', text: '1 down', said: '4 of 5 answering, 1 down' },
      },
      { to: '#connections', label: 'Connections', icon: <LinkIcon size={18} /> },
      { to: '#profiles', label: 'Profiles', icon: <SlidersIcon size={18} /> },
      { to: '#files', label: 'Files and naming', icon: <FolderIcon size={18} /> },
      { to: '#notifications', label: 'Notifications', icon: <BellIcon size={18} /> },
      { to: '#people', label: 'People', icon: <UsersIcon size={18} /> },
      { to: '#general', label: 'General', icon: <GearIcon size={18} /> },
    ],
  },
  {
    label: 'Health',
    items: [
      {
        to: '#system',
        label: 'System',
        icon: <ServerIcon size={18} />,
        note: { tone: 'warn', text: '2 checks', said: '2 health checks need a look' },
      },
    ],
  },
]

function Bar({ mode, member }: { mode: TopBarProps['mode']; member?: boolean }) {
  return (
    <TopBar
      mode={mode}
      home={
        <a
          href="#home"
          aria-label="StayArrwhile home"
          className="flex min-h-10 flex-none items-center gap-2.5 text-text no-underline"
        >
          <Logo height={20} />
          <Wordmark className="hidden bar:inline" size={20} />
        </a>
      }
      items={(member ? ['Home', 'Discover', 'Requests'] : places).map((label, i) => ({
        to: `#${label}`,
        label,
        current: i === 0,
      }))}
      title="Home"
      onSearch={() => undefined}
      searchKey="Ctrl K"
      searchShortcut="Control+K"
      status={
        member ? undefined : (
          <StatusChip
            onArt={mode === 'clear'}
            parts={[
              { tone: 'progress', count: 4, words: 'at sea' },
              { tone: 'warn', count: 3, words: 'need you' },
            ]}
          >
            <Tray />
          </StatusChip>
        )
      }
      bridge={
        member ? undefined : (
          <a
            href="#bridge"
            title="Settings and upkeep"
            className={
              'flex h-10 items-center gap-2 whitespace-nowrap rounded-control border px-3 text-[13.5px] font-semibold text-text no-underline ' +
              barSurface(mode)
            }
          >
            <HelmIcon size={18} />
            The bridge
          </a>
        )
      }
      account={
        <button
          type="button"
          aria-label="Signed in as H, owner. Account menu"
          className="flex h-10 w-10 flex-none items-center justify-center rounded-full border border-brass bg-transparent font-mono text-sm font-semibold text-brass"
        >
          H
        </button>
      }
    />
  )
}

function Tray() {
  const link = (className: string, children: React.ReactNode) => (
    <a href="#activity" className={className}>
      {children}
    </a>
  )
  return (
    <>
      <TrayLine tone="progress" detail="52.0 MB/s" render={link}>
        4 at sea
      </TrayLine>
      <TrayLine tone="warn" render={link}>
        1 request is waiting for you
      </TrayLine>
      <TrayLine tone="warn" render={link}>
        2 health checks need a look
      </TrayLine>
    </>
  )
}

/** On a page without a hero: a solid bar. The current page has a brass underline and aria-current. */
export const TopBarSolid: Story = {
  render: () => (
    <div className="relative min-h-[120px]">
      <Bar mode="solid" />
    </div>
  ),
}

/** Over a hero the bar is clear, on a scrim band so its words read on any artwork. */
export const TopBarOverArtwork: Story = {
  render: () => (
    <div
      className="relative min-h-[220px]"
      style={{ background: 'linear-gradient(120deg, var(--play), var(--teal))' }}
    >
      <Bar mode="clear" />
    </div>
  ),
}

/** Once the page scrolls 20 px under it: glass. */
export const TopBarGlass: Story = {
  render: () => (
    <div className="relative min-h-[120px]">
      <Bar mode="glass" />
    </div>
  ),
}

/** A household member: only the pages they may open, no status chip and no bridge. */
export const TopBarForAMember: Story = {
  render: () => (
    <div className="relative min-h-[120px]">
      <Bar mode="solid" member />
    </div>
  ),
}

/** The status chip on its own, with nothing going on, and with its tray's lines. */
export const StatusChipAndTray: Story = {
  parameters: { layout: 'padded' },
  render: () => (
    <div className="flex flex-col items-start gap-6">
      <StatusChip parts={[]}>
        <TrayLine tone="ok">Nothing needs you</TrayLine>
      </StatusChip>
      <StatusChip
        parts={[
          { tone: 'progress', count: 4, words: 'at sea' },
          { tone: 'warn', count: 3, words: 'need you' },
        ]}
      >
        <Tray />
      </StatusChip>
      <div className="flex w-[340px] flex-col gap-1 rounded-sheet border border-line-strong bg-raised p-2">
        <Tray />
      </div>
    </div>
  ),
}

/** The bridge's side list, from 900 px. */
export const BridgeList: Story = {
  parameters: { layout: 'padded' },
  render: () => (
    <div className="w-[248px] border-r border-line bg-sidebar px-3 py-5">
      <BridgeNav groups={groups} />
    </div>
  ),
}

/** The same list in a sheet (640 to 899 px), with taller rows. */
export const BridgeListInASheet: Story = {
  parameters: { layout: 'padded' },
  render: () => (
    <div className="w-[360px] rounded-sheet border border-line-strong bg-raised p-4">
      <BridgeNav groups={groups} variant="sheet" />
    </div>
  ),
}

const ownerTabs: TabEntry[] = [
  { to: '#home', label: 'Home', icon: <HomeIcon />, current: true },
  { to: '#discover', label: 'Discover', icon: <DiscoverIcon /> },
  { to: '#library', label: 'Library', icon: <LibraryIcon /> },
  { to: '#activity', label: 'Activity', icon: <PulseIcon />, badge: { count: 4, said: '4 at sea' } },
  { label: 'More', icon: <MoreIcon />, expanded: false },
]

/** The phone's tabs for the owner: Home, Discover, Library, Activity and More. */
export const TabBarForTheOwner: Story = {
  parameters: { viewport: { defaultViewport: 'mobile1' } },
  render: () => (
    <div className="relative min-h-[160px] max-w-[390px] [&_nav]:!absolute [&_nav]:!flex [&_nav]:justify-around">
      <TabBar items={ownerTabs} />
    </div>
  ),
}

/** A new member: Home, Discover and Requests. Five at most, so they never need More. */
export const TabBarForAMember: Story = {
  render: () => (
    <div className="relative min-h-[160px] max-w-[390px] [&_nav]:!absolute [&_nav]:!flex [&_nav]:justify-around">
      <TabBar
        items={[
          { to: '#home', label: 'Home', icon: <HomeIcon /> },
          { to: '#discover', label: 'Discover', icon: <DiscoverIcon />, current: true },
          { to: '#requests', label: 'Requests', icon: <InboxIcon />, badge: { count: 2, said: '2 open' } },
        ]}
      />
    </div>
  ),
}

function More() {
  const [open, setOpen] = useState(true)
  return (
    <div className="min-h-[640px]">
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="m-6 min-h-11 rounded-control border border-line-strong bg-panel px-4 text-sm font-semibold text-text"
      >
        Open More
      </button>
      <MoreSheet
        open={open}
        onOpenChange={setOpen}
        groups={[
          {
            items: [
              {
                to: '#requests',
                label: 'Requests',
                icon: <InboxIcon />,
                note: { tone: 'warn', text: '1 waiting', said: '1 request waiting' },
              },
              {
                to: '#coming-up',
                label: 'Coming up',
                icon: <CalendarIcon />,
                note: { tone: 'idle', text: '8 this week' },
              },
            ],
          },
          { label: 'The bridge', items: groups.flatMap((g) => g.items).slice(2) },
          { label: 'H', items: [{ to: '#account', label: 'Your account' }, { label: 'Sign out' }] },
        ]}
      />
    </div>
  )
}

/** More: a sheet from the bottom with what isn't a tab. */
export const MoreSheetOpen: Story = { render: () => <More /> }
