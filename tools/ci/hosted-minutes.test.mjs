// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// A fake Actions API: no network.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { jobMinutes, listSince, MAX_JOB_REQUESTS, tally, update } from './hosted-minutes.mjs'

const NOW = Date.parse('2026-12-03T12:00:00Z')
const DAY = 24 * 60 * 60 * 1000
const iso = (ms) => new Date(ms).toISOString()
const job = (secs, { hosted = true, ran = true } = {}) => ({
  labels: hosted ? ['ubuntu-latest'] : ['self-hosted', 'stayarrwhile'],
  runner_name: ran ? (hosted ? 'GitHub Actions 12' : 'stayarrwhile-build-pc') : null,
  started_at: iso(NOW - secs * 1000),
  completed_at: iso(NOW),
})

test('hosted jobs that ran count, each rounded up to a whole minute', () => {
  assert.equal(jobMinutes([job(5), job(61), job(300)]), 1 + 2 + 5)
  assert.equal(jobMinutes([job(900, { hosted: false })]), 0, 'the build PC is free')
  assert.equal(jobMinutes([job(30, { ran: false })]), 0, "a job that never started isn't billed")
  assert.equal(jobMinutes([{ ...job(0) }]), 0)
})

test('runs are listed from the window, or from two days before the last look', () => {
  assert.equal(listSince({ runs: {} }, NOW, 30), NOW - 30 * DAY)
  assert.equal(listSince({ checkedAt: iso(NOW - DAY), runs: {} }, NOW, 30), NOW - 3 * DAY)
  assert.equal(listSince({ checkedAt: iso(NOW - 40 * DAY), runs: {} }, NOW, 30), NOW - 30 * DAY)
})

test('the tally keeps only the window', () => {
  const memo = { runs: { 1: { created: iso(NOW - 31 * DAY), minutes: 50 }, 2: { created: iso(NOW - 2 * DAY), minutes: 7 } } }
  assert.deepEqual(tally(memo, NOW, 30), { runs: { 2: memo.runs[2] }, minutes: 7 })
})

function fakeApi(runs, jobsByRun, { rate = 900 } = {}) {
  const calls = []
  const api = async (path) => {
    calls.push(path)
    const headers = { 'x-ratelimit-remaining': String(rate) }
    let m
    if ((m = /^\/actions\/runs\?per_page=100&page=(\d+)/.exec(path))) {
      const page = Number(m[1])
      return { status: 200, headers, body: { workflow_runs: runs.slice((page - 1) * 100, page * 100) } }
    }
    if ((m = /^\/actions\/runs\/(\d+)\/jobs/.exec(path))) return { status: 200, headers, body: { jobs: jobsByRun[m[1]] ?? [] } }
    return { status: 404, headers, body: null }
  }
  return { api, calls }
}
const run = (id, daysAgo, { status = 'completed', attempt = 1 } = {}) => ({ id, created_at: iso(NOW - daysAgo * DAY), status, run_attempt: attempt })

test('a fresh count asks about every finished run but the current one', async () => {
  const runs = [run(10, 1), run(11, 2), run(12, 0, { status: 'in_progress' }), run(13, 0)]
  const { api, calls } = fakeApi(runs, { 10: [job(250), job(900, { hosted: false })], 11: [job(30)] })
  const r = await update({ runs: {} }, { api, now: NOW, days: 30, currentRunId: 13 })
  assert.equal(r.minutes, 5 + 1)
  assert.equal(r.complete, true)
  assert.equal(calls.length, 1 + 2)
  assert.equal(r.memo.checkedAt, iso(NOW))
})

test('a memo means only new runs, and re-run attempts, are asked about', async () => {
  const memo = { checkedAt: iso(NOW - DAY), runs: { 10: { created: iso(NOW - DAY), attempt: 1, minutes: 5 }, 11: { created: iso(NOW - 2 * DAY), attempt: 1, minutes: 1 } } }
  const runs = [run(10, 1), run(11, 2, { attempt: 2 }), run(14, 0)]
  const { api, calls } = fakeApi(runs, { 11: [job(30), job(100)], 14: [job(170)] })
  const r = await update(memo, { api, now: NOW, days: 30 })
  assert.equal(calls.length, 1 + 2, calls.join('\n'))
  assert.equal(r.minutes, 5 + (1 + 2) + 3)
})

test('a long backlog is counted over several runs, and says it is incomplete', async () => {
  const runs = Array.from({ length: MAX_JOB_REQUESTS + 20 }, (_, i) => run(1000 + i, 1))
  const { api } = fakeApi(runs, {})
  const r = await update({ runs: {} }, { api, now: NOW, days: 30 })
  assert.equal(r.complete, false)
  assert.equal(r.memo.checkedAt, undefined, 'the next run starts from the same place')
  assert.equal(Object.keys(r.memo.runs).length, MAX_JOB_REQUESTS)
  const again = await update(r.memo, { api, now: NOW, days: 30 })
  assert.equal(again.complete, true)
  assert.equal(Object.keys(again.memo.runs).length, MAX_JOB_REQUESTS + 20)
})

test('it stops asking when the hour’s API budget runs low', async () => {
  const { api, calls } = fakeApi([run(1, 1), run(2, 1)], {}, { rate: 150 })
  const r = await update({ runs: {} }, { api, now: NOW, days: 30 })
  assert.equal(r.complete, false)
  assert.equal(calls.length, 1)
})

test('an API error is an error, not zero minutes', async () => {
  const api = async () => ({ status: 403, headers: {}, body: null })
  await assert.rejects(update({ runs: {} }, { api, now: NOW, days: 30 }), /HTTP 403/)
})
