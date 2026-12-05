/**
 * Parallel lanes for the e2e suite (field notes item 66, v0.4.0).
 *
 * The suite tells one story in order: phase1 sets the install up, phase2
 * connects an indexer and a client, grabs a film and seeds 10,000 more,
 * phase3 imports the fixture *arr library, phase4 grabs a series and a 4K
 * film, and every later spec builds on that. So it can't simply be spread
 * over workers that share one server.
 *
 * A lane is a server of its own instead: its own fakes, on its own loopback
 * address (lane 1 on 127.0.0.1, lane 2 on 127.0.0.2, …, all on the usual
 * ports), and its own data folder. Each lane runs the foundation first,
 * then its share of the other spec files in name order, one file at a time,
 * exactly as the single server did. The lanes run at the same time.
 *
 * playwright.config.ts makes one project per lane; e2e/global-setup.ts
 * starts the servers; e2e/lane.setup.ts hands each lane's workers their
 * addresses and folders; e2e/lane-reporter.ts prints how long each took.
 */

/**
 * Run first in every lane, in this order. phase4 is here because Home, the
 * banner and the library rows count on what it docks this week (a series,
 * a second film; v022, v013, v030-browse) and phase9 on its storm warning.
 */
export const foundation = ['phase1.spec.ts', 'phase2.spec.ts', 'phase3.spec.ts', 'phase4.spec.ts']

/**
 * Files that must share a lane, because a later one leans on what an
 * earlier one left behind (or counts on it not being there). Kept in name
 * order inside the lane. A spec that makes what it needs itself
 * (helpers.ts ensureProfile, ensureUser) needs no entry here.
 */
export const together: string[][] = [
  // phase5 sets the indexer scene up (deletes the imported ones, Lighthouse
  // behind FlareSolverr, Breakwater resting, the Pier definition, Pier
  // switched off); v033-indexers counts its sites and Pier, and Discover's
  // search note names those indexers.
  ['phase5.spec.ts', 'v033-indexers.spec.ts', 'vf2-discover.spec.ts'],
  // phase6 invites Ruth; the phone pass (and the v0.3.0 pictures) sign in as her.
  ['phase6.spec.ts', 'v024-phone.spec.ts', 'v030-shots.spec.ts'],
  // The v0.3.3 pictures (E2E_SHOTS_V033 since v0.4.0) show the held-up
  // download v033-flights leaves, phase5's Pier and phase8's albums. The
  // v0.4.0 pictures (E2E_SHOTS, v040-shots) need only the foundation.
  ...(process.env.E2E_SHOTS_V033
    ? [
        [
          'phase5.spec.ts',
          'phase8.spec.ts',
          'v033-flights.spec.ts',
          'v033-indexers.spec.ts',
          'v033-shots.spec.ts',
        ],
      ]
    : []),
]

/**
 * About how long each file takes in a lane, in seconds, to balance the
 * lanes (from e2e/lane-reporter.ts on the build PC, 27 Nov 2026; refresh
 * with E2E_TIMES=<file>). A file not listed counts as 60. The pictures
 * specs take a second when no pictures are asked for.
 */
export const seconds: Record<string, number> = {
  'phase5.spec.ts': 34,
  'phase6.spec.ts': 28,
  'phase7.spec.ts': 43,
  'phase8.spec.ts': 158,
  'phase9.spec.ts': 74,
  'v013.spec.ts': 36,
  'v014.spec.ts': 14,
  'v021-pages.spec.ts': 17,
  'v021.spec.ts': 8,
  'v022.spec.ts': 10,
  'v024-phone.spec.ts': 83,
  'v026.spec.ts': 10,
  'v030-browse.spec.ts': 45,
  'v030-shell.spec.ts': 25,
  'v030-shots.spec.ts': 1,
  'v030-timing.spec.ts': 1,
  'v031.spec.ts': 6,
  'v032-shots.spec.ts': 1,
  'v032-titles.spec.ts': 46,
  'v033-bridge.spec.ts': 5,
  'v033-flights.spec.ts': 20,
  'v033-indexers.spec.ts': 32,
  'v033-safe-area.spec.ts': 4,
  'v033-shots.spec.ts': 1,
  'v040-shell.spec.ts': 9,
  'v041-core.spec.ts': 10,
  'v040-shots.spec.ts': 1,
  'v043-shots.spec.ts': 1,
  'v041-polish.spec.ts': 60,
  'vf2-discover.spec.ts': 26,
}

