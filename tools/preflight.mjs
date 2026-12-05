#!/usr/bin/env node
// The pre-flight (field notes item 66): the quick checks to run before a
// release rehearsal or a push, so a lint warning or a stale browser
// expectation costs minutes, not a full CI round.
//
//   make preflight                     (Linux, macOS, the CI image)
//   node tools/preflight.mjs [options] (anywhere, Windows included)
//   tools\release.ps1 -Preflight
//
// It checks that the generated code is current and that no hand-written
// file grew past its size (tools/ci/size-ratchet.mjs), then runs side by side:
//   - lint: golangci-lint; eslint, tsc and prettier;
//   - the Go unit tests (go test -short: CI's race suite runs them all again,
//     and the timed 10k budgets and the million-title fuzz are CI's), with
//     internal/app split into shards as in CI (deploy/ci-race.sh);
//   - the web unit tests (vitest) and the web build;
// then the browser specs for what changed since the last release
// (tools/changed-specs.mjs; shared code means all of them), after the
// foundation, in parallel lanes. It goes on after a failure, so one run shows
// every problem, and prints the end of each failing step's log (the full
// logs stay in a folder it names).
//
// Options:
//   --base <ref>   compare with this commit, not the newest release tag
//   --all          every browser spec
//   --no-e2e       no browser specs
//
// On Windows the build PC runs one heavy thing at a time (item 166): its
// CI jobs, every e2e, media and release run, and this pre-flight's Go tests
// and browser specs. So this waits for the lock, the folder
// %LOCALAPPDATA%\StayArrwhile\locks\e2e.lock (tools/ci/pc-lock.mjs), holds it
// for the tests and the browser specs, and gives it back. A caller that
// already holds the lock (tools\release.ps1) sets E2E_LOCK_HELD=1.
//
// A stopped pre-flight never gave the lock back, and its waiting loop lived
// on and took it for a run nobody wanted (item 171). So it watches the
// process that started it: once that has gone, it stops waiting, stops its
// checks and gives the lock back.
//
// Memory (item 170): straight after a Full, Go links failed with "cannot
// allocate memory" (commit ran out while RAM was free). So internal/app's
// test binary is built once (go test -c) and its shards run that binary,
// the other packages build at most four at a time (-p 4), and on Windows
// the heavy step waits, saying so, until enough commit is free
// (PREFLIGHT_MIN_COMMIT_GB, 8 by default; at most 30 minutes, then it goes
// ahead). tools\ci\memlog.ps1 logs memory every 10 s while it waits and
// while it runs, into the logs folder (memory.csv), and the summary says how
// low free commit fell.
import { spawn, spawnSync } from 'node:child_process'
import { appendFileSync, createWriteStream, existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { defaultDir as lockDirOf, give as giveLock, running, take as waitForLock } from './ci/pc-lock.mjs'
import { latestFreeCommit, summary as memorySummary, waitForCommit } from './ci/memwait.mjs'

const repo = join(dirname(fileURLToPath(import.meta.url)), '..')
const web = join(repo, 'web')
const args = process.argv.slice(2)
const flag = (name) => args.includes(name)
const option = (name) => {
  const i = args.indexOf(name)
  return i >= 0 ? args[i + 1] : undefined
}
const win = process.platform === 'win32'
const exe = win ? '.exe' : ''
const logs = mkdtempSync(join(tmpdir(), 'stayarr-preflight-'))

const gopath = spawnSync('go', ['env', 'GOPATH'], { encoding: 'utf8' }).stdout.trim()
const gobin = process.env.GOBIN || join(gopath, 'bin')
const tool = (name) => {
  const local = join(gobin, name + exe)
  return existsSync(local) ? local : name
}

// Everything it started, so a stopped pre-flight stops it all (item 171).
const children = new Set()
function stopChildren() {
  for (const c of children) {
    if (win) spawnSync('taskkill', ['/T', '/F', '/PID', String(c.pid)], { stdio: 'ignore' })
    else c.kill('SIGTERM')
  }
  children.clear()
}

/** Runs one command with its output in <logs>/<name>.log; resolves to its exit code. */
function exec(name, cmd, cmdArgs, opts = {}) {
  return new Promise((resolve) => {
    const log = createWriteStream(join(logs, `${name}.log`))
    // npm and npx are .cmd scripts on Windows, which only a shell runs (no argument here has a space).
    const viaShell = win && (cmd === 'npm' || cmd === 'npx')
    const child = viaShell
      ? spawn([cmd, ...cmdArgs].join(' '), { cwd: repo, shell: true, ...opts })
      : spawn(cmd, cmdArgs, { cwd: repo, ...opts })
    children.add(child)
    child.stdout.pipe(log, { end: false })
    child.stderr.pipe(log, { end: false })
    child.on('error', (err) => {
      children.delete(child)
      log.end(`\n${err.message}\n`)
      resolve(1)
    })
    child.on('close', (code) => {
      children.delete(child)
      log.end(() => resolve(code ?? 1))
    })
  })
}

const results = []
/** A check: its commands one after another; it fails at the first that does. */
async function check(title, name, steps) {
  const started = Date.now()
  let ok = true
  for (const [i, [cmd, cmdArgs, opts]] of steps.entries()) {
    const code = await exec(steps.length > 1 ? `${name}-${i + 1}` : name, cmd, cmdArgs, opts)
    if (code !== 0) {
      ok = false
      break
    }
  }
  const r = { title, ok, secs: Math.round((Date.now() - started) / 1000), name }
  console.log(`  ${ok ? '● passed' : '✕ failed'}  ${title} (${r.secs} s)`)
  results.push(r)
  return ok
}

// The lock (Windows, the shared build PC; tools/ci/pc-lock.mjs): waited for,
// not refused, since CI's build-PC jobs take it too and finish by themselves.
const lockDir = lockDirOf()
const lockOwner = `preflight (tools/preflight.mjs, pid ${process.pid})`
let lockTaken = false
// The process that started this one: its life is the run's (item 171).
const parentPid = process.ppid
async function takeLock() {
  if (!win || process.env.E2E_LOCK_HELD === '1') return true
  lockTaken = await waitForLock(lockDir, lockOwner, { waitMs: 3 * 60 * 60 * 1000, parentPid })
  return lockTaken
}
function dropLock() {
  if (lockTaken) {
    giveLock(lockDir, `pid ${process.pid})`)
    lockTaken = false
  }
}

// The memory log (Windows; tools/ci/memlog.ps1): one long-lived sampler,
// which ends with this process or by itself once this one has gone.
const memlog = join(logs, 'memory.csv')
let sampler = null
function startMemlog() {
  if (!win || process.env.PREFLIGHT_MEMLOG === '0') return
  // As the repo runs its own scripts (CI, tools\media.ps1): this process only.
  const script = join(repo, 'tools', 'ci', 'memlog.ps1')
  sampler = spawn('powershell', ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', script, '-Out', memlog, '-ParentPid', String(process.pid)], {
    stdio: 'ignore',
    windowsHide: true,
  })
  sampler.on('error', () => (sampler = null))
}
function stopMemlog() {
  if (sampler) {
    spawnSync('taskkill', ['/T', '/F', '/PID', String(sampler.pid)], { stdio: 'ignore' })
    sampler = null
  }
}

