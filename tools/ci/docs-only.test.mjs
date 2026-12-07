// node --test tools/ci   (CI's Quick tier runs these)
// The documentation-only fast path in ci.yml: the changes job decides, with
// the base's copy of tools/ci/changes.mjs; Full's base image and parts are
// skipped for documentation; the verdict still runs under its required
// name and says so; and anything else runs everything.
import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { test } from 'node:test'
import { classify } from './changes.mjs'
import { mainRuleset, MERGE_QUEUE, rulesetProblem } from './go-public.mjs'
import { auditWorkflow } from './workflow-guards.mjs'

const here = import.meta.dirname
const ci = fs.readFileSync(path.join(here, '..', '..', '.github', 'workflows', 'ci.yml'), 'utf8').replaceAll('\r\n', '\n')

/** A job's text in ci.yml (from its id line to the next job). */
function job(id) {
  const start = ci.indexOf(`\n  ${id}:\n`)
  assert.ok(start >= 0, `ci.yml has a ${id} job`)
  const next = ci.slice(start + 1).search(/\n {2}[a-z][a-z0-9-]*:\n/)
  return next < 0 ? ci.slice(start) : ci.slice(start, start + 1 + next)
}
const ifOf = (text) => /\n {4}if: >-\n((?: {6}.*\n)+)/.exec(text)?.[1].replace(/\s+/g, ' ').trim() ?? ''
/** A step's run script, by its name's start. */
function runOf(jobText, name) {
  const i = jobText.indexOf(`- name: ${name}`)
  assert.ok(i >= 0, `a step "${name}"`)
  const m = /\n {8}run: \|\n((?: {10}.*\n|\n)+)/.exec(jobText.slice(i))
  return m[1].replace(/^ {10}/gm, '')
}
const HOSTED_FULL = ifOf(job('full-base')).replace(/^\$\{\{ !cancelled\(\) && needs\.changes\.outputs\.docs_only != 'true' && /, '').replace(/ \}\}$/, '')

test('the changes job: where Full runs on GitHub\'s runners, read-only, beside Quick', () => {
  const changes = job('changes')
  assert.equal(ifOf(changes).replace(/^\$\{\{ /, '').replace(/ \}\}$/, ''), HOSTED_FULL.replace(/^\(/, '').replace(/\)$/, ''))
  assert.match(changes, /\n {4}runs-on: ubuntu-latest\n/)
  assert.doesNotMatch(changes, /\n {4}needs:/, 'it starts beside Quick')
  assert.doesNotMatch(changes, /permissions:|secrets\./)
  assert.match(changes, /persist-credentials: false/)
  // The base's copy decides, never the change's own.
  const classify = runOf(changes, 'Documentation only?')
  assert.match(classify, /git show "\$BASE:tools\/ci\/changes\.mjs" > "\$RUNNER_TEMP\/changes\.mjs"/)
  assert.match(classify, /node "\$RUNNER_TEMP\/changes\.mjs" --event/)
  assert.doesNotMatch(classify, /node tools\/ci\/changes\.mjs/)
  // Only a plain "true" from the classifier counts; anything else runs everything.
  assert.match(changes, /docs_only: \$\{\{ steps\.classify\.outputs\.docs_only == 'true' && 'true' \|\| 'false' \}\}/)
})

