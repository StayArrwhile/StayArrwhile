#!/usr/bin/env node
// The build PC's lock (field notes, item 166): one heavy run at a time.
//
// The build PC runs CI's build-PC jobs (Quick on the PC, Full, Nightly) and
// the local heavy runs (the pre-flight, e2e, media and release runs). It
// can't run two of them at once: on 3 Dec a Full beside a pre-flight's Go
// tests timed out in axe checks in every browser lane, and a pre-flight beside a
// Full did the same. So everything heavy takes this lock, CI included.
//
// The lock is the folder %LOCALAPPDATA%\StayArrwhile\locks\e2e.lock: making
// a folder is atomic (it fails if it exists); owner.txt inside says who
// holds it and since when. Giving it back removes owner.txt, then the folder.
//
//   node tools/ci/pc-lock.mjs take --owner "<who>" [--wait-min 80] [--parent-pid <pid>]
//   node tools/ci/pc-lock.mjs give --if-owner "<text in owner.txt>"
//
// From Git Bash, take needs --parent-pid "$(cat /proc/$$/winpid)" (the
// shell's Windows pid) and refuses without it; from PowerShell,
// --parent-pid $PID holds it for the whole command line.
//
// take waits (printing who holds it every few minutes) and exits 1 if the
// wait runs out. A lock held by CI for longer than a CI job can run (its
// owner starts "CI ", says "(job timeout N min)", and its time is more than
// N minutes old) is a job that was killed before it gave the lock back, so
// take clears it. Without a timeout in the text, STALE_CI_MIN applies. give removes
// the lock only if owner.txt contains the given text, so a job never frees
// someone else's lock.
//
// A run that was stopped never gives the lock back (item 171: a stopped
// background pre-flight's waiter lived on and took the lock for a run
// nobody wanted; a stopped holder kept it). So a holder's owner.txt names
// the process whose life is the run's ("pid N"): the pre-flight's own, or,
// for take from the command line, the caller's (--parent-pid, or the shell
// that ran take), never take's own, which exits at once. A holder whose
// process no longer runs is cleared like a killed CI job, and a waiter
// whose caller has gone stops waiting. CI's holders are judged only by
// their job timeout: a CI step's shell ends while its job goes on.
import { mkdirSync, readFileSync, rmdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { pathToFileURL } from 'node:url'

export const STALE_CI_MIN = 300 // longer than any CI job's timeout (Nightly: 300)
export const defaultDir = () => join(process.env.LOCALAPPDATA ?? '', 'StayArrwhile', 'locks', 'e2e.lock')

/** Who holds the lock (owner.txt's text), or '' if nobody or not written yet. */
export function holder(dir) {
  try {
    return readFileSync(join(dir, 'owner.txt'), 'utf8').trim()
  } catch {
    return ''
  }
}

/** A CI holder whose time is older than a CI job can run: its job was killed. */
export function staleCI(text, now) {
  if (!text.startsWith('CI ')) return false
  const m = text.match(/(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z)\s*$/)
  if (!m) return false
  const t = text.match(/\(job timeout (\d+) min\)/)
  const limit = t ? Number(t[1]) : STALE_CI_MIN
  return now - Date.parse(m[1]) > limit * 60 * 1000
}

/** The pid a holder's owner.txt names ("pid N"), or 0. */
export function pidOf(text) {
  const m = text.match(/\bpid (\d+)\b/)
  return m ? Number(m[1]) : 0
}

/** Whether a process is running (signal 0 tests it, on Windows too). */
export function running(pid) {
  try {
    process.kill(pid, 0)
    return true
  } catch (err) {
    return err.code === 'EPERM' // there, but not ours to signal
  }
}

/**
 * Why a holder is stale ('' if it isn't): a CI job older than its timeout,
 * or a run whose process has gone. alive is injectable for tests.
 */
export function staleHolder(text, now, alive = running) {
  if (staleCI(text, now)) return `a CI job's lock older than its timeout (${text})`
  const pid = pidOf(text)
  if (!text.startsWith('CI ') && pid > 0 && !alive(pid)) return `the lock of a run that has gone (pid ${pid} isn't running: ${text})`
  return ''
}

/** One try: true if taken. */
export function tryTake(dir, owner, now = Date.now()) {
  mkdirSync(dirname(dir), { recursive: true })
  try {
    mkdirSync(dir)
  } catch (err) {
    if (err.code !== 'EEXIST') throw err
    return false
  }
  writeFileSync(join(dir, 'owner.txt'), `${owner} ${new Date(now).toISOString()}\n`)
  return true
}

/** Remove the lock if owner.txt contains ifOwner (or always, if ifOwner is empty). */
export function give(dir, ifOwner = '') {
  const who = holder(dir)
  if (ifOwner && !who.includes(ifOwner)) return false
  rmSync(join(dir, 'owner.txt'), { force: true })
  try {
    rmdirSync(dir)
  } catch (err) {
    if (err.code !== 'ENOENT') throw err
  }
  return true
}

/**
 * Wait for the lock and take it. Resolves true when taken, false if the wait
 * ran out. sleep and clock are injectable for tests.
 */
export async function take(
  dir,
  owner,
  { waitMs = 80 * 60 * 1000, pollMs = 30 * 1000, sayEveryMs = 5 * 60 * 1000, log = console.log, sleep, clock = Date.now, parentPid = 0, alive = running } = {},
) {
  const nap = sleep ?? ((ms) => new Promise((r) => setTimeout(r, ms)))
  const start = clock()
  let said = -Infinity
  for (;;) {
    const now = clock()
    if (parentPid > 0 && !alive(parentPid)) {
      log(`build-PC lock: the run that asked for it (pid ${parentPid}) has gone, so not waiting any more`)
      return false
    }
    if (tryTake(dir, owner, now)) {
      log(`build-PC lock taken: ${owner}`)
      return true
    }
    const who = holder(dir)
    const why = staleHolder(who, now, alive)
    if (why) {
      log(`build-PC lock: clearing ${why}`)
      give(dir, who)
      continue
    }
    if (now - start >= waitMs) {
      log(`build-PC lock: gave up after ${Math.round(waitMs / 60000)} minutes; still held by ${who || 'someone (no owner.txt yet)'}`)
      return false
    }
    if (now - said >= sayEveryMs) {
      log(`build-PC lock: waiting; held by ${who || 'someone (no owner.txt yet)'}`)
      said = now
    }
    await nap(pollMs)
  }
}

/**
 * The pid whose life is the run's, for take from the command line: the
 * --parent-pid given, else take's parent (the caller's shell). Not under
 * Git Bash (MSYSTEM set on Windows): there take's parent is a stand-in
 * process that ends as soon as take does, so the lock looked abandoned and
 * the next caller cleared it while the run went on (4 Dec 2026). Returns
 * { pid } or { error }. CI's holders are judged by their job timeout, so
 * they need no pid.
 */
export function callerPid({ given, owner = '', env = process.env, platform = process.platform, ppid = process.ppid, alive = running }) {
  if (given !== undefined) {
    const pid = Number(given)
    if (!Number.isInteger(pid) || pid <= 0) return { error: `--parent-pid must be a process id (got "${given}")` }
    if (!alive(pid)) return { error: `--parent-pid ${pid} isn't a running process` }
    return { pid }
  }
  if (!owner.startsWith('CI ') && platform === 'win32' && env.MSYSTEM) {
    return {
      error:
        "under Git Bash take's parent is a stand-in that ends with take, so the lock would look abandoned and be cleared. " +
        'Name the shell that lives for the run: --parent-pid "$(cat /proc/$$/winpid)" (Git Bash), or --parent-pid $PID (PowerShell).',
    }
  }
  return { pid: ppid }
}

async function main(argv) {
  const [cmd] = argv
  const opt = (name) => {
    const i = argv.indexOf(name)
    return i >= 0 ? argv[i + 1] : undefined
  }
  const dir = opt('--dir') ?? defaultDir()
  if (cmd === 'take') {
    const owner = opt('--owner')
    if (!owner) {
      console.error('take needs --owner "<who>"')
      return 2
    }
    const waitMin = Number(opt('--wait-min') ?? 80)
    // The caller's life is the run's: take itself ends as soon as it has the lock.
    const caller = callerPid({ given: opt('--parent-pid'), owner })
    if (caller.error) {
      console.error(`build-PC lock not taken: ${caller.error}`)
      return 2
    }
    const parentPid = caller.pid
    const named = owner.startsWith('CI ') ? owner : `${owner} (caller pid ${parentPid})`
    return (await take(dir, named, { waitMs: waitMin * 60 * 1000, parentPid })) ? 0 : 1
  }
  if (cmd === 'give') {
    const ifOwner = opt('--if-owner') ?? ''
    if (!ifOwner) {
      console.error('give needs --if-owner "<text in owner.txt>", so it never frees someone else\'s lock')
      return 2
    }
    const gave = give(dir, ifOwner)
    console.log(gave ? 'build-PC lock given back' : `build-PC lock not ours (held by ${holder(dir) || 'nobody'}): left alone`)
    return 0
  }
  console.error('usage: pc-lock.mjs take --owner "<who>" [--wait-min 80] [--parent-pid <pid>] | give --if-owner "<text>"')
  return 2
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  process.exitCode = await main(process.argv.slice(2))
}