process.on('exit', () => {
  stopChildren()
  stopMemlog()
  dropLock()
})
for (const sig of ['SIGINT', 'SIGTERM']) process.on(sig, () => process.exit(130))
// Stopped from outside (the shell that ran it killed): stop the checks and
// give the lock back, rather than run on for nobody.
setInterval(() => {
  if (!running(parentPid)) {
    console.error(`\nThe process that started the pre-flight (pid ${parentPid}) has gone: stopping its checks and giving the lock back.`)
    process.exit(130)
  }
}, 5000).unref()

const began = Date.now()
console.log(`Pre-flight (logs in ${logs}):`)

// 1. Generated code, before anything reads it (gen rewrites the files).
await check('generated code is current', 'gen', [
  [tool('sqlc'), ['generate']],
  [tool('oapi-codegen'), ['-config', 'internal/api/oapi-codegen.yaml', 'internal/api/openapi.yaml']],
  ['npm', ['run', '--silent', 'gen'], { cwd: web }],
  ['gofmt', ['-w', 'internal/db/gen', 'internal/api/gen']],
  ['git', ['diff', '--exit-code', '--stat', '--', 'internal/db/gen', 'internal/api/gen', 'web/src/api/schema.d.ts']],
])

// No hand-written file grew past its size (the ratchet, F35 stage 2).
await check('file sizes (tools/ci/size-ratchet.mjs)', 'sizes', [['node', ['tools/ci/size-ratchet.mjs']]])

// The heavy part starts here: wait for the build PC (item 166), logging
// memory while it waits (item 170).
startMemlog()
if (!(await takeLock())) {
  console.error(
    running(parentPid)
      ? `\n${lockDir} stayed held for 3 hours, so nothing heavy was run. Try again later.`
      : '\nThe run that started the pre-flight has gone, so it stopped waiting for the lock.',
  )
  process.exit(1)
}
// Enough commit for the Go links (item 170): wait, and say so.
const needGB = Number(process.env.PREFLIGHT_MIN_COMMIT_GB ?? 8)
await waitForCommit({ sample: () => (sampler ? latestFreeCommit(memlog) : null), needMB: needGB * 1024 })

