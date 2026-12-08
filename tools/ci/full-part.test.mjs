// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { test } from 'node:test'
import {
  BINARY_LIMIT,
  baseImage,
  BUILDKIT_IMAGE,
  cachedBuildArgs,
  gb,
  loadArgs,
  minutes,
  parseArgs,
  parseSize,
  partCommand,
  runArgs,
  saveArgs,
  shardFiles,
} from './full-part.mjs'

const lanes = await import(new URL('../../web/e2e/lanes.ts', import.meta.url).href)
const specs = readdirSync(new URL('../../web/e2e/', import.meta.url))
  .filter((f) => f.endsWith('.spec.ts'))
  .sort()

test('the e2e shares cover every spec once, groups together, whatever the count', () => {
  const rest = specs.filter((f) => !lanes.foundation.includes(f))
  for (let of = 1; of <= 6; of++) {
    const seen = []
    for (let shard = 1; shard <= of; shard++) {
      const files = shardFiles(lanes, specs, shard, of)
      if (files === 'foundation') continue
      const list = files.split(',')
      for (const f of list) assert.ok(!lanes.foundation.includes(f), `${f} is the foundation's`)
      // A share holds each group it touches whole (E2E_ONLY adds the rest anyway).
      assert.deepEqual(lanes.withGroups(list).sort(), [...list].sort(), `share ${shard} of ${of} splits a group`)
      seen.push(...list)
    }
    assert.deepEqual([...seen].sort(), [...rest].sort(), `${of} shares`)
  }
})

test('an empty share runs the foundation alone, never everything', () => {
  const few = [...lanes.foundation, 'v031.spec.ts']
  assert.equal(shardFiles(lanes, few, 1, 3), 'v031.spec.ts')
  assert.equal(shardFiles(lanes, few, 2, 3), 'foundation')
  assert.equal(shardFiles(lanes, few, 3, 3), 'foundation')
})

test('each part runs what the full target runs', () => {
  assert.deepEqual(partCommand('race', ['rest twice']).env, { RACE_ONLY: 'rest twice' })
  assert.match(partCommand('race', ['app0']).script, /deploy\/ci-race\.sh/)
  assert.throws(() => partCommand('race', ['']), /needs its parts/)
  const e2e = partCommand('e2e', ['2/4'])
  assert.deepEqual(e2e.env, { E2E_LANES: '1' })
  assert.ok(e2e.script.includes('e2e-files 2/4'))
  assert.match(e2e.script, /make build/)
  assert.match(e2e.script, new RegExp(`-lt ${BINARY_LIMIT}`))
  assert.match(e2e.script, /E2E_ONLY="\$files" npm --prefix web run e2e/)
  assert.throws(() => partCommand('e2e', ['5/4']), /1 ≤ i ≤ n/)
  assert.throws(() => partCommand('e2e', ['0/4']), /1 ≤ i ≤ n/)
  assert.throws(() => partCommand('e2e', ['2', '4']), /1 ≤ i ≤ n/)
  const sec = partCommand('security')
  assert.match(sec.script, /ci-versions\.sh/)
  assert.match(sec.script, /ci-security\.sh/)
  assert.throws(() => partCommand('nonsense'), /unknown part/)
})

test('the base image is built once and saved, and a part loads it instead of building', () => {
  assert.deepEqual(parseArgs(['base', '--save', '/tmp/b/base.tar']), {
    part: 'base',
    args: [],
    save: '/tmp/b/base.tar',
    load: '',
    cacheFrom: '',
    cacheTo: '',
    out: '',
  })
  // The workflow passes a part's args as one quoted word, and --load after them.
  assert.deepEqual(parseArgs(['race', 'app0 app1', '--load', 'b.tar']), {
    part: 'race',
    args: ['app0 app1'],
    save: '',
    load: 'b.tar',
    cacheFrom: '',
    cacheTo: '',
    out: '',
  })
  assert.deepEqual(parseArgs(['e2e', '2/4']), { part: 'e2e', args: ['2/4'], save: '', load: '', cacheFrom: '', cacheTo: '', out: '' })
  assert.throws(() => parseArgs(['base']), /base needs --save/)
  assert.throws(() => parseArgs(['base', '--save', 'a', '--load', 'b']), /--load is for a part/)
  assert.throws(() => parseArgs(['race', 'rest', '--save', 'a']), /--save is for base/)
  assert.throws(() => parseArgs(['race', 'rest', '--load']), /--load needs a file/)
  assert.throws(() => parseArgs(['race', 'rest', '--load', '--save']), /--load needs a file/)

  // Every job of a run names the same image, so the loaded one is the one a part runs.
  assert.equal(baseImage('ABC123'), 'stayarrwhile-ci-base:abc123')
  const image = baseImage('abc123')
  // docker save's own tar: the containerd image store keeps the layers compressed already.
  assert.deepEqual(saveArgs(image, 'b.tar'), ['save', '-o', 'b.tar', image])
  assert.deepEqual(loadArgs('b.tar'), ['load', '-q', '-i', 'b.tar'])
})

test('the workflow builds the base image once for the hosted parts, and they load it', () => {
  const wf = readFileSync(new URL('../../.github/workflows/ci.yml', import.meta.url), 'utf8').replaceAll('\r\n', '\n')
  const job = (id) => {
    const start = wf.indexOf(`\n  ${id}:\n`)
    assert.ok(start >= 0, `ci.yml has a ${id} job`)
    const next = wf.slice(start + 1).search(/\n {2}[a-z][a-z0-9-]*:\n/)
    return next < 0 ? wf.slice(start) : wf.slice(start, start + 1 + next)
  }
  const base = job('full-base')
  assert.match(base, /runs-on: ubuntu-latest/)
  assert.match(base, /full-part\.mjs base --save/)
  assert.match(base, /actions\/upload-artifact@/)
  assert.match(base, /retention-days: 1/)
  const parts = job('full-part')
  assert.match(parts, /needs: \[quick, quick-pc, full-base\]/)
  assert.match(parts, /needs\.full-base\.result == 'success'/)
  assert.match(parts, /actions\/download-artifact@/)
  assert.match(parts, /--load /)
  assert.match(job('full-split'), /full-base/)
})

