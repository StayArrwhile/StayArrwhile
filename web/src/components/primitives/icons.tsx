/** Small stroke icons (decorative: always paired with text or an aria-label). */
type P = { size?: number; className?: string }

const svg = (size: number, className: string | undefined, sw: number, d: React.ReactNode) => (
  <svg
    aria-hidden="true"
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth={sw}
    strokeLinecap="round"
    strokeLinejoin="round"
    className={className}
  >
    {d}
  </svg>
)

export const SearchIcon = ({ size = 16, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <circle cx="11" cy="11" r="7" />
      <path d="M20 20l-3.5-3.5" />
    </>,
  )
export const PlusIcon = ({ size = 14, className }: P) =>
  svg(size, className, 3, <path d="M12 5v14M5 12h14" />)
export const ChevronLeft = ({ size = 14, className }: P) =>
  svg(size, className, 2.5, <path d="M15 6l-6 6 6 6" />)
export const ChevronRight = ({ size = 14, className }: P) =>
  svg(size, className, 2.5, <path d="M9 6l6 6-6 6" />)
export const MenuIcon = ({ size = 20, className }: P) =>
  svg(size, className, 2, <path d="M4 7h16M4 12h16M4 17h16" />)
export const CloseIcon = ({ size = 20, className }: P) =>
  svg(size, className, 2, <path d="M6 6l12 12M18 6L6 18" />)
/*
 * The four main pages' icons, "Clean classic" (the owner's pick, v0.2.4):
 * a house for Home, sparkles for Discover, an inbox for Requests and a
 * calendar with an event for Coming up (the Forecast). Same 2 px rounded
 * line as every other icon; they take the text colour, so the current
 * page's is brass. Used by the phone tabs and the sidebar alike.
 */
/** A house: Home (the Overview). */
export const HomeIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <path d="M3.5 11L12 3.5l8.5 7.5" />
      <path d="M5.5 9.5V20h13V9.5" />
      <path d="M10 20v-5.5h4V20" />
    </>,
  )
export const AskIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <circle cx="11" cy="11" r="7" />
      <path d="M20 20l-3.5-3.5M11 8v6M8 11h6" />
    </>,
  )
/** Sparkles: Discover. */
export const DiscoverIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <path d="M10.5 3.5l1.9 5.1 5.1 1.9-5.1 1.9-1.9 5.1-1.9-5.1-5.1-1.9 5.1-1.9z" />
      <path d="M18.5 14.5v6M15.5 17.5h6" />
    </>,
  )
/** An inbox tray: Requests. */
export const InboxIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <path d="M3 13.5L5.5 5h13l2.5 8.5V19a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z" />
      <path d="M3 13.5h5l1.5 2.5h5l1.5-2.5h5" />
    </>,
  )
/** A calendar with one day marked: Coming up (the Forecast). */
export const CalendarIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <rect x="3" y="5" width="18" height="16" rx="2" />
      <path d="M3 10h18M8 3v4M16 3v4" />
      <rect x="7.5" y="13.5" width="4" height="3.5" rx="0.5" />
    </>,
  )
export const LockIcon = ({ size = 18, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <rect x="5" y="11" width="14" height="9" rx="1" />
      <path d="M8 11V8a4 4 0 0 1 8 0v3" />
    </>,
  )
/*
 * v0.2.6 (field notes 57): the rest of the sections, in the same Clean
 * classic line (24 px grid, 2 px rounded stroke, no fills), so every
 * sidebar entry, ⌘K result and page header has one icon of its own.
 */
/** A film frame with sprocket holes: Films. */
export const FilmIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M7.5 4v16M16.5 4v16M3 8.5h4.5M3 15.5h4.5M16.5 8.5H21M16.5 15.5H21" />
    </>,
  )
/** A television with an aerial: Series. */
export const TvIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <rect x="3" y="7" width="18" height="13" rx="2" />
      <path d="M8 3l4 4 4-4" />
    </>,
  )
/** Two joined notes: Music. */
export const MusicIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <path d="M9 17.5V5.5l11-2v12" />
      <circle cx="6.5" cy="17.5" r="2.5" />
      <circle cx="17.5" cy="15.5" r="2.5" />
    </>,
  )
/** A pulse line: Activity. */
export const PulseIcon = ({ size = 22, className }: P) =>
  svg(size, className, 2, <path d="M3 12h4l2.5-6 5 12 2.5-6h4" />)
/** A radar with its sweep: Indexers. */
export const RadarIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <circle cx="12" cy="12" r="9" />
      <circle cx="12" cy="12" r="4.5" />
      <path d="M12 12l6.4-6.4" />
    </>,
  )
