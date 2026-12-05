#!/usr/bin/env node
// The hosted minutes this repo used in the last 30 days (field notes F35,
// the minutes fallback): QUICK_RUNNER=auto moves the Quick tier to the build
// PC at about 1,700 of the free 2,000 a month, before GitHub stops the jobs.
//
//   node tools/ci/hosted-minutes.mjs --memo <file> [--threshold 1700] [--days 30]
//
// Counted as GitHub bills them: each job on a GitHub-hosted runner, rounded
// up to whole minutes; the build PC's jobs are free and left out. Read from
// the Actions API with the job's GITHUB_TOKEN (actions: read), which allows
// 1,000 requests an hour for the repo, so the per-run counts are kept in a
// memo (the workflow keeps it in the actions cache) and only new runs are
// asked about: usually one request for the run list and one per new run.
//
// Writes over=true|false and minutes=<n> to $GITHUB_OUTPUT. It never fails
// the job: on any trouble it says so and answers over=false (stay hosted;
// the automatic fallback still catches a run that can't start).
//
// It counts this repository only. GitHub's free minutes are the account's,
// shared by all its private repos, and reset each billing month.
import { appendFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname } from 'node:path'
import { pathToFileURL } from 'node:url'

const DAY = 24 * 60 * 60 * 1000
export const MAX_JOB_REQUESTS = 150 // per run of this script
export const MIN_RATE_LEFT = 200 // leave the rest of the hour's budget to everything else

/** Billed minutes of a run's jobs: hosted jobs that ran, each rounded up. */
export function jobMinutes(jobs) {
  let total = 0
  for (const j of jobs) {
    const labels = (j.labels ?? []).map((l) => String(l).toLowerCase())
    if (labels.includes('self-hosted')) continue
    if (!j.runner_name || !j.started_at || !j.completed_at) continue
    const ms = Date.parse(j.completed_at) - Date.parse(j.started_at)
    if (ms > 0) total += Math.ceil(ms / 60000)
  }
  return total
}

/** Where to start listing runs: the window's start, or a little before the last look. */
export function listSince(memo, now, days) {
  const windowStart = now - days * DAY
  if (!memo.checkedAt) return windowStart
  // Runs created before the last look may have finished after it: two days
  // covers a run's longest life (24 h queued, then its timeout).
  return Math.max(windowStart, Date.parse(memo.checkedAt) - 2 * DAY)
}

/** The memo's runs inside the window, and their total. */
export function tally(memo, now, days) {
  const windowStart = now - days * DAY
  const runs = {}
  let minutes = 0
  for (const [id, r] of Object.entries(memo.runs ?? {})) {
    if (Date.parse(r.created) < windowStart) continue
    runs[id] = r
    minutes += r.minutes
  }
  return { runs, minutes }
}

/**
 * Brings the memo up to date. `api(path)` resolves to { status, headers, body }.
 * Returns { memo, minutes, complete, requests }.
 */
export async function update(memo, { api, now, days, currentRunId }) {
  const next = { checkedAt: memo.checkedAt, runs: { ...(memo.runs ?? {}) } }
  const since = new Date(listSince(memo, now, days)).toISOString().replace(/\.\d{3}Z$/, 'Z')
  let requests = 0
  let complete = true
  let rateLeft = Infinity
  const get = async (path) => {
    requests++
    const r = await api(path)
    const left = Number(r.headers?.['x-ratelimit-remaining'])
    if (Number.isFinite(left)) rateLeft = left
    if (r.status !== 200) throw new Error(`GET ${path}: HTTP ${r.status}`)
    return r.body
  }

  const toAsk = []
  for (let page = 1; page <= 10; page++) {
    const body = await get(`/actions/runs?per_page=100&page=${page}&created=${encodeURIComponent('>=' + since)}`)
    const runs = body.workflow_runs ?? []
    for (const run of runs) {
      if (String(run.id) === String(currentRunId) || run.status !== 'completed') continue
      const known = next.runs[run.id]
      // A re-run (a new attempt) bills again: ask again.
      if (known && known.attempt === (run.run_attempt ?? 1)) continue
      toAsk.push(run)
    }
    if (runs.length < 100) break
    if (page === 10) complete = false
  }

  let asked = 0
  for (const run of toAsk) {
    if (asked >= MAX_JOB_REQUESTS || rateLeft < MIN_RATE_LEFT) {
      complete = false
      break
    }
    asked++
    const jobs = []
    for (let page = 1; page <= 5; page++) {
      const body = await get(`/actions/runs/${run.id}/jobs?filter=all&per_page=100&page=${page}`)
      jobs.push(...(body.jobs ?? []))
      if ((body.jobs ?? []).length < 100) break
    }
    next.runs[run.id] = { created: run.created_at, attempt: run.run_attempt ?? 1, minutes: jobMinutes(jobs) }
  }

  if (complete) next.checkedAt = new Date(now).toISOString()
  const { runs, minutes } = tally(next, now, days)
  next.runs = runs
  return { memo: next, minutes, complete, requests }
}

function githubApi(token, repo, base = 'https://api.github.com') {
  return async (path) => {
    const res = await fetch(`${base}/repos/${repo}${path}`, {
      headers: { authorization: `Bearer ${token}`, accept: 'application/vnd.github+json', 'x-github-api-version': '2022-11-28', 'user-agent': 'stayarrwhile-ci' },
    })
    const headers = Object.fromEntries(res.headers.entries())
    return { status: res.status, headers, body: res.status === 200 ? await res.json() : null }
  }
}

async function main() {
  const args = process.argv.slice(2)
  const opt = (name, dflt) => {
    const i = args.indexOf(name)
    return i >= 0 ? args[i + 1] : dflt
  }
  const memoFile = opt('--memo', '.ci-minutes/memo.json')
  const threshold = Number(opt('--threshold', '1700'))
  const days = Number(opt('--days', '30'))
  const out = (k, v) => process.env.GITHUB_OUTPUT && appendFileSync(process.env.GITHUB_OUTPUT, `${k}=${v}\n`)
  const summary = (text) => process.env.GITHUB_STEP_SUMMARY && appendFileSync(process.env.GITHUB_STEP_SUMMARY, text + '\n')

  let memo = { runs: {} }
  try {
    if (existsSync(memoFile)) memo = JSON.parse(readFileSync(memoFile, 'utf8'))
  } catch {
    console.log(`The memo ${memoFile} couldn't be read; starting again.`)
  }
  try {
    const r = await update(memo, {
      api: githubApi(process.env.GITHUB_TOKEN, process.env.GITHUB_REPOSITORY, process.env.GITHUB_API_URL),
      now: Date.now(),
      days,
      currentRunId: process.env.GITHUB_RUN_ID,
    })
    mkdirSync(dirname(memoFile), { recursive: true })
    writeFileSync(memoFile, JSON.stringify(r.memo))
    const over = r.complete && r.minutes >= threshold
    const line =
      `Hosted minutes in the last ${days} days: ${r.minutes} of the ${threshold} at which Quick moves to the build PC` +
      ` (${Object.keys(r.memo.runs).length} runs, ${r.requests} API requests${r.complete ? '' : '; not every run counted yet, so Quick stays hosted this time'}).`
    console.log(line)
    summary(line)
    if (over) summary('Quick runs on the build PC this time (QUICK_RUNNER=auto).')
    out('over', over ? 'true' : 'false')
    out('minutes', r.minutes)
  } catch (err) {
    console.log(`::warning::The hosted-minutes count failed (${err.message}); Quick stays on GitHub's runners.`)
    out('over', 'false')
  }
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) await main()