test("for documentation only, Full's base image and parts are skipped; the verdict runs under its required name and says so", () => {
  // The base image starts beside Quick, once the changes job has decided;
  // the parts it feeds still wait for Quick to pass.
  assert.match(job('full-base'), /\n {4}needs: \[changes\]\n/)
  assert.match(ifOf(job('full-part')), /&& \(needs\.quick\.outputs\.passed == 'true' \|\| needs\.quick-pc\.result == 'success'\)/)
  assert.match(ifOf(job('full-base')), /&& needs\.changes\.outputs\.docs_only != 'true' &&/)
  // The parts need the base image (on GitHub's runners), so they go with it.
  assert.match(ifOf(job('full-part')), /needs\.full-base\.result == 'success'/)
  const verdict = job('full-split')
  assert.match(verdict, /\n {4}needs: \[quick, quick-pc, changes, full-base, full-part, full-windows\]\n/)
  // Windows PowerShell's part is skipped for documentation only, like the others.
  assert.match(ifOf(job('full-windows')), /&& needs\.changes\.outputs\.docs_only != 'true' &&/)
  assert.doesNotMatch(ifOf(verdict), /docs_only/, 'it runs whenever Full is wanted, documentation or not')
  assert.match(verdict, /- name: Documentation only\?\n {8}if: runner\.environment == 'github-hosted' && needs\.changes\.outputs\.docs_only == 'true'\n/)
  assert.match(runOf(verdict, 'Documentation only?'), /^echo "Documentation only: the app's tests aren't needed/)
  // It still fails when Quick failed.
  assert.match(runOf(verdict, 'Documentation only?'), /exit \$\{\{ \(needs\.quick\.outputs\.passed == 'true' \|\| needs\.quick-pc\.result == 'success'\) && '0' \|\| '1' \}\}/)
  assert.match(verdict, /- name: Every part passed\?\n {8}if: runner\.environment == 'github-hosted' && needs\.changes\.outputs\.docs_only != 'true'\n/)
  // And no skipped stand-in carries a required name, for any event.
  assert.deepEqual(auditWorkflow(ci).filter((x) => /required/.test(x)), [])
})

test('the three changes: documentation only skips, a mixed change and docs/brand run everything', () => {
  assert.equal(classify(['README.md', 'docs/releasing.md']).docsOnly, true)
  assert.equal(classify(['README.md', 'internal/app/app.go']).docsOnly, false)
  assert.equal(classify(['docs/brand/stayarrwhile-wordmark.svg', 'docs/brand/README.md']).docsOnly, false)
})

// The classify step itself, in a real repository: the base's copy of
// changes.mjs decides, so a change that rewrites it to say "documentation
// only" still runs everything; a base without it runs everything.
const hasSh = spawnSync('sh', ['-c', 'true']).status === 0
test('the classify step: the base decides, never the change', { skip: !hasSh && 'no sh here' }, () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'docs-only-'))
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'docs-only-runner-'))
  const git = (...args) => execFileSync('git', ['-C', dir, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim()
  const commit = (msg) => {
    git('add', '-A')
    git('-c', 'commit.gpgsign=false', 'commit', '-q', '--no-verify', '-m', msg)
    return git('rev-parse', 'HEAD')
  }
  const write = (p, text) => {
    fs.mkdirSync(path.dirname(path.join(dir, p)), { recursive: true })
    fs.writeFileSync(path.join(dir, p), text)
  }
  const step = runOf(job('changes'), 'Documentation only?')
  const run = (base, head) => {
    const out = path.join(tmp, `out-${head}`)
    fs.writeFileSync(out, '')
    const r = spawnSync('sh', ['-c', step], {
      cwd: dir,
      encoding: 'utf8',
      env: { ...process.env, EVENT: 'pull_request', BASE: base, HEAD: head, RUNNER_TEMP: tmp, GITHUB_OUTPUT: out, GITHUB_STEP_SUMMARY: '' },
    })
    assert.equal(r.status, 0, r.stderr)
    return fs.readFileSync(out, 'utf8').trim()
  }
  git('init', '-q', '-b', 'main')
  git('config', 'user.email', 'ci@example.org')
  git('config', 'user.name', 'CI')
  write('README.md', 'one\n')
  write('main.go', 'package main\n')
  const bare = commit('a base without the classifier')
  write('README.md', 'two\n')
  const docsOnBare = commit('docs')
  assert.equal(run(bare, docsOnBare), 'docs_only=false', 'a base without changes.mjs runs everything')

  git('switch', '-q', '-c', 'main2', bare)
  write('tools/ci/changes.mjs', fs.readFileSync(path.join(here, 'changes.mjs'), 'utf8'))
  const base = commit('the classifier')
  git('switch', '-q', '-c', 'work/docs')
  write('README.md', 'three\n')
  assert.equal(run(base, commit('docs')), 'docs_only=true')
  git('switch', '-q', '-c', 'work/sly', base)
  write('main.go', 'package main // code\n')
  write('tools/ci/changes.mjs', "import fs from 'node:fs'\nfs.writeFileSync(process.env.GITHUB_OUTPUT, 'docs_only=true\\n', { flag: 'a' })\n")
  assert.equal(run(base, commit('code, and a classifier that says otherwise')), 'docs_only=false')
  fs.rmSync(dir, { recursive: true, force: true })
  fs.rmSync(tmp, { recursive: true, force: true })
})