const unknownSeconds = 60

/** The files plus every file that shares a group with one (E2E_ONLY: a spec needs its group). */
export function withGroups(files: string[]): string[] {
  const out = new Set(files)
  let grew = true
  while (grew) {
    grew = false
    for (const group of together) {
      if (group.some((f) => out.has(f)) && group.some((f) => !out.has(f))) {
        for (const f of group) out.add(f)
        grew = true
      }
    }
  }
  return [...out]
}

/** Splits the spec files into `count` lanes, each starting with the foundation. */
export function planLanes(files: string[], count: number): string[][] {
  const first = foundation.filter((f) => files.includes(f))
  const rest = files.filter((f) => !foundation.includes(f)).sort()
  // Groups that share a file become one.
  const merged: string[][] = []
  for (const group of together) {
    const present = group.filter((f) => rest.includes(f))
    const overlapping = merged.filter((m) => m.some((f) => present.includes(f)))
    const union = [...new Set([...overlapping.flat(), ...present])]
    for (const m of overlapping) merged.splice(merged.indexOf(m), 1)
    merged.push(union)
  }
  const groupOf = new Map<string, string[]>()
  for (const group of merged) for (const f of group) groupOf.set(f, group)
  const groups: string[][] = []
  const placed = new Set<string>()
  for (const f of rest) {
    if (placed.has(f)) continue
    const group = groupOf.get(f) ?? [f]
    for (const g of group) placed.add(g)
    groups.push(group)
  }
  const weight = (group: string[]) => group.reduce((sum, f) => sum + (seconds[f] ?? unknownSeconds), 0)
  // Longest first, each to the lane with the least so far: close to even, and the same every run.
  groups.sort((a, b) => weight(b) - weight(a) || a[0]!.localeCompare(b[0]!))
  const lanes = Array.from({ length: Math.max(1, count) }, () => ({ files: [] as string[], total: 0 }))
  for (const group of groups) {
    const lane = lanes.reduce((least, l) => (l.total < least.total ? l : least))
    lane.files.push(...group)
    lane.total += weight(group)
  }
  // A lane with nothing after the foundation would only repeat it.
  const used = lanes.filter((l) => l.files.length > 0)
  return (used.length ? used : [lanes[0]!]).map((l) => [...first, ...l.files.sort()])
}

/** What a lane's server, fakes and workers use. */
export type Lane = {
  n: number
  /** The project's name, lane1 …. */
  name: string
  /** The specs it runs, in order. */
  files: string[]
  /** Where the browser finds the server. */
  baseURL: string
  /** The loopback address the lane's server and fakes listen on. */
  host: string
  /** Where the fakes listen (0.0.0.0 when the server is in Docker). */
  fakesBind: string
  /** The fakes' address as the server sees it (the specs type it into forms). */
  fakesHost: string
  /** The server's config folder (its database) and media folder. */
  configDir: string
  mediaDir: string
  /** The fake clients' downloads, and the fixture *arr library, as the fakes see them. */
  fakesDownloads: string
  fakesMedia: string
  /** Fake ffprobe, ffmpeg and alass. */
  toolsDir: string
}

/** The environment a lane's workers get (the specs read these). */
export function laneEnv(lane: Lane): Record<string, string> {
  return {
    E2E_LANE: String(lane.n),
    E2E_LANE_HOST: lane.host,
    E2E_FAKES_HOST: lane.fakesHost,
    E2E_CONFIG_DIR: lane.configDir,
    E2E_MEDIA_DIR: lane.mediaDir,
    E2E_FAKES_DOWNLOADS: lane.fakesDownloads,
    E2E_FAKES_MEDIA: lane.fakesMedia,
    E2E_TOOLS_DIR: lane.toolsDir,
  }
}
