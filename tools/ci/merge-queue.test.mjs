// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// main's merge queue: ci.yml checks every merge group on GitHub's runners
// under the required names, the guards hold every workflow to that, and
// go-public.mjs --merge-queue turns it on (a dry run unless --apply).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { apply, main, mainRuleset, MERGE_QUEUE, mergeQueuePlan, plan, REQUIRED_CHECKS, rulesetProblem } from './go-public.mjs'
import { auditWorkflow, TRUSTED_EVENTS, trusted } from './workflow-guards.mjs'

const ci = readFileSync(new URL('../../.github/workflows/ci.yml', import.meta.url), 'utf8').replaceAll('\r\n', '\n')

/** A job's text in ci.yml (from its id line to the next job). */
function job(id) {
  const start = ci.indexOf(`\n  ${id}:\n`)
  assert.ok(start >= 0, `ci.yml has a ${id} job`)
  const next = ci.slice(start + 1).search(/\n {2}[a-z][a-z0-9-]*:\n/)
  return next < 0 ? ci.slice(start) : ci.slice(start, start + 1 + next)
}
const ifOf = (text) => /\n {4}if: >-\n((?: {6}.*\n)+)/.exec(text)?.[1].replace(/\s+/g, ' ').trim() ?? ''

test('ci.yml runs for the merge queue', () => {
  assert.match(ci, /^ {2}merge_group:\n {4}types: \[checks_requested\]$/m)
})

