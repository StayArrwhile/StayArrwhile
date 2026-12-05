import { randomBytes } from 'node:crypto'
import { readdirSync } from 'node:fs'
import { cpus, tmpdir } from 'node:os'
import { join as nativeJoin, posix } from 'node:path'
import { defineConfig, devices, type Project } from '@playwright/test'
import { foundation, laneEnv, planLanes, withGroups, type Lane } from './e2e/lanes'

// Every run starts from an empty config dir, so the first-run flow is real.
// E2E_ROOT (the README screenshots, tools/media.ps1) names an empty folder
// to use instead, such as /stayarr-demo: paths on screen then read
// /stayarr-demo/media/films/…, with nothing about the machine or its user.
//
// Playwright reads this file again in every worker: E2E_RUN_DIR keeps the
// runner's folder (each read used to make a new, empty temp folder).
// e2e/global-setup.ts creates it, and removes it after the run.
const root = process.env.E2E_ROOT
const join = root ? posix.join : nativeJoin
const dir =
  root ?? process.env.E2E_RUN_DIR ?? nativeJoin(tmpdir(), `stayarr-e2e-${randomBytes(6).toString('hex')}`)
process.env.E2E_RUN_DIR = dir
const port = 6363
// E2E_BASE_URL runs the suite against an already-running, freshly installed
// server (e.g. the Docker container) instead of starting one. Then
// E2E_FAKES_HOST is where that server reaches the fakes, and E2E_MEDIA_DIR
// is the media folder as the server sees it.
const external = process.env.E2E_BASE_URL

// The server and the fakes run on the fixtures' clock (Friday 20 November
// 2026, 10:58 London), so the Forecast and its storm warnings match the
// design fixtures whatever day the suite runs.
export const fixtureNow = '2026-11-20T10:58:00Z'
process.env.E2E_FIXTURE_NOW ??= fixtureNow

// The owner's password, chosen once here. Playwright starts a new worker
// after a failed test; a password picked in the worker (helpers.ts) changed
// with it, so one failure made every later sign-in fail too (v0.2.5).
process.env.E2E_OWNER_PASSWORD ??= `e2e-${randomBytes(12).toString('hex')}`

// Lanes (e2e/lanes.ts, v0.4.0): servers of their own that run the suite's
// files side by side. E2E_LANES picks how many; the default is one per four
// CPUs, at most 6. The README pictures (E2E_ROOT, E2E_MEDIA, E2E_SHOTS…)
// and a server started by hand (E2E_BASE_URL) are one lane: they show or
// test that one server, with the whole story on it.
// E2E_ONLY=a.spec.ts,b.spec.ts runs just those after the foundation,
// E2E_ONLY=foundation the foundation alone, and "all" (or nothing) every
// spec: what tools/changed-specs.mjs prints for the pre-flight.
const pictures = Object.keys(process.env).some((k) => k === 'E2E_MEDIA' || k.startsWith('E2E_SHOTS'))
const laneCount =
  root || external || pictures
    ? 1
    : Math.max(1, Number(process.env.E2E_LANES) || Math.min(6, Math.floor(cpus().length / 4)))
const only = (process.env.E2E_ONLY ?? '')
  .split(/[\s,]+/)
  .map((f) => f.replace(/^.*[\\/]/, ''))
  .filter((f) => f && f !== 'all')
const specs = readdirSync(nativeJoin(import.meta.dirname, 'e2e'))
  .filter((f) => f.endsWith('.spec.ts'))
  .sort()
const wanted = withGroups(only)
const chosen = only.length ? specs.filter((f) => wanted.includes(f) || foundation.includes(f)) : specs
const plans = planLanes(chosen, Math.min(laneCount, Math.max(1, chosen.length - foundation.length)))

const lanes: Lane[] = plans.map((files, i) => {
  const n = i + 1
  // One lane keeps the folder itself (the README pictures' paths read /stayarr-demo/media/…).
  const laneDir = plans.length === 1 ? dir : join(dir, `lane${n}`)
  const host = `127.0.0.${n}`
  const media = join(laneDir, 'media')
  return {
    n,
    name: `lane${n}`,
    files,
    baseURL: external ?? `http://${host}:${port}`,
    host,
    fakesBind: external ? (process.env.E2E_FAKES_BIND ?? '127.0.0.1') : host,
    fakesHost: external ? (process.env.E2E_FAKES_HOST ?? '127.0.0.1') : host,
    configDir: external ? (process.env.E2E_CONFIG_DIR ?? laneDir) : laneDir,
    mediaDir: external ? (process.env.E2E_MEDIA_DIR ?? media) : media,
    // With a server started by hand, E2E_FAKES_DOWNLOADS and E2E_FAKES_MEDIA
    // are the downloads and the fixture *arr library's files (films/, tv/,
    // music/) as the fakes see them, and E2E_TOOLS_DIR is where the fake
    // ffprobe and alass go (phase 7; the Docker image has the real ones).
    fakesDownloads: (external && process.env.E2E_FAKES_DOWNLOADS) || join(media, 'downloads'),
    fakesMedia: (external && process.env.E2E_FAKES_MEDIA) || media,
    toolsDir: (external && process.env.E2E_TOOLS_DIR) || join(laneDir, 'tools'),
  }
})
// Lane 1's values are the runner's own (a one-lane run needs nothing more).
for (const [k, v] of Object.entries(laneEnv(lanes[0]!))) process.env[k] ??= v

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const fileMatch = (files: string[]) => new RegExp(`(^|[\\\\/])(${files.map(escape).join('|')})$`)

const projects: Project[] = lanes.flatMap((lane): Project[] => {
  const run: Project = {
    name: lane.name,
    testMatch: fileMatch(lane.files),
    // One file at a time, in name order: the lane's server carries the story.
    workers: 1,
    use: { baseURL: lane.baseURL },
  }
  if (lanes.length === 1) return [run]
  // A lane's specs read its addresses from the environment when they load;
  // this project sets them, and Playwright passes them to the lane's workers.
  // Lane 1 has one too, though its values are the runner's own: Playwright
  // runs projects with a dependency only after every project without one,
  // so without it lane 1 would run its whole share before the others start.
  const env: Project = {
    name: `${lane.name}-env`,
    testMatch: /lane\.setup\.ts$/,
    metadata: { env: laneEnv(lane) },
  }
  return [env, { ...run, dependencies: [env.name!] }]
})

export default defineConfig({
  testDir: 'e2e',
  fullyParallel: false,
  workers: lanes.length,
  reporter: [[process.env.CI ? 'github' : 'list'], ['./e2e/lane-reporter.ts']],
  globalSetup: './e2e/global-setup.ts',
  metadata: { lanes, runDir: dir, keepRunDir: !!root || !!process.env.E2E_KEEP, external: !!external },
  use: {
    // Locally use the installed Edge (no browser download); CI installs Chromium.
    ...(process.env.CI ? devices['Desktop Chrome'] : { ...devices['Desktop Edge'], channel: 'msedge' }),
    viewport: { width: 1440, height: 1000 },
    trace: 'retain-on-failure',
  },
  projects,
})