test('on the build PC the container gets a hosted runner\'s CPUs and memory', () => {
  const base = { name: 'n', image: 'i:1', env: { A: 'b c' }, script: 'echo hi' }
  const pc = runArgs({ ...base, emulate: true })
  assert.deepEqual(pc.slice(pc.indexOf('--cpus'), pc.indexOf('--cpus') + 6), ['--cpus', '4', '--memory', '16g', '--memory-swap', '16g'])
  assert.deepEqual(pc.slice(-5), ['--entrypoint', 'sh', 'i:1', '-c', 'echo hi'])
  assert.ok(pc.includes('A=b c'))
  const hosted = runArgs({ ...base, emulate: false })
  assert.ok(!hosted.includes('--cpus'))
})

test("docker's sizes and the report's units", () => {
  assert.equal(parseSize('0B'), 0)
  assert.equal(parseSize('12.5kB (virtual 9GB)'), 12500)
  assert.equal(parseSize('512MB'), 512e6)
  assert.equal(parseSize('1.5GB'), 1.5e9)
  assert.equal(parseSize('1GiB / 15.6GiB'), 1024 ** 3)
  assert.equal(parseSize('garbage'), 0)
  assert.equal(gb(1.26e9), '1.3 GB')
  assert.equal(minutes(125_400), '2 min 05 s')
})

test("the base image's dependencies come from the cache, and only they go back to it", () => {
  assert.deepEqual(parseArgs(['base', '--save', 'b.tar', '--cache-from', 'c', '--cache-to', 'n']), {
    part: 'base',
    args: [],
    save: 'b.tar',
    load: '',
    out: '',
    cacheFrom: 'c',
    cacheTo: 'n',
  })
  assert.throws(() => parseArgs(['race', 'rest', '--cache-from', 'c']), /are for base/)
  assert.throws(() => parseArgs(['base', '--save', 'b.tar', '--cache-to']), /--cache-to needs a folder/)
  const a = cachedBuildArgs({ image: 'img', file: 'b.tar', cacheFrom: 'c', cacheTo: 'n' })
  // deps: from the cache and back to it, nothing exported.
  assert.deepEqual(a.deps.slice(a.deps.indexOf('--target')), ['--target', 'deps', '--cache-from', 'type=local,src=c', '--cache-to', 'type=local,dest=n,mode=min', '--output', 'type=cacheonly', '.'])
  // base: from the cache only (its layers are the checkout), straight to a file docker load reads.
  assert.deepEqual(a.base.slice(a.base.indexOf('--target')), ['--target', 'base', '--cache-from', 'type=local,src=c', '-t', 'img', '--output', 'type=docker,dest=b.tar', '.'])
  assert.ok(!a.base.includes('--cache-to'))
  // No cache to write: nothing is written.
  assert.ok(!cachedBuildArgs({ image: 'img', file: 'b.tar', cacheFrom: 'c' }).deps.includes('--cache-to'))
  assert.match(BUILDKIT_IMAGE, /^moby\/buildkit:[^@]+@sha256:[0-9a-f]{64}$/)
  // deploy/ci.Dockerfile: deps holds the dependencies, base adds the checkout.
  const df = readFileSync(new URL('../../deploy/ci.Dockerfile', import.meta.url), 'utf8').replaceAll('\r\n', '\n')
  const deps = df.slice(df.indexOf(' AS deps\n'), df.indexOf('FROM deps AS base'))
  assert.ok(deps.length > 0 && !/^COPY \. \./m.test(deps), 'deps copies only the files that name dependencies')
  assert.match(df, /^FROM deps AS base\nCOPY \. \.$/m)
})

test("only main's pushes and manual runs write the dependencies' cache: a pull request or a merge group only reads it", () => {
  const ci = readFileSync(new URL('../../.github/workflows/ci.yml', import.meta.url), 'utf8').replaceAll('\r\n', '\n')
  const start = ci.indexOf('\n  full-base:\n')
  const base = ci.slice(start, ci.indexOf('\n  full-windows:\n'))
  const trusted = "(github.event_name == 'push' && github.ref == 'refs/heads/main' || github.event_name == 'workflow_dispatch')"
  // Every save of the cache, and the build's own --cache-to, under that condition.
  const saves = [...base.matchAll(/\n {6}- name: [^\n]+\n {8}if: ([^\n]+)\n {8}uses: actions\/cache\/save@/g)].map((m) => m[1])
  assert.equal(saves.length, 1)
  for (const cond of saves) assert.ok(cond.includes(trusted), cond)
  assert.ok(/\n {10}WRITE: \$\{\{ [^\n]*\(github\.event_name == 'push' && github\.ref == 'refs\/heads\/main' \|\| github\.event_name == 'workflow_dispatch'\) && 'true' \|\| '' \}\}\n/.test(base))
  assert.match(base, /\$\{WRITE:\+--cache-to "\$DEPS-new"\}/)
  // No other job in ci.yml writes it.
  const elsewhere = ci.slice(0, start) + ci.slice(start + base.length)
  assert.doesNotMatch(elsewhere, /ci-deps-|--cache-to/)
  // A save can't be steered by the event's own text: no pull request or merge group field in either condition.
  assert.doesNotMatch(saves.join(' '), /pull_request|merge_group|head_ref|github\.event\./)
})
