/** Every top-level section. */
export interface Section {
  path: string
  label: string
  group: 'Library' | 'Automation' | 'System'
  admin?: boolean
  blurb: string
}

export const sections: Section[] = [
  {
    path: '/discover',
    label: 'Discover',
    group: 'Library',
    blurb: 'Trending, popular and new films and series to ask for.',
  },
  {
    path: '/films',
    label: 'Films',
    group: 'Library',
    blurb: 'Your films, with posters, status and manual release search.',
  },
  {
    path: '/series',
    label: 'Series',
    group: 'Library',
    blurb: 'Series, seasons and episodes, including daily and anime numbering.',
  },
  {
    path: '/music',
    label: 'Music',
    group: 'Library',
    blurb: 'Artists and albums from MusicBrainz, with cover art.',
  },
  { path: '/', label: 'Home', group: 'Automation', blurb: '' },
  {
    path: '/forecast',
    label: 'Coming up',
    group: 'Automation',
    blurb: 'The next seven days of releases, with storm warnings and one-click fixes.',
  },
  {
    path: '/activity',
    label: 'Activity',
    group: 'Automation',
    admin: true,
    blurb: 'The download queue, the import pipeline and anything that needs you.',
  },
  {
    path: '/requests',
    label: 'Requests',
    group: 'Automation',
    blurb: 'What your household has asked for, with approvals and quotas.',
  },
  {
    path: '/indexers',
    label: 'Indexers',
    group: 'System',
    admin: true,
    blurb: 'Newznab, Torznab and Cardigann indexers, with health and rate limits.',
  },
  {
    path: '/profiles',
    label: 'Profiles',
    group: 'System',
    admin: true,
    blurb: 'Quality profiles and custom formats, with a live score preview.',
  },
  { path: '/settings', label: 'Settings', group: 'System', admin: true, blurb: '' },
  {
    path: '/system',
    label: 'System',
    group: 'System',
    admin: true,
    blurb: 'Health checks, running jobs, backups and logs.',
  },
]

export interface SettingsSection {
  slug: string
  label: string
  blurb: string
}

/** The shared settings sub-navigation (DESIGN-SYSTEM §6). */
export const settingsSections: SettingsSection[] = [
  {
    slug: 'media',
    label: 'Files and naming',
    blurb: 'Root folders, naming templates with a live preview, and import behaviour.',
  },
  {
    slug: 'connections',
    label: 'Connections',
    blurb: 'Media servers, download clients and remote path mappings.',
  },
  {
    slug: 'notifications',
    label: 'Notifications',
    blurb: 'Discord, ntfy, email and webhooks, with quiet hours and a weekly digest.',
  },
  { slug: 'profiles', label: 'Profiles', blurb: 'Quality profiles and custom formats.' },
  {
    slug: 'indexers',
    label: 'Indexers',
    blurb: 'Indexer settings, FlareSolverr and the feeds StayArrwhile offers other apps.',
  },
  {
    slug: 'users',
    label: 'People',
    blurb: 'Household accounts, roles, quotas and allowed profiles.',
  },
  { slug: 'general', label: 'General', blurb: '' },
]

export const extraPages: Record<string, Section> = {
  '/library/found': {
    path: '/library/found',
    label: 'Found on disk',
    group: 'Library',
    admin: true,
    blurb: 'Folders and files in your root folders that no title owns, each with a suggested match.',
  },
  '/music/inbox': {
    path: '/music/inbox',
    label: 'Music inbox',
    group: 'Library',
    admin: true,
    blurb:
      'Unsorted music dropped into the _inbox folder, identified on MusicBrainz and filed into Artist/Album folders.',
  },
  '/import': {
    path: '/import',
    label: 'Import from *arr',
    group: 'System',
    admin: true,
    blurb:
      'A read-only import of your Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr setup. You review everything before anything is written.',
  },
}
