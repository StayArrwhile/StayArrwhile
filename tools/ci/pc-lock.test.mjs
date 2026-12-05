import { test } from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { STALE_CI_MIN, callerPid, give, holder, pidOf, staleCI, staleHolder, take, tryTake } from './pc-lock.mjs'

// 4 Dec 2026: take from Git Bash named its parent, a stand-in that ended
// with take, so the next caller cleared the lock as abandoned mid-run.
test('callerPid: Git Bash must name its shell; elsewhere the caller is the parent', () => {
  const live = (pid) => pid === 4242
  const gitBash = { env: { MSYSTEM: 'MINGW64' }, platform: 'win32', ppid: 77, alive: live }
  assert.match(callerPid({ ...gitBash, owner: 'lane x' }).error, /Git Bash.*--parent-pid "\$\(cat \/proc\/\$\$\/winpid\)"/)
  assert.deepEqual(callerPid({ ...gitBash, owner: 'lane x', given: '4242' }), { pid: 4242 })
  assert.deepEqual(callerPid({ ...gitBash, owner: 'CI full run 1-1 (job timeout 150 min)' }), { pid: 77 }, 'CI is judged by its timeout')
  assert.deepEqual(callerPid({ env: {}, platform: 'win32', ppid: 77, owner: 'x', alive: live }), { pid: 77 }, 'PowerShell or cmd')
  assert.deepEqual(callerPid({ env: { MSYSTEM: 'MINGW64' }, platform: 'linux', ppid: 77, owner: 'x', alive: live }), { pid: 77 })
  assert.match(callerPid({ ...gitBash, owner: 'x', given: '99' }).error, /99 isn't a running process/)
  assert.match(callerPid({ ...gitBash, owner: 'x', given: 'abc' }).error, /must be a process id/)
})

const fresh = () => {
  const root = mkdtempSync(join(tmpdir(), 'pc-lock-'))
  return { root, dir: join(root, 'locks', 'e2e.lock') }
}
const T0 = Date.parse('2026-12-03T14:00:00Z')

test('take and give: one holder at a time, and give only frees its own lock', () => {
  const { root, dir } = fresh()
  try {
    assert.equal(tryTake(dir, 'preflight (pid 1)', T0), true)
    assert.match(holder(dir), /^preflight \(pid 1\) 2026-12-03T14:00:00.000Z$/)
    assert.equal(tryTake(dir, 'CI Full run 9', T0), false, 'a second taker waits')
    assert.equal(give(dir, 'run 9'), false, "CI's give leaves someone else's lock alone")
    assert.equal(existsSync(dir), true)
    assert.equal(give(dir, 'pid 1'), true)
    assert.equal(existsSync(dir), false)
    assert.equal(tryTake(dir, 'CI Full run 9', T0), true)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test("staleCI: only a CI holder older than a CI job's longest run", () => {
  const at = (min) => new Date(T0 - min * 60 * 1000).toISOString()
  const cases = [
    [`CI full run 1-1 (job timeout 150 min) ${at(151)}`, true],
    [`CI full run 1-1 (job timeout 150 min) ${at(149)}`, false],
    [`CI Full (build PC) run 1 ${at(STALE_CI_MIN + 1)}`, true], // no timeout given: the longest
    [`CI Full (build PC) run 1 ${at(STALE_CI_MIN - 1)}`, false],
    [`preflight (pid 5) ${at(500)}`, false], // a local run's lock is never cleared by age
    [`v044-deck (pre-flight) ${at(500)}`, false],
    ['CI Full run 1 (no time)', false],
    ['', false],
  ]
  for (const [text, want] of cases) assert.equal(staleCI(text, T0), want, text)
})

test('take waits for the holder, says who it is, and takes the lock once it is free', async () => {
  const { root, dir } = fresh()
  try {
    tryTake(dir, 'v044-core (pre-flight)', T0)
    let now = T0
    const said = []
    let naps = 0
    const sleep = async (ms) => {
      now += ms
      if (++naps === 3) give(dir, 'v044-core')
    }
    const ok = await take(dir, 'CI Full run 7', { pollMs: 30_000, sayEveryMs: 60_000, log: (s) => said.push(s), sleep, clock: () => now })
    assert.equal(ok, true)
    assert.match(holder(dir), /^CI Full run 7 /)
    assert.ok(said.some((s) => s.includes('waiting; held by v044-core (pre-flight)')))
    assert.ok(said.at(-1).includes('taken'))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test("take clears a killed CI job's stale lock, but gives up on a local run's lock when the wait runs out", async () => {
  const { root, dir } = fresh()
  try {
    tryTake(dir, 'CI full run 3-1 (job timeout 150 min)', T0 - 155 * 60 * 1000)
    let now = T0
    const log = []
    assert.equal(await take(dir, 'preflight (pid 2)', { log: (s) => log.push(s), sleep: async () => {}, clock: () => now }), true)
    assert.ok(log.some((s) => s.includes('clearing a CI job')))
    assert.match(holder(dir), /^preflight \(pid 2\)/)

    const sleep = async (ms) => {
      now += ms
    }
    // The local run (pid 2) is still working: its lock is never cleared by age.
    const local = (pid) => pid === 2
    assert.equal(await take(dir, 'CI Full run 4', { waitMs: 5 * 60 * 1000, pollMs: 60_000, log: (s) => log.push(s), sleep, clock: () => now, alive: local }), false)
    assert.ok(log.at(-1).includes('gave up after 5 minutes; still held by preflight (pid 2)'))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

// Item 171: a stopped run never gives the lock back, and a stopped
// waiter's loop lived on and took it. A fake process table stands in for
// the PC's: pid 10 is a caller's shell still working, pid 20 a run that
// was stopped, pid 30 the take process itself, which exits at once.
const table = new Set([10])
const alive = (pid) => table.has(pid)

test('pidOf: the process a holder names, from the pre-flight, release.ps1 or take', () => {
  assert.equal(pidOf('preflight (tools/preflight.mjs, pid 4242) 2026-12-03T14:00:00.000Z'), 4242)
  assert.equal(pidOf('tools/release.ps1 v0.4.4 (pid 77) 2026-12-03T14:00:00'), 77)
  assert.equal(pidOf('v044-deck (e2e) (caller pid 10) 2026-12-03T14:00:00.000Z'), 10)
  assert.equal(pidOf('v044-deck (pre-flight) 2026-12-03T14:00:00.000Z'), 0)
  assert.equal(pidOf('rapid 1234 2026'), 0)
})

test('staleHolder: a run that has gone is stale; a live caller, a local run without a pid and CI are judged as before', () => {
  const at = new Date(T0 - 10 * 60 * 1000).toISOString()
  assert.match(staleHolder(`preflight (tools/preflight.mjs, pid 20) ${at}`, T0, alive), /a run that has gone \(pid 20/)
  // take's own process (30) has exited, but the lock names its caller.
  assert.equal(staleHolder(`v044-deck (e2e) (caller pid 10) ${at}`, T0, alive), '')
  assert.equal(staleHolder(`v044-deck (pre-flight) ${at}`, T0, alive), '', 'no pid: never cleared by a pid')
  // CI's step shell ends while its job goes on: CI is judged by its timeout.
  assert.equal(staleHolder(`CI full run 5-1 (job timeout 150 min) (caller pid 20) ${at}`, T0, alive), '')
  assert.match(staleHolder(`CI full run 5-1 (job timeout 150 min) ${new Date(T0 - 151 * 60 * 1000).toISOString()}`, T0, alive), /CI job/)
})

test('take clears a stopped holder at once, and keeps a live caller whose take has exited', async () => {
  const { root, dir } = fresh()
  try {
    tryTake(dir, 'preflight (tools/preflight.mjs, pid 20)', T0)
    const log = []
    assert.equal(await take(dir, 'v044-core (e2e) (caller pid 10)', { log: (s) => log.push(s), sleep: async () => {}, clock: () => T0, alive }), true)
    assert.ok(log.some((s) => s.includes('clearing the lock of a run that has gone (pid 20')), log.join('\n'))
    assert.match(holder(dir), /^v044-core \(e2e\) \(caller pid 10\)/)

    // The caller (10) is working; its take (30) is gone: the lock stays.
    let now = T0
    const sleep = async (ms) => {
      now += ms
    }
    assert.equal(await take(dir, 'preflight (tools/preflight.mjs, pid 31)', { waitMs: 3 * 60 * 1000, pollMs: 60_000, log: (s) => log.push(s), sleep, clock: () => now, alive }), false)
    assert.match(holder(dir), /^v044-core \(e2e\) \(caller pid 10\)/)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('a waiter whose caller has gone stops waiting, and takes nothing', async () => {
  const { root, dir } = fresh()
  try {
    tryTake(dir, 'CI full run 6-1 (job timeout 150 min)', T0)
    let now = T0
    let naps = 0
    const log = []
    const sleep = async (ms) => {
      now += ms
      if (++naps === 2) table.delete(40) // the pre-flight's shell is stopped
    }
    table.add(40)
    const ok = await take(dir, 'preflight (tools/preflight.mjs, pid 41)', { parentPid: 40, pollMs: 30_000, log: (s) => log.push(s), sleep, clock: () => now, alive })
    assert.equal(ok, false)
    assert.ok(log.at(-1).includes('the run that asked for it (pid 40) has gone'), log.join('\n'))
    give(dir, 'run 6-1')
    assert.equal(existsSync(dir), false, 'the waiter never took the lock')
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
