#!/usr/bin/env node
// One part of CI's Full tier, in deploy/ci.Dockerfile's base image, the
// same way on GitHub's runners and on the build PC (F26 gate 3: Full split
// into jobs that each fit one hosted runner).
//
//   node tools/ci/full-part.mjs race "<parts>"   deploy/ci-race.sh's parts (RACE_ONLY): rest, twice, app0 …
//   node tools/ci/full-part.mjs e2e <i>/<n>      the binary, then the i-th of n shares of the browser specs, in one lane
//   node tools/ci/full-part.mjs security         the toolchain versions and deploy/ci-security.sh
// and for the Nightly (.github/workflows/nightly.yml), the rest of the green target and the stress run:
//   node tools/ci/full-part.mjs tenk             internal/app's 10k-library tests under the race detector
//   node tools/ci/full-part.mjs lint|fuzz|soak|long|web|budgets
//                                                deploy/ci-green.sh's parts
//   node tools/ci/full-part.mjs stress "app <i>/<n>"|rest
//                                                the stress harness (tools/stress) on a starved CPU, three
//                                                times: a share of internal/app's tests, or the rest
//   … --out <dir>                                a folder of this machine's at /out in the container:
//                                                security's findings, or the stress run's (handed back
//                                                to this machine's user when the part ends)
//   node tools/ci/full-part.mjs base --save <file.tar>
//                                                only the base image, saved to a file for the parts
//   node tools/ci/full-part.mjs <part> … --load <file.tar>
//                                                the part, in the base image from that file (not built here)
//   node tools/ci/full-part.mjs e2e-files <i>/<n>
//                                                (inside the image) the share's spec files, for E2E_ONLY
//
// Together the race parts, the e2e shards and security are what
// deploy/ci.Dockerfile's full target runs: the race suite, the binary's
// size and the browser lanes, the security checks and the versions.
//
// It builds the base stage (or loads it, with --load), then runs the part in
// a container of it. On GitHub's runners the base image is built once a run
// (base --save, CI's "Full, the base image" job) and every part loads it:
// eleven builds of it fetched the same modules, packages and images eleven
// times, and one dropped connection in any of them failed the run. On the
// build PC each part builds it, from the PC's own layer cache.
//
// The file is docker save's own tar, not compressed again: Docker's
// containerd image store saves the layers as it keeps them, compressed. On
// Docker Desktop zstd took a 73.03 MB save to 72.98 MB; on GitHub's runners
// its file was the image's size, 3.0 GB.
//
// On a self-hosted runner the container gets what a hosted one has (4 CPUs,
// 16 GB of memory), so the times say whether the part fits there. Either
// way it measures and reports (stdout and the job's summary): the build (or
// load) and run times, the image's size, the container's peak writable
// layer and memory, and, on a Linux host, the disk the job used at its peak.
import { execFileSync, spawn, spawnSync } from 'node:child_process'
import { appendFileSync, existsSync, mkdirSync, readdirSync, rmSync, statSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { gitContextArgs } from './git-context.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const ROOT = join(here, '..', '..')
export const HOSTED = { cpus: 4, memory: '16g' } // GitHub's standard Linux runner for public repos
export const BINARY_LIMIT = 62914560 // 60 MiB, as deploy/ci.Dockerfile's e2e stage

// The parts deploy/ci-green.sh runs, as deploy/ci.Dockerfile's green stages do.
export const GREEN_PARTS = ['lint', 'fuzz', 'soak', 'long', 'web', 'budgets']
// The stress run's CPU starvation: busy loops beside the tests (tools/stress -load).
export const STRESS_LOAD = 4
// Its iterations a shard, as the build PC's stress run (-n 3).
export const STRESS_ITERATIONS = 3

/**
 * The stress run's script lines for a shard. "app <i>/<n>": the i-th of n
 * shares of internal/app's tests (every n-th, as deploy/ci-race.sh shards
 * them; on a hosted runner the whole package doesn't finish inside go
 * test's 30 minutes on a starved CPU). "rest": the rest of the suite. Each
 * three times, each time in another order.
 */
export function stressScript(shard, dir) {
  const s = (shard ?? '').trim()
  const run = `/tmp/stress -out ${dir} -load ${STRESS_LOAD} -n ${STRESS_ITERATIONS}`
  const app = /^app (\d+)\/(\d+)$/.exec(s)
  if (app && Number(app[1]) >= 1 && Number(app[1]) <= Number(app[2])) {
    const [i, n] = [Number(app[1]), Number(app[2])]
    return [
      "go test -race -list '.*' ./internal/app | grep -E '^(Test|Example|Fuzz)' > /tmp/app-tests",
      `awk -v n=${n} -v i=${i % n} 'NR % n == i' /tmp/app-tests > /tmp/share`,
      'test -s /tmp/share',
      `echo "stress: internal/app's tests, share ${i} of ${n}: $(wc -l < /tmp/share) of $(wc -l < /tmp/app-tests)"`,
      `${run} -pkgs ./internal/app -run "^($(paste -sd '|' /tmp/share))\\$"`,
    ]
  }
  if (s === 'rest') return [`${run} -pkgs "$(go list ./... | grep -v '/internal/app$' | paste -sd, -)"`]
  throw new Error(`stress needs its shard: "app <i>/<n>" (1 to n) or "rest" (got "${s}")`)
}

/**
 * A part's script that hands /out back to this machine's user when it ends,
 * however it ends: the container runs as root, and a file only root can
 * read (the security report's) can't be uploaded. owner: "uid:gid", or ''.
 */
export function handBack(script, owner) {
  if (!owner) return script
  return `trap 'chown -R ${owner} /out' EXIT\n${script}`
}

/** The shell script a part runs in the container, and its environment. out: a folder mounted at /out. */
export function partCommand(part, args = [], { out = false } = {}) {
  if (part === 'tenk') return { env: {}, script: 'sh deploy/ci-race.sh tenk' }
  if (GREEN_PARTS.includes(part)) return { env: {}, script: `sh deploy/ci-green.sh ${part}` }
  if (part === 'stress') {
    const dir = out ? '/out' : '/tmp/stress'
    return {
      env: {},
      script: ['set -e', 'go build -o /tmp/stress ./tools/stress', ...stressScript(args[0], dir)].join('\n'),
    }
  }
  if (part === 'race') {
    const only = (args[0] ?? '').trim()
    if (!only) throw new Error('race needs its parts, e.g. "rest" or "app0 app1"')
    return { env: { RACE_ONLY: only }, script: 'sh deploy/ci-race.sh' }
  }
  if (part === 'e2e') {
    const [shard, of] = shardArgs(args)
    return {
      env: { E2E_LANES: '1' },
      script: [
        'set -e',
        `files=$(node tools/ci/full-part.mjs e2e-files ${shard}/${of})`,
        `echo "e2e, share ${shard} of ${of} (after the foundation): $files"`,
        'make build',
        'size=$(stat -c %s bin/stayarrwhile)',
        'echo "binary: $size bytes"',
        `test "$size" -lt ${BINARY_LIMIT}`,
        'E2E_ONLY="$files" npm --prefix web run e2e',
      ].join('\n'),
    }
  }
  if (part === 'security') {
    return { env: { SEC_OUT: out ? '/out' : '/tmp/security' }, script: 'set -e\nsh deploy/ci-versions.sh\nsh deploy/ci-security.sh' }
  }
  throw new Error(`unknown part "${part}": race, e2e, security, tenk, ${GREEN_PARTS.join(', ')} or stress`)
}

function shardArgs(args) {
  const m = /^(\d+)\/(\d+)$/.exec((args[0] ?? '').trim())
  const shard = m ? Number(m[1]) : 0
  const of = m ? Number(m[2]) : 0
  if (!m || of < 1 || shard < 1 || shard > of) {
    throw new Error(`e2e needs <i>/<n>, 1 ≤ i ≤ n (got "${args.join(' ')}")`)
  }
  return [shard, of]
}

/**
 * One share of the browser specs: the lanes web/e2e/lanes.ts plans for `of`
 * lanes (groups kept together), the shard-th, without the foundation every
 * lane runs first. "foundation" when the share is empty (E2E_ONLY then runs
 * the foundation alone, never everything).
 */
export function shardFiles(lanes, specs, shard, of) {
  const plan = lanes.planLanes(specs, of)
  const files = (plan[shard - 1] ?? []).filter((f) => !lanes.foundation.includes(f))
  return files.length ? files.join(',') : 'foundation'
}

/** docker run's arguments for a part. */
export function runArgs({ name, image, env, script, emulate, out = '' }) {
  const args = ['run', '--name', name, '--shm-size', '1g']
  if (emulate) args.push('--cpus', String(HOSTED.cpus), '--memory', HOSTED.memory, '--memory-swap', HOSTED.memory)
  if (out) args.push('-v', `${out}:/out`)
  for (const [k, v] of Object.entries(env)) args.push('-e', `${k}=${v}`)
  args.push('--entrypoint', 'sh', image, '-c', script)
  return args
}

/** Bytes in a size as docker prints it: 0B, 12.3kB, 512MB, 1.5GB, 1.2GiB. */
export function parseSize(text) {
  const m = /^\s*([\d.]+)\s*([kKMGT]?i?B)/.exec(text ?? '')
  if (!m) return 0
  const unit = m[2].replace('i', '').toUpperCase()
  const pow = { B: 0, KB: 1, MB: 2, GB: 3, TB: 4 }[unit] ?? 0
  const base = m[2].includes('i') ? 1024 : 1000
  return Math.round(Number(m[1]) * base ** pow)
}

export function gb(bytes) {
  return `${(bytes / 1e9).toFixed(1)} GB`
}

export function minutes(ms) {
  const s = Math.round(ms / 1000)
  return `${Math.floor(s / 60)} min ${String(s % 60).padStart(2, '0')} s`
}

function quiet(cmd, args) {
  try {
    return execFileSync(cmd, args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim()
  } catch {
    return ''
  }
}

/** Bytes used on the filesystem holding a path (Linux hosts), or 0. */
function usedOn(path) {
  if (process.platform !== 'linux') return 0
  const out = quiet('df', ['-B1', '--output=used', path])
  return Number(out.split('\n')[1] ?? 0) || 0
}

/** The container's writable layer and memory now. */
function sample(name) {
  const layer = parseSize(quiet('docker', ['ps', '-a', '-s', '--filter', `name=^/${name}$`, '--format', '{{.Size}}']))
  const memory = parseSize(quiet('docker', ['stats', '--no-stream', '--format', '{{.MemUsage}}', name]))
  return { layer, memory }
}

/**
 * The part, its arguments, and the base image's file: --save <file> (base:
 * build the image and save it) or --load <file> (a part: load it, don't build).
 */
export function parseArgs(argv) {
  const rest = []
  const files = { save: '', load: '', out: '', cacheFrom: '', cacheTo: '' }
  const names = { save: 'save', load: 'load', out: 'out', 'cache-from': 'cacheFrom', 'cache-to': 'cacheTo' }
  for (let i = 0; i < argv.length; i++) {
    const flag = /^--(save|load|out|cache-from|cache-to)$/.exec(argv[i])
    if (!flag) {
      rest.push(argv[i])
      continue
    }
    const file = argv[i + 1] ?? ''
    if (!file || file.startsWith('--')) throw new Error(`${argv[i]} needs a ${flag[1] === 'out' || flag[1].startsWith('cache') ? 'folder' : 'file'}`)
    files[names[flag[1]]] = file
    i++
  }
  const [part, ...args] = rest
  if (part === 'base' && !files.save) throw new Error('base needs --save <file>')
  if (part === 'base' && files.load) throw new Error('base builds the image: --load is for a part')
  if (part !== 'base' && files.save) throw new Error('--save is for base: a part runs, it saves nothing')
  if (part !== 'base' && (files.cacheFrom || files.cacheTo)) throw new Error('--cache-from and --cache-to are for base: a part loads the image')
  return { part, args, ...files }
}

// The base image's build with the dependencies' layers kept between runs:
// BuildKit in a container of its own (the docker-container driver can read
// and write a layer cache), pinned as in deploy/tool-images.Dockerfile.
export const CACHE_BUILDER = 'stayarr-ci-base'
export const BUILDKIT_IMAGE = 'moby/buildkit:v0.35.1@sha256:baf6138eb8c37644800c7c913fba051e840ebb9ba13eaf92d92ef9a1712d0b4c'

/**
 * buildx's arguments for the cached build: the deps stage from (and, given
 * cacheTo, to) the cache folder, then base, from the same builder, written
 * straight to a file docker load reads. Only deps is cached: base's layers
 * are the checkout, new every commit.
 */
export function cachedBuildArgs({ image, file, cacheFrom = '', cacheTo = '', context = [] }) {
  const common = ['buildx', 'build', '--builder', CACHE_BUILDER, ...context, '-f', 'deploy/ci.Dockerfile', '--progress=plain']
  const from = cacheFrom ? ['--cache-from', `type=local,src=${cacheFrom}`] : []
  const to = cacheTo ? ['--cache-to', `type=local,dest=${cacheTo},mode=min`] : []
  return {
    deps: [...common, '--target', 'deps', ...from, ...to, '--output', 'type=cacheonly', '.'],
    base: [...common, '--target', 'base', ...from, '-t', image, '--output', `type=docker,dest=${file}`, '.'],
  }
}

/** The base image's tag for a commit: the same in every job of a run. */
export function baseImage(sha) {
  return `stayarrwhile-ci-base:${sha.toLowerCase()}`
}

/** docker's arguments to save the base image to a file, and to load it back. */
export function saveArgs(image, file) {
  return ['save', '-o', file, image]
}

export function loadArgs(file) {
  return ['load', '-q', '-i', file]
}

/** Builds deploy/ci.Dockerfile's base stage as `image`; exits if it doesn't build. */
function buildBase(image) {
  const build = spawnSync('docker', ['build', ...gitContextArgs(ROOT), '-f', 'deploy/ci.Dockerfile', '--target', 'base', '--progress=plain', '-t', image, '.'], {
    cwd: ROOT,
    stdio: 'inherit',
  })
  if (build.status !== 0) {
    console.error(`✕ full-part: the base image didn't build (exit ${build.status})`)
    process.exit(1)
  }
}

function summary(lines) {
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, [...lines, ''].join('\n'))
}

/** base --save: builds the base image once, and saves it for the parts. */
async function saveBase(image, file, { cacheFrom = '', cacheTo = '' } = {}) {
  const cached = Boolean(cacheFrom || cacheTo)
  console.log(`full-part: the base image, saved to ${file}${cached ? " (the dependencies' layers from and to the cache)" : ''}`)
  mkdirSync(dirname(file), { recursive: true })
  const t0 = Date.now()
  let saveMs = 0
  let cache = 'not used'
  if (cached) {
    const usable = Boolean(cacheFrom) && existsSync(join(cacheFrom, 'index.json'))
    cache = usable ? 'restored' : 'none yet'
    quiet('docker', ['buildx', 'rm', CACHE_BUILDER])
    const made = spawnSync('docker', ['buildx', 'create', '--name', CACHE_BUILDER, '--driver', 'docker-container', '--driver-opt', `image=${BUILDKIT_IMAGE}`, '--bootstrap'], { cwd: ROOT, stdio: 'inherit' })
    if (made.status !== 0) {
      console.error(`✕ full-part: couldn't start BuildKit for the cached build (exit ${made.status})`)
      process.exit(1)
    }
    try {
      const args = cachedBuildArgs({ image, file, cacheFrom: usable ? cacheFrom : '', cacheTo, context: gitContextArgs(ROOT) })
      for (const [what, a] of [['the dependencies', args.deps], ['the base image', args.base]]) {
        const r = spawnSync('docker', a, { cwd: ROOT, stdio: 'inherit' })
        if (r.status !== 0) {
          console.error(`✕ full-part: ${what} didn't build (exit ${r.status})`)
          process.exit(1)
        }
      }
    } finally {
      quiet('docker', ['buildx', 'rm', CACHE_BUILDER])
    }
  } else {
    buildBase(image)
    const t1 = Date.now()
    const code = spawnSync('docker', saveArgs(image, file), { cwd: ROOT, stdio: 'inherit' }).status ?? 1
    saveMs = Date.now() - t1
    if (code !== 0) {
      console.error(`✕ full-part: the base image didn't save to ${file} (exit ${code})`)
      process.exit(1)
    }
  }
  const row = { part: 'base', cache, build: minutes(Date.now() - t0 - saveMs), save: minutes(saveMs), file: gb(statSync(file).size) }
  console.log(`full-part: ${JSON.stringify(row)}`)
  summary([
    '### Full, the base image: ● built',
    '',
    "| Dependencies' cache | Build | Save | File |",
    '|---|---|---|---|',
    `| ${row.cache} | ${row.build} | ${row.save} | ${row.file} |`,
  ])
}

/** --load: the base image from the file "Full, the base image" saved; exits if it isn't there after. */
async function loadBase(image, file) {
  const code = spawnSync('docker', loadArgs(file), { cwd: ROOT, stdio: 'inherit' }).status ?? 1
  rmSync(file, { force: true }) // the room is the part's now
  if (code !== 0 || !quiet('docker', ['image', 'inspect', '-f', '{{.Id}}', image])) {
    console.error(`✕ full-part: the base image ${image} didn't load from ${file} (exit ${code})`)
    process.exit(1)
  }
}

async function main() {
  const argv = process.argv.slice(2)
  if (argv[0] === 'e2e-files') {
    const [shard, of] = shardArgs(argv.slice(1))
    const lanes = await import(pathToFileURL(join(ROOT, 'web', 'e2e', 'lanes.ts')).href)
    const specs = readdirSync(join(ROOT, 'web', 'e2e'))
      .filter((f) => f.endsWith('.spec.ts'))
      .sort()
    console.log(shardFiles(lanes, specs, shard, of))
    return
  }

  const { part, args, save, load, out, cacheFrom, cacheTo } = parseArgs(argv)
  const sha = process.env.GITHUB_SHA || quiet('git', ['rev-parse', 'HEAD']) || 'local'
  const image = baseImage(sha)
  if (part === 'base') return saveBase(image, save, { cacheFrom, cacheTo })

  const { env, script: command } = partCommand(part, args, { out: Boolean(out) })
  const owner = out && typeof process.getuid === 'function' ? `${process.getuid()}:${process.getgid()}` : ''
  const script = handBack(command, owner)
  const label = [part, ...args].join(' ')
  const name = `stayarr-full-${process.env.GITHUB_RUN_ID ?? 'local'}-${process.env.GITHUB_JOB ?? part}-${process.pid}`
  const emulate = process.env.RUNNER_ENVIRONMENT !== 'github-hosted'
  // Docker's images and containers live on / on GitHub's Linux runners.
  const startDisk = usedOn('/')

  console.log(`full-part: ${label}${emulate ? ` (as a hosted runner: ${HOSTED.cpus} CPUs, ${HOSTED.memory} memory)` : ''}`)
  const t0 = Date.now()
  if (load) await loadBase(image, load)
  else buildBase(image)
  const baseMs = Date.now() - t0
  const imageBytes = Number(quiet('docker', ['image', 'inspect', '-f', '{{.Size}}', image])) || 0
  const afterBuildDisk = usedOn('/')

  const peak = { layer: 0, memory: 0, disk: afterBuildDisk }
  const take = () => {
    const s = sample(name)
    peak.layer = Math.max(peak.layer, s.layer)
    peak.memory = Math.max(peak.memory, s.memory)
    peak.disk = Math.max(peak.disk, usedOn('/'))
  }
  const t1 = Date.now()
  const child = spawn('docker', runArgs({ name, image, env, script, emulate, out }), { cwd: ROOT, stdio: 'inherit' })
  const timer = setInterval(take, 30_000)
  const code = await new Promise((resolve) => child.on('close', (c) => resolve(c ?? 1)))
  clearInterval(timer)
  const runMs = Date.now() - t1
  take()
  quiet('docker', ['rm', '-f', name])
  quiet('docker', ['image', 'rm', image])

  const row = {
    part: label,
    runner: emulate ? `self-hosted, as hosted (${HOSTED.cpus} CPUs, ${HOSTED.memory})` : 'GitHub-hosted',
    base: `${load ? 'loaded' : 'built'} in ${minutes(baseMs)}`,
    run: minutes(runMs),
    image: gb(imageBytes),
    layerPeak: gb(peak.layer),
    memoryPeak: gb(peak.memory),
    diskUsedPeak: startDisk ? gb(peak.disk - startDisk) : 'n/a (not a Linux host)',
    passed: code === 0,
  }
  console.log(`full-part: ${JSON.stringify(row)}`)
  summary([
    `### Full, ${label}: ${code === 0 ? '● passed' : `✕ failed (exit ${code})`}`,
    '',
    '| Runner | Base image | Run | Base image size | Container layer, peak | Memory, peak | Disk used by the job, peak |',
    '|---|---|---|---|---|---|---|',
    `| ${row.runner} | ${row.base} | ${row.run} | ${row.image} | ${row.layerPeak} | ${row.memoryPeak} | ${row.diskUsedPeak} |`,
  ])
  process.exit(code)
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main().catch((err) => {
    console.error(`✕ full-part: ${err.message}`)
    process.exit(2)
  })
}
