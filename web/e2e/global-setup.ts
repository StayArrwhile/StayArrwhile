import { spawn, spawnSync, type ChildProcess } from 'node:child_process'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import type { FullConfig } from '@playwright/test'
import type { Lane } from './lanes'

type Meta = { lanes: Lane[]; runDir: string; keepRunDir: boolean; external: boolean }

const exe = process.platform === 'win32' ? '.exe' : ''
const fixtureNow = process.env.E2E_FIXTURE_NOW ?? '2026-11-20T10:58:00Z'

// A run stopped before its teardown (killed, or its terminal closed) leaves
// its fakes and servers running, since on Windows children outlive their
// parent, and they hold the lanes' ports: the next run, perhaps someone
// else's, then fails in its setup. Each run lists its children here, and
// the next one stops those still alive, but only when the run that started
// them is gone and each one is that run's own e2e binary.
const ledger = join(tmpdir(), 'stayarr-e2e-children.json')
type Ledger = { runner: number; bin: string; pids: number[] }

function alive(pid: number) {
  try {
    process.kill(pid, 0)
    return true
  } catch {
    return false
  }
}

/** The program each pid runs, as "pid path" lines (Windows and Linux). */
function programs(pids: number[]): Map<number, string> {
  const out = new Map<number, string>()
  if (!pids.length) return out
  if (process.platform === 'win32') {
    const r = spawnSync(
      'powershell.exe',
      [
        '-NoProfile',
        '-Command',
        `Get-Process -Id ${pids.join(',')} -ErrorAction SilentlyContinue | ForEach-Object { "$($_.Id) $($_.Path)" }`,
      ],
      { encoding: 'utf8' },
    )
    for (const line of (r.stdout ?? '').split(/\r?\n/)) {
      const m = /^(\d+) (.+)$/.exec(line.trim())
      if (m) out.set(Number(m[1]), m[2]!)
    }
  } else {
    for (const pid of pids) {
      try {
        out.set(pid, readFileSync(`/proc/${pid}/cmdline`, 'utf8').split('\0')[0]!)
      } catch {
        // gone
      }
    }
  }
  return out
}

export function sweepLeftovers(file = ledger) {
  if (!existsSync(file)) return
  let old: Ledger
  try {
    old = JSON.parse(readFileSync(file, 'utf8')) as Ledger
  } catch {
    rmSync(file, { force: true })
    return
  }
  if (old.runner !== process.pid && alive(old.runner)) {
    throw new Error(
      `Another e2e run (process ${old.runner}) is still going; wait for it, or stop it, before starting this one.`,
    )
  }
  const same = (a: string) => a.toLowerCase() === old.bin.toLowerCase()
  for (const [pid, prog] of programs(old.pids.filter(alive))) {
    if (!same(prog)) continue
    try {
      process.kill(pid)
      console.log(
        `e2e: stopped process ${pid}, left running by an earlier run that ended before its teardown`,
      )
    } catch {
      // gone meanwhile
    }
  }
  rmSync(file, { force: true })
}

/**
 * Starts every lane (e2e/lanes.ts): its fakes, then its server, all lanes
 * at once. The binary is built once, here (`go run` built it twice per
 * lane), and its path is E2E_BIN for the specs that start a server or seed
 * the database themselves. Returns the teardown, which stops them all and
 * removes the run's folders.
 */
export default async function globalSetup(config: FullConfig) {
  const { lanes, runDir, keepRunDir, external } = config.metadata as Meta
  const repo = join(dirname(config.configFile!), '..')
  const binDir = mkdtempSync(join(tmpdir(), 'stayarr-e2e-bin-'))
  const bin = join(binDir, `stayarrwhile${exe}`)
  const children: ChildProcess[] = []
  sweepLeftovers()
  const record = () =>
    writeFileSync(
      ledger,
      JSON.stringify({
        runner: process.pid,
        bin,
        pids: children.map((c) => c.pid).filter((p): p is number => p !== undefined),
      } satisfies Ledger),
    )

  const teardown = async () => {
    await Promise.all(children.map(stop))
    rmSync(ledger, { force: true })
    rmSync(binDir, { recursive: true, force: true, maxRetries: 5, retryDelay: 400 })
    if (!keepRunDir) rmSync(runDir, { recursive: true, force: true, maxRetries: 10, retryDelay: 500 })
  }

  try {
    const started = Date.now()
    if (!external) for (const lane of lanes) mkdirSync(join(lane.mediaDir, 'downloads'), { recursive: true })
    // Needs internal/webui/dist (run `npm run build` first; `make e2e` does).
    const built = spawnSync(
      'go',
      ['build', '-tags', 'webembed', '-trimpath', '-o', bin, './cmd/stayarrwhile'],
      {
        cwd: repo,
        stdio: 'inherit',
      },
    )
    if (built.status !== 0) throw new Error('go build of the e2e server failed (see above)')
    process.env.E2E_BIN = bin

    await Promise.all(
      lanes.map(async (lane) => {
        const fakesURL = `http://${external ? '127.0.0.1' : lane.host}:7701/3/configuration`
        await refuseIfAnswering(fakesURL)
        children.push(
          await start(
            `${lane.name} fakes`,
            bin,
            [
              'fakes',
              '--step',
              '0.5',
              '--host',
              lane.fakesBind,
              '--downloads',
              lane.fakesDownloads,
              '--arr-disk',
              lane.fakesMedia,
              '--now',
              fixtureNow,
              '--tools',
              lane.toolsDir,
            ],
            { cwd: repo, env: process.env },
            fakesURL,
          ),
        )
        record()
        if (external) return
        const health = `${lane.baseURL}/api/v1/health`
        await refuseIfAnswering(health)
        children.push(
          await start(`${lane.name} server`, bin, [], { cwd: repo, env: serverEnv(lane) }, health),
        )
        record()
      }),
    )
    const took = ((Date.now() - started) / 1000).toFixed(1)
    console.log(`e2e: ${lanes.length} lane${lanes.length === 1 ? '' : 's'} up in ${took} s`)
  } catch (err) {
    await teardown()
    throw err
  }
  return teardown
}

