// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import {
  auditRepo,
  auditRequiredNames,
  auditUploads,
  auditUses,
  auditWorkflow,
  requiredCheckCount,
  SAME_REPO_PR,
  trusted,
} from './workflow-guards.mjs'

const SHA = 'a'.repeat(40)
const GUARD = `contains(fromJSON('["GREMLINX/StayArrwhile", "StayArrwhile/StayArrwhile"]'), github.repository)
      && contains(fromJSON('["push", "workflow_dispatch"]'), github.event_name)`

const workflow = (jobs, { on = 'on:\n  push:\n', permissions = 'permissions:\n  contents: read\n' } = {}) =>
  `name: T\n${on}${permissions}jobs:\n${jobs}`

const job = ({ id = 'j', runsOn = 'ubuntu-latest', cond = '', extra = '', steps = '' }) =>
  [
    `  ${id}:`,
    cond ? `    if: >-\n      \${{ ${cond} }}` : '',
    `    runs-on: ${runsOn}`,
    extra,
    '    steps:',
    `      - uses: actions/checkout@${SHA} # v7.0.1`,
    '        with:',
    '          persist-credentials: false',
    steps,
  ]
    .filter(Boolean)
    .join('\n') + '\n'

const problems = (text) => auditWorkflow(text)
const has = (text, re) => {
  const p = problems(text)
  assert.ok(p.some((x) => re.test(x)), `expected ${re} in:\n${p.join('\n') || '(none)'}`)
}

test("this repo's workflows and actions keep every guard rail", () => {
  for (const r of auditRepo()) assert.deepEqual(r.problems, [], r.file)
})

test('a guarded build-PC job passes; an unguarded one fails', () => {
  assert.deepEqual(problems(workflow(job({ runsOn: '[self-hosted, stayarrwhile]', cond: GUARD }))), [])
  has(workflow(job({ runsOn: '[self-hosted, stayarrwhile]' })), /can run on the build PC/)
  // A pull request in the event list isn't trusted.
  has(
    workflow(job({ runsOn: '[self-hosted, stayarrwhile]', cond: GUARD.replace('"push"', '"pull_request"') })),
    /can run on the build PC/,
  )
  // Nor a repo that isn't this project's.
  has(workflow(job({ runsOn: '[self-hosted, stayarrwhile]', cond: GUARD.replace('GREMLINX/', 'someone/') })), /can run on the build PC/)
})

test('a runner chosen by an expression carries the guard in it', () => {
  const pick = (g) => `\${{ (${g}) && fromJSON('["self-hosted", "stayarrwhile"]') || 'ubuntu-latest' }}`
  assert.deepEqual(problems(workflow(job({ runsOn: pick(GUARD.replace(/\n\s*/g, ' ')) }))), [])
  has(workflow(job({ runsOn: pick("vars.FULL_RUNNER == 'split-pc'") })), /runs-on expression or if/)
})

test('pull_request_target, write-all and top-level write are refused', () => {
  has(workflow(job({}), { on: 'on:\n  pull_request_target:\n' }), /pull_request_target/)
  has(workflow(job({}), { on: 'on: [push, pull_request_target]\n' }), /pull_request_target/)
  assert.deepEqual(problems(workflow(job({}), { on: 'on:\n  # never pull_request_target\n  pull_request:\n' })), [])
  has(workflow(job({}), { permissions: '' }), /no top-level permissions/)
  has(workflow(job({}), { permissions: 'permissions: write-all\n' }), /grant write/)
  has(workflow(job({}), { permissions: 'permissions:\n  contents: write\n' }), /grant write/)
})

