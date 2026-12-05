// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { test } from 'node:test'
import {
  BINARY_LIMIT,
  baseImage,
  gb,
  loadPipe,
  minutes,
  parseArgs,
  parseSize,
  partCommand,
  pipe,
  runArgs,
  savePipe,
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
  assert.throws(() => partCommand('lint'), /unknown part/)
})

test('the base image is built once and saved, and a part loads it instead of building', () => {
  assert.deepEqual(parseArgs(['base', '--save', '/tmp/b/base.tar.zst']), {
    part: 'base',
    args: [],
    save: '/tmp/b/base.tar.zst',
    load: '',
  })
  // The workflow passes a part's args as one quoted word, and --load after them.
  assert.deepEqual(parseArgs(['race', 'app0 app1', '--load', 'b.tar.zst']), {
    part: 'race',
    args: ['app0 app1'],
    save: '',
    load: 'b.tar.zst',
  })
  assert.deepEqual(parseArgs(['e2e', '2/4']), { part: 'e2e', args: ['2/4'], save: '', load: '' })
  assert.throws(() => parseArgs(['base']), /base needs --save/)
  assert.throws(() => parseArgs(['base', '--save', 'a', '--load', 'b']), /--load is for a part/)
  assert.throws(() => parseArgs(['race', 'rest', '--save', 'a']), /--save is for base/)
  assert.throws(() => parseArgs(['race', 'rest', '--load']), /--load needs a file/)
  assert.throws(() => parseArgs(['race', 'rest', '--load', '--save']), /--load needs a file/)

  // Every job of a run names the same image, so the loaded one is the one a part runs.
  assert.equal(baseImage('ABC123'), 'stayarrwhile-ci-base:abc123')
  const image = baseImage('abc123')
  assert.deepEqual(savePipe(image, 'b.tar.zst'), [
    ['docker', ['save', image]],
    ['zstd', ['-T0', '-3', '-q', '-f', '-o', 'b.tar.zst']],
  ])
  assert.deepEqual(loadPipe('b.tar.zst'), [
    ['zstd', ['-dc', '-q', 'b.tar.zst']],
    ['docker', ['load', '-q']],
  ])
})

test('the pipe passes every byte, and fails when either end fails', async () => {
  const node = process.execPath
  const send = ['-e', "process.stdout.write('x'.repeat(4e6))"]
  const count = ['-e', "let n = 0; process.stdin.on('data', (d) => (n += d.length)).on('end', () => process.exit(n === 4e6 ? 0 : 3))"]
  assert.equal(await pipe([node, send], [node, count]), 0)
  assert.equal(await pipe([node, ['-e', 'process.exit(5)']], [node, ['-e', 'process.stdin.resume()']]), 5)
  assert.equal(await pipe([node, send], [node, ['-e', 'process.exit(4)']]), 4)
  assert.equal(await pipe(['stayarr-no-such-command', []], [node, ['-e', 'process.stdin.resume()']]), 127)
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
