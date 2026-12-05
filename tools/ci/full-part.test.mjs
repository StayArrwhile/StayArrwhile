// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
import assert from 'node:assert/strict'
import { readdirSync } from 'node:fs'
import { test } from 'node:test'
import { BINARY_LIMIT, gb, minutes, parseSize, partCommand, runArgs, shardFiles } from './full-part.mjs'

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