// A merge group is judged on its own diff (its base is the group ahead),
// which is safe only while the queue groups ALLGREEN: every group must pass
// its own checks to merge. Under HEADGREEN a documentation group's verdict
// alone could merge the code group ahead of it.
test('a merge group skips Full only while the queue groups ALLGREEN', { skip: !hasSh && 'no sh here' }, () => {
  const step = runOf(job('changes'), 'Documentation only?')
  assert.match(job('changes'), /GH_TOKEN: \$\{\{ github\.token \}\}/)
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'docs-only-queue-'))
  const run = (env) => {
    const out = path.join(tmp, 'out')
    fs.writeFileSync(out, '')
    // A stand-in for gh: prints the grouping (what gh prints after its --jq), or fails.
    const gh = 'gh() { if [ -n "$GH_FAILS" ]; then return 1; fi; echo "$GROUPING"; }'
    const r = spawnSync('sh', ['-c', `set -e\n${gh}\n${step}`], {
      cwd: tmp,
      encoding: 'utf8',
      env: { ...process.env, GITHUB_REPOSITORY: 'o/r', BASE: '', HEAD: 'h', RUNNER_TEMP: tmp, GITHUB_OUTPUT: out, GITHUB_STEP_SUMMARY: '', ...env },
    })
    assert.equal(r.status, 0, r.stderr)
    return { out: fs.readFileSync(out, 'utf8').trim(), log: r.stdout }
  }
  for (const [grouping, fails] of [['HEADGREEN', ''], ['none', ''], ['', 'yes']]) {
    const r = run({ EVENT: 'merge_group', GROUPING: grouping, GH_FAILS: fails })
    assert.equal(r.out, 'docs_only=false', grouping || 'gh failed')
    assert.match(r.log, /the merge queue's grouping is \S+, not ALLGREEN, so everything runs/, grouping || 'gh failed')
  }
  // ALLGREEN: on to the classifier (here, a base without one, which runs everything for its own reason).
  const ok = run({ EVENT: 'merge_group', GROUPING: 'ALLGREEN' })
  assert.doesNotMatch(ok.log, /grouping/)
  assert.match(ok.log, /the base has no tools\/ci\/changes\.mjs/)
  // A pull request never asks.
  assert.doesNotMatch(run({ EVENT: 'pull_request', GROUPING: 'HEADGREEN' }).log, /grouping/)
  fs.rmSync(tmp, { recursive: true, force: true })
})

test('go-public.mjs sets the queue ALLGREEN, and refuses to send any other grouping', () => {
  assert.equal(MERGE_QUEUE.grouping_strategy, 'ALLGREEN')
  const body = mainRuleset({ mergeQueue: true })
  assert.equal(rulesetProblem(body), '')
  for (const grouping of ['HEADGREEN', undefined]) {
    const other = { ...body, rules: body.rules.map((r) => (r.type === 'merge_queue' ? { ...r, parameters: { ...r.parameters, grouping_strategy: grouping } } : r)) }
    assert.match(rulesetProblem(other), /not ALLGREEN: CI judges each group on its own diff/, String(grouping))
  }
})
