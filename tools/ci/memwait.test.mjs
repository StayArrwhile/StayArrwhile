import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readSamples, summary, totalCommitMB, waitForCommit } from './memwait.mjs'

const csv = [
  '# total_commit_mb=42906',
  'utc,free_ram_mb,free_commit_mb,vmmem_ws_mb,lock_owner',
  '16:06:56,13421,9697,4606,preflight (tools/preflight.mjs, pid 31976) 2026-12-03T16:06:05.586Z',
  '16:07:06,12011,8396,4610,preflight (tools/preflight.mjs, pid 31976) 2026-12-03T16:06:05.586Z',
  '16:07:16,15020,11020,2100,',
  '',
].join('\n')

test('the memlog CSV: its rows, its total, and the lowest free commit', () => {
  const s = readSamples(csv)
  assert.equal(s.length, 3)
  assert.deepEqual(s[0], { utc: '16:06:56', freeRamMB: 13421, freeCommitMB: 9697, vmmemMB: 4606, owner: 'preflight (tools/preflight.mjs, pid 31976) 2026-12-03T16:06:05.586Z' })
  assert.equal(s[2].owner, '')
  assert.equal(totalCommitMB(csv), 42906)
  assert.equal(summary(csv), 'free commit fell to 8.2 GB of 41.9 GB at 16:07:06 UTC (3 samples, every 10 s)')
  assert.equal(summary('utc,free_ram_mb,free_commit_mb,vmmem_ws_mb,lock_owner\n'), '')
})

test('the wait: says why it waits, and goes ahead once enough commit is free', async () => {
  let now = 0
  const frees = [6000, 7000, 9000, 12500] // MB, one per poll
  const log = []
  const r = await waitForCommit({
    sample: () => frees[Math.min(now / 10000, frees.length - 1)],
    needMB: 10 * 1024,
    pollMs: 10_000,
    sayEveryMs: 60_000,
    log: (s) => log.push(s),
    sleep: async (ms) => {
      now += ms
    },
    clock: () => now,
  })
  assert.deepEqual(r, { waited: 30_000, ok: true })
  assert.match(log[0], /^memory: waiting for 10\.0 GB of commit to be free \(5\.9 GB now/)
  assert.match(log.at(-1), /^memory: 12\.2 GB of commit free now; going ahead$/)
})

test('the wait: nothing known (no sampler, not Windows) or enough already: no wait, no word', async () => {
  const log = []
  for (const sample of [() => null, () => 20_000]) {
    const r = await waitForCommit({ sample, needMB: 10 * 1024, log: (s) => log.push(s), sleep: async () => assert.fail('slept'), clock: () => 0 })
    assert.deepEqual(r, { waited: 0, ok: true })
  }
  assert.deepEqual(log, [])
})

test('the wait: gives up after its limit, says so, and the run goes ahead', async () => {
  let now = 0
  const log = []
  const r = await waitForCommit({
    sample: () => 5000,
    needMB: 10 * 1024,
    maxWaitMs: 5 * 60 * 1000,
    pollMs: 10_000,
    log: (s) => log.push(s),
    sleep: async (ms) => {
      now += ms
    },
    clock: () => now,
  })
  assert.equal(r.ok, false)
  assert.equal(r.waited, 5 * 60 * 1000)
  assert.match(log.at(-1), /only 4\.9 GB of commit free after 5 minutes \(10\.0 GB wanted\); going ahead anyway/)
})
