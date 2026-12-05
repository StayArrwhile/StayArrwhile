// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// main's merge queue: ci.yml checks every merge group on GitHub's runners
// under the required names, the guards hold every workflow to that, and
// go-public.mjs --merge-queue turns it on (a dry run unless --apply).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { apply, main, mainRuleset, MERGE_QUEUE, mergeQueuePlan, plan, REQUIRED_CHECKS, rulesetProblem } from './go-public.mjs'
import { auditWorkflow, MERGE_GROUP_FIRST, TRUSTED_EVENTS, trusted } from './workflow-guards.mjs'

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

test('Quick and Full (in parts) always report in a merge group, under their required names, on GitHub\'s runners', () => {
  // Their ifs start with the merge group: never a skipped stand-in.
  for (const id of ['quick', 'full-split']) assert.match(ifOf(job(id)), MERGE_GROUP_FIRST, id)
  assert.match(job('quick'), /name: .*\|\| 'Quick \(GitHub''s runners\)' \}\}/)
  assert.match(job('full-split'), /name: .*\|\| 'Full \(in parts\)' \}\}/)
  // Quick never moves to the build PC in a merge group, whatever QUICK_RUNNER or the minutes say.
  assert.match(job('quick'), /QUICK_RUNNER: \$\{\{ \(github\.event_name == 'pull_request' \|\| github\.event_name == 'merge_group' \|\| inputs\.simulate == 'merge-group'\) && 'hosted' \|\|/)
  // Full in parts, whatever FULL_RUNNER says.
  for (const id of ['full-base', 'full-part', 'full-split']) {
    assert.match(job(id), /\(github\.event_name == 'pull_request' \|\| github\.event_name == 'merge_group' \|\| inputs\.simulate == 'merge-group'\) && 'hosted'/, id)
  }
  // The verdict fails unless Quick passed too, so a failed Quick can't leave Full green.
  assert.match(job('full-split'), /exit \$\{\{ \(needs\.quick\.outputs\.passed == 'true' \|\| needs\.quick-pc\.result == 'success'\) && needs\.full-base\.result == 'success' && needs\.full-part\.result == 'success' && '0' \|\| '1' \}\}/)
  // The commit standard checks the group's own range.
  assert.match(job('quick'), /github\.event_name == 'merge_group' && github\.event\.merge_group\.base_sha/)
  assert.match(job('quick'), /github\.event_name == 'merge_group' && github\.event\.merge_group\.head_sha/)
})

test('no job reaches the build PC in a merge group, nor in its trial', () => {
  for (const id of ['quick-pc', 'full']) {
    const cond = ifOf(job(id))
    assert.match(cond, /contains\(fromJSON\('\["push", "workflow_dispatch"\]'\), github\.event_name\)/, id)
    assert.doesNotMatch(cond, /merge_group/, id)
  }
  assert.match(ifOf(job('full')), /inputs\.simulate != 'merge-group'/)
  // The split's build-PC choice, in its if and its runs-on.
  for (const id of ['full-part', 'full-split']) {
    const text = job(id)
    assert.equal((text.match(/inputs\.simulate != 'merge-group'/g) ?? []).length, 2, `${id}: its if and its runs-on`)
  }
})

test('the guards: merge_group is never trusted, and a required name must run in every merge group', () => {
  assert.ok(!TRUSTED_EVENTS.includes('merge_group'))
  const guard = (events) => `contains(fromJSON('["StayArrwhile/StayArrwhile"]'), github.repository) && contains(fromJSON('${JSON.stringify(events)}'), github.event_name)`
  assert.ok(trusted(guard(['push'])))
  assert.ok(!trusted(guard(['push', 'merge_group'])), 'a build-PC or write job can never list it')
  const wf = (cond, name = "${{ (github.event_name == 'pull_request' && github.event.pull_request.head.repo.full_name == github.repository) && 'Quick (checked by the push run)' || 'Quick (GitHub''s runners)' }}") =>
    [
      'name: T',
      'on:',
      '  merge_group:',
      '    types: [checks_requested]',
      'permissions:',
      '  contents: read',
      'jobs:',
      '  quick:',
      `    name: ${name}`,
      '    if: >-',
      `      \${{ ${cond} }}`,
      '    runs-on: ubuntu-latest',
      '    steps:',
      '      - run: echo hi',
      '',
    ].join('\n')
  assert.deepEqual(auditWorkflow(wf("github.event_name == 'merge_group' || vars.QUICK_RUNNER != 'pc'")), [])
  const p = auditWorkflow(wf("vars.QUICK_RUNNER != 'pc'"))
  assert.ok(p.some((x) => /can report a required check in a merge group/.test(x)), p.join('\n'))
  // A build-PC job guarded for the merge queue is refused.
  const pc = wf(guard(['push', 'merge_group'])).replace("name: ${{ (github", 'name: Other ${{ (github').replace('runs-on: ubuntu-latest', 'runs-on: [self-hosted, stayarrwhile]')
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