/** The server's environment for a lane: its own folders, address and fakes. */
function serverEnv(lane: Lane): NodeJS.ProcessEnv {
  const f = lane.fakesHost
  return {
    ...process.env,
    STAYARR_CONFIG: lane.configDir,
    STAYARR_MEDIA: lane.mediaDir,
    STAYARR_PORT: '6363',
    STAYARR_BIND: lane.host,
    STAYARR_LOG_LEVEL: 'warn',
    STAYARR_TMDB_URL: `http://${f}:7701/3`,
    STAYARR_TMDB_IMAGE_URL: `http://${f}:7702`,
    // Never the real plex.tv: the fake on 7721 (PIN, account, watchlist, approval page).
    STAYARR_PLEX_TV_URL: `http://${f}:7721`,
    STAYARR_PLEX_DISCOVER_URL: `http://${f}:7721`,
    STAYARR_PLEX_AUTH_URL: `http://${f}:7721/auth`,
    STAYARR_PLEX_WEB_URL: `http://${f}:7721/web`,
    // Never the real OpenSubtitles.com: the fake on 7723; fake ffprobe and alass.
    STAYARR_OPENSUBTITLES_URL: `http://${f}:7723/api/v1`,
    // Never the real MusicBrainz or Cover Art Archive: the fakes on 7727 and 7728.
    STAYARR_MUSICBRAINZ_URL: `http://${f}:7727`,
    STAYARR_COVERART_URL: `http://${f}:7728`,
    STAYARR_FAKE_TOOLS: '1',
    STAYARR_FFPROBE: join(lane.toolsDir, `ffprobe${exe}`),
    STAYARR_ALASS: join(lane.toolsDir, `alass${exe}`),
    STAYARR_FFMPEG: join(lane.toolsDir, `ffmpeg${exe}`),
    TZ: 'Europe/London',
    STAYARR_DEV: '1',
    // v0.4.1 (item 97): the fixture library leaves folders no title owns;
    // v041-core.spec.ts turns Found on disk on for its own test.
    STAYARR_FOUND_ON_DISK: 'off',
    STAYARR_FAKE_NOW: fixtureNow,
  }
}

/** Another run (or a leftover) on these addresses would mix two suites' state. */
async function refuseIfAnswering(url: string) {
  if (await answers(url)) {
    throw new Error(
      `${url} already answers: another e2e run, a media run or a leftover server is using it. Stop it first.`,
    )
  }
}

/** Up as Playwright's webServer counts it: 2xx, 3xx, or 400–403 (the fake TMDB says 401 without a key). */
async function answers(url: string) {
  try {
    const res = await fetch(url, { signal: AbortSignal.timeout(1000), redirect: 'manual' })
    return res.status < 404
  } catch {
    return false
  }
}

/** Starts a process and waits until `url` answers, with its stderr shown under `label`. */
async function start(
  label: string,
  cmd: string,
  args: string[],
  opts: { cwd: string; env: NodeJS.ProcessEnv },
  url: string,
): Promise<ChildProcess> {
  const child = spawn(cmd, args, { ...opts, stdio: ['ignore', 'ignore', 'pipe'] })
  let tail = ''
  child.stderr!.setEncoding('utf8')
  child.stderr!.on('data', (chunk: string) => {
    tail = (tail + chunk).slice(-4000)
    for (const line of chunk.split(/\r?\n/)) if (line.trim()) process.stderr.write(`[${label}] ${line}\n`)
  })
  let exited: number | null = null
  child.on('exit', (code) => (exited = code ?? -1))
  const deadline = Date.now() + 180_000
  while (Date.now() < deadline) {
    if (exited !== null) throw new Error(`${label} stopped (exit ${exited}) before ${url} answered:\n${tail}`)
    if (await answers(url)) return child
    await new Promise((r) => setTimeout(r, 250))
  }
  child.kill()
  throw new Error(`${label}: ${url} didn't answer within 3 minutes:\n${tail}`)
}

async function stop(child: ChildProcess) {
  if (child.exitCode !== null || child.signalCode !== null) return
  const gone = new Promise<void>((r) => child.once('exit', () => r()))
  child.kill()
  await Promise.race([gone, new Promise((r) => setTimeout(r, 10_000))])
}
