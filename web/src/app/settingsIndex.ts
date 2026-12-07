/**
 * What the palette can find on the bridge (v0.3.3, docs/design/f25/plan.md):
 * each page's groups, and the fields in them by their labels, so typing
 * "port", "hardlinks" or "quiet hours" opens the group that holds it.
 * `settingsIndex.test.ts` checks every anchor and label against the
 * page's own source, so the index can't drift from the pages.
 */
export interface SettingsEntry {
  /** The page's title, as its heading says it. */
  page: string
  path: string
  /** The group's heading, and its anchor (OnThisPage's link). */
  group: string
  hash: string
  /** Field labels, word for word. */
  fields: string[]
  /** The source files that hold the group (under src/features), for the test. */
  files: string[]
}

const general = ['settings/GeneralSettingsPage.tsx']
const media = ['settings/MediaSettingsPage.tsx', 'settings/FromDiskSettings.tsx']
const notify = ['settings/NotificationsPage.tsx', 'settings/QuietHours.tsx']
const connections = ['settings/ConnectionsPage.tsx', 'settings/MediaServers.tsx']
const indexers = ['indexers/IndexerSettings.tsx']
const autopilot = ['settings/AutopilotPage.tsx']
const profiles = ['profiles/ProfilesPage.tsx']

export const settingsIndex: SettingsEntry[] = [
  {
    page: 'General',
    path: '/settings/general',
    group: 'Server',
    hash: 'server',
    fields: ['Instance name', 'Bind address', 'Port', 'Public URL'],
    files: general,
  },
  {
    page: 'General',
    path: '/settings/general',
    group: 'Security',
    hash: 'security',
    fields: ['Sign-in methods', 'Trust reverse-proxy headers'],
    files: general,
  },
  {
    page: 'General',
    path: '/settings/general',
    group: 'Scheduler',
    hash: 'scheduler',
    fields: [],
    files: ['settings/SchedulerTable.tsx'],
  },
  {
    page: 'General',
    path: '/settings/general',
    group: 'Metadata',
    hash: 'metadata',
    fields: [
      'Metadata language',
      'Certification country',
      'MusicBrainz server',
      'MusicBrainz contact (optional)',
      'Artwork cache',
    ],
    files: general,
  },
  {
    page: 'General',
    path: '/settings/general',
    group: 'Interface',
    hash: 'interface',
    fields: ['Colour from the latest arrival', 'Animate dials and rails', '24-hour clock'],
    files: general,
  },
  {
    page: 'General',
    path: '/settings/general',
    group: 'Updates',
    hash: 'updates',
    fields: ['Check for new releases', 'Releases address'],
    files: ['settings/UpdatesPanel.tsx'],
  },
  {
    page: 'Files and naming',
    path: '/settings/media',
    group: 'Root folders',
    hash: 'root-folders',
    fields: ['Default profile', 'New root folder'],
    files: media,
  },
  {
    page: 'Files and naming',
    path: '/settings/media',
    group: 'Naming',
    hash: 'naming',
    fields: [
      'Film pattern',
      'Music pattern',
      'Series type',
      'Colons in titles',
      'Files with several episodes',
      'Rename imported films',
      'Rename imported episodes',
      'Dots instead of spaces',
    ],
    files: media,
  },
  {
    page: 'Files and naming',
    path: '/settings/media',
    group: 'Import behaviour',
    hash: 'import-behaviour',
    fields: [
      'Hardlinks',
      'Propers and repacks',
      'Recycle bin folder',
      'Set file permissions',
      'Free-space floor (GB)',
      'Sample size (MB)',
      'Minimum seeders',
      'Usenet retention (days, 0 = unlimited)',
      'Block burned-in subtitles',
      'Import extra files',
      'Extra file extensions',
      'Found on disk',
      'Music inbox',
    ],
    files: media,
  },
  {
    page: 'Files and naming',
    path: '/settings/media',
    group: 'Subtitles',
    hash: 'subtitles',
    fields: [
      'Default subtitle profile',
      'Look for better matches',
      'Search on import',
      'Sync to the audio after download',
      'Largest offset (seconds)',
    ],
    files: ['subtitles/SubtitleSettings.tsx'],
  },
  {
    page: 'Connections',
    path: '/settings/connections',
    group: 'Media servers',
    hash: 'media-servers',
    fields: [
      'Play hands off to',
      'Watchlist sync (Plex)',
      'Household signs in with their media server account',
    ],
    files: connections,
  },
  {
    page: 'Connections',
    path: '/settings/connections',
    group: 'Download clients',
    hash: 'download-clients',
    fields: ['Film category', 'Series category', 'Music category', 'Remove after import'],
    files: connections,
  },
  {
    page: 'Connections',
    path: '/settings/connections',
    group: 'Remote path mappings',
    hash: 'path-mappings',
    fields: ['Client host', 'Remote path', 'Local path'],
    files: connections,
  },
  {
    page: 'Autopilot',
    path: '/settings/autopilot',
    group: 'Stuck downloads',
    hash: 'stalled',
    fields: [
      'No seeders for (min)',
      'Fetching metadata for (min)',
      'Speed floor (KB/s)',
      'Grace for new downloads (min)',
      'Most rescues per title (30 days)',
      'Never for private trackers',
    ],
    files: autopilot,
  },
  {
    page: 'Autopilot',
    path: '/settings/autopilot',
    group: 'Held-up imports',
    hash: 'imports',
    fields: ['Most tries per import'],
    files: autopilot,
  },
  {
    page: 'Autopilot',
    path: '/settings/autopilot',
    group: 'VPN guard',
    hash: 'vpn',
    fields: [
      "Watch the client's network interface",
      'An interface on this box that must be up',
      'Address that answers with your public IP',
    ],
    files: autopilot,
  },
  {
    page: 'Notifications',
    path: '/settings/notifications',
    group: 'Channels',
    hash: 'channels',
    fields: [],
    files: notify,
  },
  {
    page: 'Notifications',
    path: '/settings/notifications',
    group: 'What goes where',
    hash: 'what-goes-where',
    fields: [],
    files: notify,
  },
  {
    page: 'Notifications',
    path: '/settings/notifications',
    group: 'Quiet hours',
    hash: 'quiet-hours',
    fields: ['From', 'To'],
    files: notify,
  },
  {
    page: 'Notifications',
    path: '/settings/notifications',
    group: 'Weekly digest',
    hash: 'weekly-digest',
    fields: [],
    files: notify,
  },
  {
    page: 'Indexers',
    path: '/indexers',
    group: 'Search and FlareSolverr',
    hash: 'search-settings',
    fields: ['FlareSolverr address', 'Challenge timeout (s)', 'Keep a session (min)', 'Challenges at once'],
    files: indexers,
  },
  {
    page: 'Indexers',
    path: '/indexers',
    group: 'Rate limits',
    hash: 'rate-limits',
    fields: [],
    files: indexers,
  },
  {
    page: 'Indexers',
    path: '/indexers',
    group: 'Feeds for other apps',
    hash: 'feeds',
    fields: [],
    files: indexers,
  },
  {
    page: 'Indexers',
    path: '/indexers',
    group: 'Cardigann definitions',
    hash: 'definitions',
    fields: [],
    files: indexers,
  },
  {
    page: 'Profiles',
    path: '/profiles',
    group: 'Quality profiles',
    hash: 'quality-profiles',
    fields: ['Minimum seeders', 'Language'],
    files: profiles,
  },
  { page: 'Profiles', path: '/profiles', group: 'Defaults', hash: 'defaults', fields: [], files: profiles },
  { page: 'Profiles', path: '/profiles', group: 'Qualities', hash: 'qualities', fields: [], files: profiles },
  {
    page: 'Profiles',
    path: '/profiles',
    group: 'Custom formats',
    hash: 'formats',
    fields: ['Minimum score', 'Upgrade until score', 'Minimum step'],
    files: profiles,
  },
  {
    page: 'Profiles',
    path: '/profiles',
    group: 'Score preview',
    hash: 'score-preview',
    fields: ['Sample release'],
    files: profiles,
  },
]

export interface SettingsHit {
  entry: SettingsEntry
  /** The field that matched, when it was a field and not the group. */
  field?: string
}

/**
 * The groups and fields matching what was typed (two letters or more), best
 * first: a group or field that starts with it, then one that has it.
 */
export function findSettings(term: string, limit = 6): SettingsHit[] {
  const q = term.trim().toLowerCase()
  if (q.length < 2) return []
  const scored: Array<{ hit: SettingsHit; score: number }> = []
  for (const entry of settingsIndex) {
    const group = entry.group.toLowerCase()
    if (group.startsWith(q) || group.includes(q)) {
      scored.push({ hit: { entry }, score: group.startsWith(q) ? 0 : 2 })
      continue
    }
    const field =
      entry.fields.find((f) => f.toLowerCase().startsWith(q)) ??
      entry.fields.find((f) => f.toLowerCase().includes(q))
    if (field) scored.push({ hit: { entry, field }, score: field.toLowerCase().startsWith(q) ? 1 : 3 })
  }
  return scored
    .sort((a, b) => a.score - b.score)
    .slice(0, limit)
    .map((s) => s.hit)
}
