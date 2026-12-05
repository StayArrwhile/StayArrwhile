// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { auditRepo, auditUses, auditWorkflow, trusted } from './workflow-guards.mjs'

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

test('a checkout must not keep its credentials', () => {
  const bare = workflow(job({}).replace('          persist-credentials: false\n', ''))
  has(bare, /keeps its credentials/)
})

test("a fork's values reach scripts through env only", () => {
  has(workflow(job({ steps: '      - run: echo "${{ github.head_ref }}"' })), /through env/)
  has(workflow(job({ steps: '      - run: |\n          echo "${{ github.event.pull_request.title }}"' })), /through env/)
  assert.deepEqual(problems(workflow(job({ steps: '      - run: echo "$BRANCH"\n        env:\n          BRANCH: ${{ github.head_ref }}' }))), [])
})

test('trusted: both allow-lists, ours only', () => {
  assert.equal(trusted(GUARD), true)
  assert.equal(trusted(GUARD.split('&&')[0]), false)
  assert.equal(trusted("contains(fromJSON('[\"StayArrwhile/StayArrwhile\"]'), github.repository) && contains(fromJSON('[\"schedule\"]'), github.event_name)"), true)
  assert.equal(trusted("contains(fromJSON('[]'), github.repository) && contains(fromJSON('[\"push\"]'), github.event_name)"), false)
})