test('Quick and Full (in parts) run in every merge group, under their required names, on GitHub\'s runners', () => {
  // Both run for the merge queue whatever the variables say (their ifs say so,
  // and the guards hold their names to their ifs: auditRequiredNames).
  assert.match(ifOf(job('quick')), /^\$\{\{ github\.event_name == 'merge_group' \|\| inputs\.simulate == 'merge-group' \|\|/)
  assert.match(ifOf(job('full-split')), /^\$\{\{ !cancelled\(\) && \(github\.event_name == 'merge_group' \|\| inputs\.simulate == 'merge-group' \|\|/)
  for (const id of ['full-base', 'full-part']) assert.match(ifOf(job(id)), /\(github\.event_name == 'merge_group' \|\| inputs\.simulate == 'merge-group'/, id)
  assert.deepEqual(auditWorkflow(ci).filter((x) => /required/.test(x)), [])
  // Quick never moves to the build PC in a merge group, whatever QUICK_RUNNER or the minutes say.
  assert.match(job('quick'), /QUICK_RUNNER: \$\{\{ \(github\.event_name == 'pull_request' \|\| github\.event_name == 'merge_group' \|\| inputs\.simulate == 'merge-group'\) && 'hosted' \|\|/)
  // The verdict fails unless Quick passed too, so a failed Quick can't leave Full green.
  assert.match(job('full-split'), /exit \$\{\{ \(needs\.quick\.outputs\.passed == 'true' \|\| needs\.quick-pc\.result == 'success'\) && needs\.full-base\.result == 'success' && needs\.full-part\.result == 'success' && needs\.full-windows\.result == 'success' && '0' \|\| '1' \}\}/)
  // Windows PowerShell's part runs in a merge group too, on GitHub's runners.
  assert.match(ifOf(job('full-windows')), /\(github\.event_name == 'merge_group' \|\| inputs\.simulate == 'merge-group'/)
  assert.match(job('full-windows'), /runs-on: windows-latest/)
  // The commit standard checks the group's own range.
  assert.match(job('quick'), /github\.event_name == 'merge_group' && github\.event\.merge_group\.base_sha/)
  assert.match(job('quick'), /github\.event_name == 'merge_group' && github\.event\.merge_group\.head_sha/)
})

test('Full runs where a verdict is needed: main, a ready pull request, a merge group', () => {
  const full = ifOf(job('full-split'))
  // A pull request: once ready for review; ready_for_review starts it when a draft is marked ready.
  assert.match(ci, /^ {2}pull_request:\n {4}branches: \[main\]\n {4}types: \[opened, synchronize, reopened, ready_for_review\]$/m)
  assert.match(full, /github\.event_name == 'pull_request' && !github\.event\.pull_request\.draft/)
  // A push: only to main.
  assert.match(full, /\(github\.event_name == 'push' && github\.ref == 'refs\/heads\/main' \|\| github\.event_name == 'workflow_dispatch'\) && /)
  assert.doesNotMatch(full, /refs\/heads\/work|dependabot/)
  // Quick: main's push, every pull request (from a branch or a fork, a draft
  // too, so a draft iterates on Quick alone), a merge group.
  const quick = ifOf(job('quick'))
  assert.match(quick, /\|\| github\.event_name == 'pull_request' \|\|/)
  assert.doesNotMatch(quick, /draft/, 'a draft pull request runs Quick')
  assert.doesNotMatch(quick, /head\.repo\.full_name/, "a branch's pull request runs Quick too")
  // The Dependabot stand-in job is gone: nothing on a branch push stands for Full.
  assert.ok(!ci.includes('\n  full-waits:\n'))
})

test("a branch's commit runs Quick once: through its pull request, never its push as well", () => {
  // The push trigger is main alone: a work/ or dependabot/ branch's push ran
  // Quick, and its pull request ran it again on the same commit.
  assert.match(ci, /^ {2}push:\n {4}branches: \[main\]\n/m)
  assert.doesNotMatch(ci.slice(0, ci.indexOf('\njobs:\n')), /work\/\*\*|dependabot\/\*\*|branches-ignore|tags:/)
  // A draft runs Quick (under its required name) and nothing of Full: Full's
  // verdict is named otherwise there, so a skipped one never stands in.
  assert.match(job('quick'), /name: \$\{\{ \(github\.event_name == 'merge_group' \|\| inputs\.simulate == 'merge-group' \|\| github\.event_name == 'pull_request' \|\|/)
  for (const id of ['changes', 'full-base', 'full-windows', 'full-part', 'full-split']) {
    assert.match(ifOf(job(id)), /github\.event_name == 'pull_request' && !github\.event\.pull_request\.draft/, id)
  }
  assert.deepEqual(auditWorkflow(ci).filter((x) => /required/.test(x)), [])
})

test('no job reaches the build PC in a merge group, a pull request, or the trial', () => {
  for (const id of ['quick-pc', 'full']) {
    const cond = ifOf(job(id))
    assert.match(cond, /contains\(fromJSON\('\["push", "workflow_dispatch"\]'\), github\.event_name\)/, id)
    assert.doesNotMatch(cond, /merge_group/, id)
  }
  assert.match(ifOf(job('full')), /inputs\.simulate != 'merge-group'/)
  // The split's build-PC choice: its runs-on, only for main's pushes or a manual run.
  for (const id of ['full-part', 'full-split']) {
    const runsOn = /\n {4}runs-on: >-\n((?: {6}.*\n)+)/.exec(job(id))[1]
    assert.match(runsOn, /inputs\.simulate != 'merge-group'/, id)
    assert.match(runsOn, /\(github\.event_name == 'workflow_dispatch' \|\| github\.ref == 'refs\/heads\/main'\)/, id)
  }
})

test('the guards: merge_group is never trusted', () => {
  assert.ok(!TRUSTED_EVENTS.includes('merge_group'))
  const guard = (events) => `contains(fromJSON('["StayArrwhile/StayArrwhile"]'), github.repository) && contains(fromJSON('${JSON.stringify(events)}'), github.event_name)`
  assert.ok(trusted(guard(['push'])))
  assert.ok(!trusted(guard(['push', 'merge_group'])), 'a build-PC or write job can never list it')
  const pc = [
    'name: T',
    'on:',
    '  merge_group:',
    'permissions:',
    '  contents: read',
    'jobs:',
    '  heavy:',
    '    if: >-',
    `      \${{ ${guard(['push', 'merge_group'])} }}`,
    '    runs-on: [self-hosted, stayarrwhile]',
    '    steps:',
    '      - run: echo hi',
    '',
  ].join('\n')
  assert.ok(auditWorkflow(pc).some((x) => /can run on the build PC/.test(x)))
})

test('up-to-date branches stop being required only together with the queue, in one ruleset change', () => {
  // The queue's one call carries both.
  const [call] = mergeQueuePlan({ repo: 'o/r' })
  assert.equal(rulesetProblem(call.body), '')
  for (const c of plan({ repo: 'o/r' })) assert.equal(rulesetProblem(c.body), '', `${c.method} ${c.path}`)
  // Strict off without the queue, in any body, is refused before anything is sent.
  const loose = mainRuleset()
  loose.rules.find((r) => r.type === 'required_status_checks').parameters.strict_required_status_checks_policy = false
  assert.match(rulesetProblem(loose), /without turning the merge queue on in the same change/)
  const sent = []
  const r = apply({ method: 'POST', path: '/repos/o/r/rulesets', body: loose, upsert: 'main' }, (a) => (sent.push(a), { status: 0, stdout: '', stderr: '' }))
  assert.equal(r.status, 1)
  assert.match(r.stderr, /refused before sending/)
  assert.equal(sent.length, 0, 'not even the lookup of the ruleset to replace')
  // With the queue, both come together.
  const both = mainRuleset({ mergeQueue: true })
  assert.equal(both.rules.find((r) => r.type === 'required_status_checks').parameters.strict_required_status_checks_policy, false)
  assert.ok(both.rules.some((r) => r.type === 'merge_queue'))
})

test('go-public --merge-queue: one call, main\'s ruleset with the queue, a dry run by default', () => {
  const calls = mergeQueuePlan({ repo: 'o/r' })
  assert.equal(calls.length, 1)
  assert.equal(calls[0].upsert, 'main')
  const rules = calls[0].body.rules
  const q = rules.find((r) => r.type === 'merge_queue')
  assert.deepEqual(q.parameters, MERGE_QUEUE)
  assert.equal(q.parameters.merge_method, 'MERGE')
  assert.equal(q.parameters.grouping_strategy, 'ALLGREEN')
  assert.ok(q.parameters.max_entries_to_build <= 5 && q.parameters.max_entries_to_merge <= 5)
  assert.equal(q.parameters.check_response_timeout_minutes, 60)
  // The same required checks; the queue, not "up to date", keeps main as tested.
  const checks = rules.find((r) => r.type === 'required_status_checks').parameters
  assert.deepEqual(checks.required_status_checks.map((c) => c.context), REQUIRED_CHECKS)
  assert.equal(checks.strict_required_status_checks_policy, false)
  // Without --merge-queue, nothing about the queue changes.
  assert.ok(!mainRuleset().rules.some((r) => r.type === 'merge_queue'))
  assert.equal(mainRuleset().rules.find((r) => r.type === 'required_status_checks').parameters.strict_required_status_checks_policy, true)
  // A dry run makes no call.
  const made = []
  const out = []
  assert.equal(main(['--merge-queue', '--repo', 'o/r'], { exec: (a) => (made.push(a), { status: 0, stdout: '', stderr: '' }), log: (s) => out.push(s) }), 0)
  assert.equal(made.length, 0)
  assert.match(out.join('\n'), /a dry run/)
  assert.match(out.join('\n'), /"type": "merge_queue"/)
  assert.match(out.join('\n'), /To turn it off/)
})