test('write permissions and secrets only on trusted jobs', () => {
  const perms = '    permissions:\n      contents: read\n      packages: write'
  has(workflow(job({ extra: perms })), /grants write permissions/)
  assert.deepEqual(problems(workflow(job({ extra: perms, cond: GUARD }))), [])
  const secret = '      - run: echo hi\n        env:\n          TOKEN: ${{ secrets.DOCKERHUB_TOKEN }}'
  has(workflow(job({ steps: secret })), /uses a secret/)
  assert.deepEqual(problems(workflow(job({ steps: secret, cond: GUARD }))), [])
  has(workflow(job({ cond: GUARD, steps: '      - uses: ./.github/workflows/x.yml\n        secrets: inherit' })), /secrets: inherit/)
})

test('actions are pinned to full SHAs, images to digests', () => {
  assert.deepEqual(auditUses(`- uses: actions/cache/restore@${SHA} # v6.1.0\n- uses: ./.github/actions/docker-up`), [])
  assert.match(auditUses('  - uses: actions/checkout@v7').join(), /full commit SHA/)
  assert.match(auditUses('    uses: docker/login-action@main').join(), /full commit SHA/)
  assert.match(auditUses('  - uses: docker://alpine:3').join(), /digest/)
  assert.deepEqual(auditUses(`  - uses: docker://alpine@sha256:${'b'.repeat(64)}`), [])
})

test('a dry run can publish nothing: no secret, no sign-in, no write or identity', () => {
  const dry = '      - run: node tools/ci/publish-images.mjs --dry-run --track release --version "$VERSION"'
  assert.deepEqual(problems(workflow(job({ steps: dry }))), [])
  assert.deepEqual(problems(workflow(job({ steps: dry, extra: '    permissions:\n      contents: read' }))), [])
  // Each way it could publish, even on a trusted job.
  const login = '      - run: printf "%s" "$T" | docker login ghcr.io -u x --password-stdin'
  has(workflow(job({ cond: GUARD, steps: `${login}\n${dry}` })), /runs a dry run but signs in to a registry/)
  const secret = `${dry}\n        env:\n          T: \${{ secrets.DOCKERHUB_TOKEN }}`
  has(workflow(job({ cond: GUARD, steps: secret })), /runs a dry run but reads a secret/)
  for (const grant of ['packages: write', 'id-token: write']) {
    has(workflow(job({ cond: GUARD, steps: dry, extra: `    permissions:\n      contents: read\n      ${grant}` })), /runs a dry run but is granted write/)
  }
  // The images workflow's own dry run passes (the repo test above), and its publish job isn't a dry run.
  const images = readFileSync(new URL('../../.github/workflows/images.yml', import.meta.url), 'utf8')
  assert.match(images, /--dry-run/)
})

