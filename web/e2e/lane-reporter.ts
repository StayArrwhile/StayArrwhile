import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import { basename, join } from 'node:path'
import type { FullResult, Reporter, Suite, TestCase, TestResult } from '@playwright/test/reporter'

type File = {
  lane: string
  file: string
  tests: number
  done: number
  failed: number
  start: number
  end: number
}

/**
 * Says how long each lane and each spec file took (e2e/lanes.ts), as each
 * file finishes and at the end, so the lanes can be kept even. With
 * E2E_TIMES=<path> it also writes { "file.spec.ts": seconds } there, the
 * numbers e2e/lanes.ts `seconds` wants.
 *
 * When a test fails it also prints its lane server's warnings and errors
 * from the minute before the test began until it ended: CI keeps no server
 * log, and item 109's repeats could only say what the test saw.
 */
export default class LaneReporter implements Reporter {
  private files = new Map<string, File>()
  private begun = Date.now()

  onBegin(_config: unknown, suite: Suite) {
    this.begun = Date.now()
    for (const test of suite.allTests()) {
      const f = this.entry(test)
      if (f) f.tests++
    }
  }

  onTestEnd(test: TestCase, result: TestResult) {
    const f = this.entry(test)
    if (!f) return
    const start = result.startTime.getTime()
    f.start = f.start ? Math.min(f.start, start) : start
    f.end = Math.max(f.end, start + result.duration)
    f.done++
    if (result.status !== 'passed' && result.status !== 'skipped') {
      f.failed++
      serverWarnings(f.lane, start - 60_000, start + result.duration)
    }
    if (f.done === f.tests) {
      const mark = f.failed ? `✕ ${f.failed} failed` : '● passed'
      console.log(`[${f.lane}] ${f.file}: ${mark} · ${secs(f.end - f.start)} s`)
    }
  }

  onEnd(result: FullResult) {
    const lanes = new Map<string, File[]>()
    for (const f of this.files.values()) lanes.set(f.lane, [...(lanes.get(f.lane) ?? []), f])
    console.log(`\nLanes (${result.status}, ${secs(Date.now() - this.begun)} s in all):`)
    for (const [lane, files] of [...lanes].sort(([a], [b]) => a.localeCompare(b, 'en', { numeric: true }))) {
      const ran = files.filter((f) => f.start)
      const wall = ran.length ? Math.max(...ran.map((f) => f.end)) - Math.min(...ran.map((f) => f.start)) : 0
      console.log(
        `  ${lane}: ${secs(wall)} s · ${files.map((f) => `${f.file.replace('.spec.ts', '')} ${secs(f.end - f.start)}`).join(', ')}`,
      )
    }
    const out = process.env.E2E_TIMES
    if (out) {
      const times: Record<string, number> = {}
      for (const f of this.files.values()) {
        if (f.start) times[f.file] = Math.max(times[f.file] ?? 0, Math.round((f.end - f.start) / 1000))
      }
      writeFileSync(out, JSON.stringify(times, null, 2) + '\n')
    }
  }

  private entry(test: TestCase): File | undefined {
    const lane = test.parent.project()?.name ?? ''
    if (!lane || lane.endsWith('-env')) return undefined
    const file = basename(test.location.file)
    const key = `${lane}/${file}`
    let f = this.files.get(key)
    if (!f) {
      f = { lane, file, tests: 0, done: 0, failed: 0, start: 0, end: 0 }
      this.files.set(key, f)
    }
    return f
  }
}

const secs = (ms: number) => (ms / 1000).toFixed(0)

/**
 * Prints a lane server's WARN and ERROR log lines between two moments (the
 * server writes JSON lines to <config>/logs/stayarrwhile.log; with one lane
 * the run's folder is its config, else <run>/<lane>). Says nothing when
 * there's no log to read (a server run by hand, E2E_BASE_URL).
 */
function serverWarnings(lane: string, from: number, to: number) {
  const run = process.env.E2E_RUN_DIR
  if (!run) return
  const file = [join(run, lane, 'logs', 'stayarrwhile.log'), join(run, 'logs', 'stayarrwhile.log')].find(
    (f) => existsSync(f),
  )
  if (!file) return
  const lines: string[] = []
  for (const raw of readFileSync(file, 'utf8').split('\n')) {
    if (!raw.trim()) continue
    let e: Record<string, unknown>
    try {
      e = JSON.parse(raw) as Record<string, unknown>
    } catch {
      continue
    }
    const level = String(e.level ?? '')
    const at = Date.parse(String(e.time ?? ''))
    if ((level !== 'WARN' && level !== 'ERROR') || !(at >= from && at <= to)) continue
    const { time, level: _l, msg, ...rest } = e
    const extra = Object.entries(rest)
      .map(([k, v]) => `${k}=${typeof v === 'string' ? v : JSON.stringify(v)}`)
      .join(' ')
    lines.push(`  ${String(time).slice(11, 19)} ${level} ${String(msg)}${extra ? ` · ${extra}` : ''}`)
  }
  if (lines.length === 0) {
    console.log(`[${lane}] the server logged no warnings or errors during the failed test`)
    return
  }
  console.log(
    `[${lane}] the server's warnings and errors during the failed test (${lines.length}, the last 40):`,
  )
  for (const l of lines.slice(-40)) console.log(l.length > 400 ? `${l.slice(0, 400)}…` : l)
}