// 2. Side by side. internal/app's tests wait far more than they compute
// (each boots a server), so they run in shards, as in CI, all from one
// test binary built once: six links of it at once ran out of memory
// (item 170).
const shards = 6
const goP = ['-p', '4']
const appDir = join(repo, 'internal', 'app')
const appBin = join(logs, `app.test${exe}`)
const rest = spawnSync('go', ['list', './...'], { cwd: repo, encoding: 'utf8' })
  .stdout.split(/\r?\n/)
  .filter((p) => p && !p.endsWith('/internal/app'))
const appShards = check("Go build: internal/app's test binary, once", 'go-app-build', [['go', ['test', ...goP, '-c', '-o', appBin, './internal/app']]]).then((ok) => {
  // The tests, from the binary itself (go test -list would link it again).
  const appTests = ok
    ? spawnSync(appBin, ['-test.list', '.*'], { cwd: appDir, encoding: 'utf8' })
        .stdout.split(/\r?\n/)
        .filter((l) => /^(Test|Example|Fuzz)/.test(l))
    : []
  return Promise.all(
    Array.from({ length: shards }, (_, i) => {
      const title = `Go unit tests: internal/app, shard ${i + 1} of ${shards}`
      if (!ok) return results.push({ title, ok: false, secs: 0, note: "not run: the test binary didn't build" })
      const list = appTests.filter((_, n) => n % shards === i)
      if (!list.length) return null
      // As go test runs it: from the package's folder, -short, a 10-minute limit.
      return check(title, `go-app${i + 1}`, [[appBin, ['-test.short', '-test.timeout=10m', '-test.run', `^(${list.join('|')})$`], { cwd: appDir }]])
    }),
  )
})
let built = false
await Promise.all([
  check('Go lint', 'golangci', [[tool('golangci-lint'), ['run', './...']]]),
  check('web lint (eslint, tsc, prettier)', 'web-lint', [['npm', ['run', '--silent', 'lint'], { cwd: web }]]),
  check('Go unit tests', 'go-test', [['go', ['test', '-short', ...goP, ...rest]]]),
  appShards,
  check('web unit tests', 'vitest', [['npm', ['test', '--silent'], { cwd: web }]]),
  check('web build', 'web-build', [['npm', ['run', '--silent', 'build'], { cwd: web }]]).then((ok) => (built = ok)),
])

// 3. The browser specs.
if (flag('--no-e2e')) {
  results.push({ title: 'browser specs', ok: true, secs: 0, note: 'skipped (--no-e2e)' })
} else if (!built) {
  results.push({ title: 'browser specs', ok: false, secs: 0, note: 'not run: the web build failed' })
} else {
  let only = 'all'
  if (!flag('--all')) {
    const picked = spawnSync('node', [join(repo, 'tools', 'changed-specs.mjs'), ...(option('--base') ? [option('--base')] : [])], {
      cwd: repo,
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'inherit'],
    })
    only = picked.status === 0 ? picked.stdout.trim() : 'all'
  }
  const what = only === 'all' ? 'all' : only === 'foundation' ? 'the foundation' : `${only.split(',').length} + the foundation`
  await check(`browser specs (${what})`, 'e2e', [['npx', ['playwright', 'test'], { cwd: web, env: { ...process.env, E2E_ONLY: only } }]])
}
dropLock()
stopMemlog()

const total = Math.round((Date.now() - began) / 1000)
let memory = ''
if (existsSync(memlog)) {
  memory = memorySummary(readFileSync(memlog, 'utf8'))
  if (memory) appendFileSync(memlog, `# ${memory}\n`)
}
console.log('\nPre-flight:')
for (const r of results) console.log(`  ${r.ok ? '● passed' : '✕ failed'}  ${r.title}${r.note ? ` — ${r.note}` : ''} (${r.secs} s)`)
const failed = results.filter((r) => !r.ok)
for (const r of failed.filter((x) => x.name)) {
  for (const f of [`${r.name}.log`, ...[1, 2, 3, 4, 5].map((i) => `${r.name}-${i}.log`)]) {
    const p = join(logs, f)
    if (!existsSync(p)) continue
    const lines = readFileSync(p, 'utf8').trimEnd().split(/\r?\n/)
    console.log(`\n--- ${r.title}: the end of ${p}\n${lines.slice(-60).join('\n')}`)
  }
}
if (memory) console.log(`\nMemory: ${memory}${failed.length ? ` (${memlog})` : ''}.`)
console.log(
  failed.length
    ? `\n✕ ${failed.length} of ${results.length} checks failed in ${total} s. Fix them before the full rehearsal.`
    : `\n● Pre-flight passed in ${total} s. Next: a push for CI, or the full rehearsal (tools\\release.ps1 -Rehearse).`,
)
if (!failed.length) rmSync(logs, { recursive: true, force: true })
process.exit(failed.length ? 1 : 0)
