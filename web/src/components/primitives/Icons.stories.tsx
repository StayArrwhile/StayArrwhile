import type { Meta, StoryObj } from '@storybook/react-vite'
import {
  AskIcon,
  CalendarIcon,
  ChevronLeft,
  ChevronRight,
  CloseIcon,
  DiscoverIcon,
  FilmIcon,
  GearIcon,
  HomeIcon,
  InboxIcon,
  LockIcon,
  MenuIcon,
  MusicIcon,
  PlusIcon,
  PulseIcon,
  RadarIcon,
  SearchIcon,
  ServerIcon,
  SlidersIcon,
  TvIcon,
} from './icons'

const meta: Meta = { title: 'Primitives/Icons' }
export default meta
type Story = StoryObj

/**
 * The main pages' icons, "Clean classic" (v0.2.4): as the phone tabs show
 * them, with the current page in brass. Always beside a word.
 */
export const PageIcons: Story = {
  render: () => (
    <div className="grid w-[390px] grid-cols-4 gap-1 border-t border-line bg-sidebar px-2 py-2">
      {(
        [
          [HomeIcon, 'Home', true],
          [DiscoverIcon, 'Discover', false],
          [InboxIcon, 'Requests', false],
          [CalendarIcon, 'Coming up', false],
        ] as const
      ).map(([Icon, label, cur]) => (
        <span
          key={label}
          className={`flex min-h-14 flex-col items-center justify-center gap-1 text-xs ${cur ? 'font-bold text-brass' : 'font-medium text-text-2'}`}
        >
          <Icon />
          {label}
        </span>
      ))}
    </div>
  ),
}

/**
 * Every section's icon as the sidebar shows it (v0.2.6, field notes 57):
 * 18 px, brass for the current page, statuses on the right as a symbol
 * and a word.
 */
export const SectionIcons: Story = {
  render: () => (
    <nav aria-label="Sections" className="flex w-[232px] flex-col gap-0.5 bg-sidebar px-4 py-4">
      {(
        [
          [DiscoverIcon, 'Discover', false, ''],
          [FilmIcon, 'Films', true, '412'],
          [TvIcon, 'Series', false, '38'],
          [MusicIcon, 'Music', false, '21'],
          [HomeIcon, 'Overview', false, ''],
          [CalendarIcon, 'Forecast', false, '9'],
          [PulseIcon, 'Activity', false, '● 3'],
          [InboxIcon, 'Requests', false, '● 2'],
          [RadarIcon, 'Indexers', false, '▲ 1 down'],
          [SlidersIcon, 'Profiles', false, ''],
          [GearIcon, 'Settings', false, ''],
          [ServerIcon, 'System', false, ''],
        ] as const
      ).map(([Icon, label, cur, right]) => (
        <span
          key={label}
          className={`flex min-h-10 items-center gap-2.5 rounded-md px-2.5 text-sm ${cur ? 'bg-panel-active font-semibold text-text' : 'font-medium text-text-2'}`}
        >
          <Icon size={18} className={cur ? 'text-brass' : 'text-text-2'} />
          <span className="flex-1">{label}</span>
          <span className="font-mono text-xs text-muted">{right}</span>
        </span>
      ))}
    </nav>
  ),
}

/** Every icon at its default size. */
export const All: Story = {
  render: () => (
    <div className="flex flex-wrap gap-4 text-text">
      {[
        HomeIcon,
        DiscoverIcon,
        InboxIcon,
        CalendarIcon,
        FilmIcon,
        TvIcon,
        MusicIcon,
        PulseIcon,
        RadarIcon,
        SlidersIcon,
        GearIcon,
        ServerIcon,
        AskIcon,
        SearchIcon,
        PlusIcon,
        ChevronLeft,
        ChevronRight,
        MenuIcon,
        CloseIcon,
        LockIcon,
      ].map((Icon, i) => (
        <Icon key={i} />
      ))}
    </div>
  ),
}