test('an upload of a hidden folder or file must include hidden files', () => {
  const upload = (path, extra = '') =>
    [`      - name: Findings`, `        uses: actions/upload-artifact@${SHA} # v7.0.2`, '        with:', '          name: x', `          path: ${path}`, extra]
      .filter(Boolean)
      .join('\n')
  // The Nightly's stress findings (.stress/), as they were: nothing uploaded.
  has(workflow(job({ steps: upload('.stress/') })), /include-hidden-files: true/)
  has(workflow(job({ steps: upload('out/.cache/report.json') })), /include-hidden-files: true/)
  has(workflow(job({ steps: upload('|\n            dist/\n            .stress/summary.md') })), /include-hidden-files: true/)
  // Set, or not hidden: fine.
  assert.deepEqual(problems(workflow(job({ steps: upload('.stress/', '          include-hidden-files: true') }))), [])
  assert.deepEqual(problems(workflow(job({ steps: upload('${{ runner.temp }}/full-base/base.tar.zst') }))), [])
  assert.deepEqual(problems(workflow(job({ steps: upload('./dist/') }))), [])
  assert.deepEqual(problems(workflow(job({ steps: upload('../dist/x.zip') }))), [])
  // false or another step's setting doesn't count.
  has(workflow(job({ steps: upload('.stress/', '          include-hidden-files: false') })), /include-hidden-files: true/)
  const two = `${upload('dist/', '          include-hidden-files: true')}\n${upload('.stress/')}`
  has(workflow(job({ steps: two })), /line \d+: the upload of \.stress\//)
  // Composite actions too.
  assert.match(auditUploads(upload('.stress/').replace(/^ {6}/gm, '    ')).join(), /include-hidden-files/)
})

test('a checkout must not keep its credentials', () => {
  const bare = workflow(job({}).replace('          persist-credentials: false\n', ''))
  has(bare, /keeps its credentials/)
})

test("a fork's values reach scripts through env only", () => {
  has(workflow(job({ steps: '      - run: echo "${{ github.head_ref }}"' })), /through env/)
  has(workflow(job({ steps: '      - run: |\n          echo "${{ github.event.pull_request.title }}"' })), /through env/)
  assert.deepEqual(problems(workflow(job({ steps: '      - run: echo "$BRANCH"\n        env:\n          BRANCH: ${{ github.head_ref }}' }))), [])
})

test("main's required checks come only from a run that ran them", () => {
  const required = ["Quick (GitHub's runners)", 'Full (in parts)']
  const named = (id, name) => job({ id, extra: `    name: ${name}` })
  const renamed = (other, check) =>
    `\${{ (${SAME_REPO_PR}) && '${other.replaceAll("'", "''")}' || '${check.replaceAll("'", "''")}' }}`
  const audit = (jobs) => auditRequiredNames(workflow(jobs), required)

  // Quick's and the verdict's names, as ci.yml writes them: fine.
  const good =
    named('quick', renamed('Quick (checked by the push run)', required[0])) +
    named('full-split', renamed('Full (checked by the push run)', required[1])) +
    named('full-base', 'Full, the base image') +
    named('full-part', 'Full, ${{ matrix.part }} ${{ matrix.args }}')
  assert.deepEqual(audit(good), [])
  assert.deepEqual(requiredCheckCount([{ file: 'ci.yml', text: workflow(good) }], required), [])

  // A plain required name: a same-repo pull request's skipped copy would pass for it.
  assert.match(audit(named('full-split', 'Full (in parts)')).join(), /named "Full \(in parts\)", a required check, outright/)
  assert.match(audit(named('full-split', '"Full (in parts)"')).join(), /outright/)
  assert.match(audit(named('quick', "'Quick (GitHub''s runners)'")).join(), /outright/)
  // An expression that gives it the required name some other way.
  assert.match(
    audit(named('full-split', "${{ inputs.x && 'Full (in parts)' || 'Full' }}")).join(),
    /not only as/,
  )
  // The required name for the same-repo pull request, and another one otherwise.
  assert.match(
    audit(named('full-split', `\${{ (${SAME_REPO_PR}) && 'Full (in parts)' || 'Full (other)' }}`)).join(),
    /not only as/,
  )
  // Renamed to the other required check: still a required name on the skipped copy.
  assert.match(audit(named('full-split', renamed(required[0], required[1]))).join(), /not only as/)

  // Each required check is exactly one job's name.
  assert.match(
    requiredCheckCount([{ file: 'ci.yml', text: workflow(named('quick', renamed('Quick (checked by the push run)', required[0]))) }], required).join(),
    /no job reports "Full \(in parts\)"/,
  )
  const twice = good + named('again', renamed('Full (other)', required[1]))
  assert.match(requiredCheckCount([{ file: 'ci.yml', text: workflow(twice) }], required).join(), /more than one job/)
})

test('trusted: both allow-lists, ours only', () => {
  assert.equal(trusted(GUARD), true)
  assert.equal(trusted(GUARD.split('&&')[0]), false)
  assert.equal(trusted("contains(fromJSON('[\"StayArrwhile/StayArrwhile\"]'), github.repository) && contains(fromJSON('[\"schedule\"]'), github.event_name)"), true)
  assert.equal(trusted("contains(fromJSON('[]'), github.repository) && contains(fromJSON('[\"push\"]'), github.event_name)"), false)
})