/** Three sliders: Profiles. */
export const SlidersIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <path d="M4 6h9M17 6h3M4 12h3M11 12h9M4 18h11M19 18h1" />
      <circle cx="15" cy="6" r="2" />
      <circle cx="9" cy="12" r="2" />
      <circle cx="17" cy="18" r="2" />
    </>,
  )
/** A gear: Settings. */
export const GearIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <path d="M18.95 10.14L21.68 10.47L21.68 13.53L18.95 13.86L18.24 15.6L19.93 17.76L17.76 19.93L15.6 18.24L13.86 18.95L13.53 21.68L10.47 21.68L10.14 18.95L8.4 18.24L6.24 19.93L4.07 17.76L5.76 15.6L5.05 13.86L2.32 13.53L2.32 10.47L5.05 10.14L5.76 8.4L4.07 6.24L6.24 4.07L8.4 5.76L10.14 5.05L10.47 2.32L13.53 2.32L13.86 5.05L15.6 5.76L17.76 4.07L19.93 6.24L18.24 8.4Z" />
      <circle cx="12" cy="12" r="3" />
    </>,
  )
/** Two stacked server units: System. */
export const ServerIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <rect x="3" y="4" width="18" height="7" rx="1.5" />
      <rect x="3" y="13" width="18" height="7" rx="1.5" />
      <path d="M7 7.5h.01M7 16.5h.01M11 7.5h6M11 16.5h6" />
    </>,
  )

/*
 * v0.3.0 (F25): the new shell's icons, the same "Clean classic" line as
 * the rest. The ship's wheel is The bridge (the admin side).
 */
/** A ship's wheel: The bridge. */
export const HelmIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <circle cx="12" cy="12" r="6" />
      <circle cx="12" cy="12" r="1.6" />
      <path d="M12 2.5V6M12 18v3.5M2.5 12H6M18 12h3.5M5.3 5.3l2.5 2.5M16.2 16.2l2.5 2.5M18.7 5.3l-2.5 2.5M7.8 16.2l-2.5 2.5" />
    </>,
  )
/** A compass with its needle: Settings · Autopilot (v0.4.0). */
export const CompassIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M15.5 8.5l-2 5-5 2 2-5z" />
    </>,
  )
/** Three spines on a shelf: the Library tab (Films, Series and Music). */
export const LibraryIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <path d="M5 4v16M10 4v16" />
      <path d="M14.5 5.2l4.6 14.3" />
      <path d="M3 20h18" />
    </>,
  )
/** Three dots: More. */
export const MoreIcon = ({ size = 22, className }: P) =>
  svg(size, className, 2.6, <path d="M5 12h.01M12 12h.01M19 12h.01" />)
/** Two links of a chain: Connections. */
export const LinkIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <path d="M10 14a4.5 4.5 0 0 0 6.4 0l3-3a4.5 4.5 0 0 0-6.4-6.4l-1.2 1.2" />
      <path d="M14 10a4.5 4.5 0 0 0-6.4 0l-3 3a4.5 4.5 0 0 0 6.4 6.4l1.2-1.2" />
    </>,
  )
/** A folder: Files and naming. */
export const FolderIcon = ({ size = 22, className }: P) =>
  svg(size, className, 2, <path d="M3.5 6.5h6l2 2.5h9v10h-17z" />)
/** A bell: Notifications. */
export const BellIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <path d="M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 2h-15z" />
      <path d="M10 21h4" />
    </>,
  )
/** Two people: People. */
export const UsersIcon = ({ size = 22, className }: P) =>
  svg(
    size,
    className,
    2,
    <>
      <circle cx="9" cy="8.5" r="3.5" />
      <path d="M2.5 20a6.5 6.5 0 0 1 13 0" />
      <path d="M16 5.3a3.5 3.5 0 0 1 0 6.4M18 14.2a6.5 6.5 0 0 1 3.5 5.8" />
    </>,
  )
export const ChevronDown = ({ size = 14, className }: P) =>
  svg(size, className, 2.5, <path d="M6 9l6 6 6-6" />)
/** Three lines narrowing: Filters. */
export const FilterIcon = ({ size = 16, className }: P) =>
  svg(size, className, 2, <path d="M4 6h16M7 12h10M10 18h4" />)
/** The Play mark (filled): a hand-off to Plex or Jellyfin. */
export const PlayIcon = ({ size = 14, className }: P) => (
  <svg
    aria-hidden="true"
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="currentColor"
    className={className}
  >
    <path d="M7 4v16l13-8z" />
  </svg>
)
export const PauseIcon = ({ size = 14, className }: P) => (
  <svg
    aria-hidden="true"
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="currentColor"
    className={className}
  >
    <path d="M6 4h4v16H6zM14 4h4v16h-4z" />
  </svg>
)
