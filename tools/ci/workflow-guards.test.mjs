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
  trusted,
} from './workflow-guards.mjs'

const SHA = 'a'.repeat(40)
const GUARD = `contains(fromJSON('["GREMLINX/StayArrwhile", "StayArrwhile/StayArrwhile"]'), github.repository)
      && contains(fromJSON('["push", "workflow_dispatch"]'), github.event_name)`
const FROM_MAIN = "(github.event_name != 'workflow_dispatch' || github.ref == 'refs/heads/main')"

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
  assert.deepEqual(problems(workflow(job({ extra: perms, cond: `${GUARD} && ${FROM_MAIN}` }))), [])
  const secret = '      - run: echo hi\n        env:\n          TOKEN: ${{ secrets.SOME_TOKEN }}'
  has(workflow(job({ steps: secret })), /uses a secret/)
  assert.deepEqual(problems(workflow(job({ steps: secret, cond: `${GUARD} && ${FROM_MAIN}` }))), [])
  has(workflow(job({ cond: GUARD, steps: '      - uses: ./.github/workflows/x.yml\n        secrets: inherit' })), /secrets: inherit/)
})

test('a manual run writes or reads a secret from main only', () => {
  const perms = '    permissions:\n      contents: read\n      id-token: write'
  const secret = '      - run: echo hi\n        env:\n          TOKEN: ${{ secrets.SOME_TOKEN }}'
  // A manual run from any branch, with that branch's copy of the workflow: refused.
  has(workflow(job({ extra: perms, cond: GUARD })), /grants write permissions on a manual run from any branch/)
  has(workflow(job({ steps: secret, cond: GUARD })), /uses a secret on a manual run from any branch/)
  // From main only, either way of writing it.
  assert.deepEqual(problems(workflow(job({ extra: perms, cond: `${GUARD} && ${FROM_MAIN}` }))), [])
  assert.deepEqual(problems(workflow(job({ steps: secret, cond: `${GUARD} && github.ref == 'refs/heads/main'` }))), [])
  // A job that can't run by hand needs no such limit (a tag push, the schedule).
  const noManual = GUARD.replace('"workflow_dispatch"', '"schedule"')
  assert.deepEqual(problems(workflow(job({ extra: perms, cond: noManual }))), [])
  // Nor a manual job that writes nothing and reads no secret (the dry run).
  assert.deepEqual(problems(workflow(job({ cond: GUARD }))), [])
  // The images workflow's publish job carries it (the repo test above checks it is honoured).
  const images = readFileSync(new URL('../../.github/workflows/images.yml', import.meta.url), 'utf8')
  assert.match(images, /&& \(github\.event_name != 'workflow_dispatch' \|\| github\.ref == 'refs\/heads\/main'( && !?inputs\.latest)?( && !inputs\.dry_run)?\) \}\}/)
})

test("a job that reads the registries' secrets runs in the Environment that holds them", () => {
  const hub = '      - run: echo hi\n        env:\n          HUB_TOKEN: ${{ secrets.DOCKERHUB_TOKEN }}'
  const trusted = `${GUARD} && ${FROM_MAIN}`
  // Trusted and from main only, but outside the Environment: refused, whatever else holds.
  has(workflow(job({ steps: hub, cond: trusted })), /reads a registry's secret \(secrets\.DOCKERHUB_TOKEN\) outside the "registries" Environment: add environment: registries/)
  has(workflow(job({ steps: hub, cond: trusted, extra: '    environment: staging' })), /outside the "registries" Environment/)
  // Inside it, either way of writing it.
  assert.deepEqual(problems(workflow(job({ steps: hub, cond: trusted, extra: '    environment: registries' }))), [])
  assert.deepEqual(problems(workflow(job({ steps: hub, cond: trusted, extra: '    environment:\n      name: registries' }))), [])
  // Another secret isn't the Environment's business.
  assert.deepEqual(problems(workflow(job({ steps: '      - run: echo hi\n        env:\n          T: ${{ secrets.SOME_TOKEN }}', cond: trusted }))), [])
  // A job that only passes them on to one of this repo's workflows: that workflow's jobs are checked.
  const caller = [
    '  images:',
    `    if: >-\n      \${{ ${GUARD.replace('"push", "workflow_dispatch"', '"schedule"')} }}`,
    '    uses: ./.github/workflows/images.yml',
    '    secrets:',
    '      DOCKERHUB_TOKEN: ${{ secrets.DOCKERHUB_TOKEN }}',
  ].join('\n')
  assert.deepEqual(problems(workflow(`${caller}\n`)), [])
  // images.yml's publish and follow jobs carry it; its dry run reads nothing and doesn't.
  const images = readFileSync(new URL('../../.github/workflows/images.yml', import.meta.url), 'utf8').replaceAll('\r\n', '\n')
  for (const id of ['publish', 'follow']) {
    const body = images.slice(images.indexOf(`\n  ${id}:\n`), images.indexOf('steps:', images.indexOf(`\n  ${id}:\n`)))
    assert.match(body, /^ {4}environment: registries$/m, id)
  }
  const dry = images.slice(images.indexOf('\n  dry-run:\n'), images.indexOf('\n  publish:\n'))
  assert.doesNotMatch(dry, /environment:/)
})

test("a job a pushed tag starts in the registries' Environment first checks that main holds the tag's commit", () => {
  const tags = { on: "on:\n  push:\n    tags: ['v*']\n  workflow_dispatch:\n" }
  const cond = `${GUARD} && ${FROM_MAIN}`
  const env = '    environment: registries'
  const onMain = [
    '      - name: Is this commit on main?',
    '        run: |',
    '          git fetch --quiet --no-tags origin +refs/heads/main:refs/remotes/origin/main',
    '          if ! git merge-base --is-ancestor "$GITHUB_SHA" origin/main; then exit 1; fi',
  ].join('\n')
  const signIn = '      - run: printf x | docker login ghcr.io -u me --password-stdin'
  const publish = '      - run: node tools/ci/publish-images.mjs --track release'
  // An owner's stray v* tag on any commit gets the Environment: without the check, refused.
  has(workflow(job({ cond, extra: env, steps: `${signIn}\n${publish}` }), tags), /publishes from a pushed tag without first checking that main holds its commit/)
  // The check after the sign-in is too late.
  has(workflow(job({ cond, extra: env, steps: `${signIn}\n${onMain}\n${publish}` }), tags), /without first checking that main holds its commit/)
  // Before it: fine.
  assert.deepEqual(problems(workflow(job({ cond, extra: env, steps: `${onMain}\n${signIn}\n${publish}` }), tags)), [])
  // Named only in a comment: not a check.
  has(workflow(job({ cond, extra: env, steps: `      # git merge-base --is-ancestor "$GITHUB_SHA" origin/main\n${signIn}` }), tags), /without first checking/)
  // Not for a workflow no tag starts, nor a job a push doesn't start (images.yml's follow: a published release, by hand).
  assert.deepEqual(problems(workflow(job({ cond, extra: env, steps: signIn }), { on: 'on:\n  push:\n    branches: [main]\n' })), [])
  assert.deepEqual(problems(workflow(job({ cond: cond.replace('"push", ', ''), extra: env, steps: signIn }), tags)), [])
  // images.yml's publish job checks it before it signs in to ghcr.io, with a plain error and a next step.
  const images = readFileSync(new URL('../../.github/workflows/images.yml', import.meta.url), 'utf8').replaceAll('\r\n', '\n')
  const job_ = images.slice(images.indexOf('\n  publish:\n'), images.indexOf('\n  follow:\n'))
  assert.ok(job_.indexOf('git merge-base --is-ancestor "$GITHUB_SHA" origin/main') < job_.indexOf('docker login'))
  assert.match(job_, /::error::\$GITHUB_REF_NAME is on \$GITHUB_SHA, which main doesn't hold: nothing was published\..*an owner can delete it/)
  // The dry run (a rehearsal, from any branch) never runs it.
  assert.doesNotMatch(images.slice(images.indexOf('\n  dry-run:\n'), images.indexOf('\n  publish:\n')), /merge-base/)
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
  const secret = `${dry}\n        env:\n          T: \${{ secrets.SOME_TOKEN }}`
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

test("the runner context only in steps: a job's env, if or runs-on with it fails the whole workflow", () => {
  // The base image's first try at a cache folder in the job's env: the run started no job.
  has(workflow(job({ extra: '    env:\n      DEPS: ${{ runner.temp }}/deps-cache' })), /its env uses the runner context/)
  has(workflow(job({ cond: "runner.os == 'Linux'" })), /its if uses the runner context/)
  // In a step it's fine.
  assert.deepEqual(problems(workflow(job({ steps: '      - run: echo hi\n        env:\n          T: ${{ runner.temp }}' }))), [])
  assert.deepEqual(problems(workflow(job({ steps: "      - run: echo hi\n        if: runner.environment == 'github-hosted'" }))), [])
})

test('work started in the background runs under a time limit, records its exit code, and its output is always printed', () => {
  const start = (work = 'timeout -k 30s 8m ./node_modules/.bin/vitest run', errexit = 'set +e; ') =>
    `      - run: ( ${errexit}cd web && ${work} > "$RUNNER_TEMP/vitest.log" 2>&1; echo $? > "$RUNNER_TEMP/vitest.code" ) &`
  const wait = ({ minutes = 10, trap = `trap 'cat "$RUNNER_TEMP/vitest.log"' EXIT`, minutesLast = false } = {}) => [
    '      - run: sh deploy/ci-unit.sh',
    '      - name: Web unit tests (vitest)',
    ...(minutesLast ? [] : [`        timeout-minutes: ${minutes}`]),
    '        run: |',
    `          ${trap}`,
    '          while [ ! -f "$RUNNER_TEMP/vitest.code" ]; do sleep 1; done',
    '          exit "$(cat "$RUNNER_TEMP/vitest.code")"',
    ...(minutesLast ? [`        timeout-minutes: ${minutes}`] : []),
  ]
  const wf = (...lines) => workflow(job({ steps: lines.flat().join('\n') }))
  const untimed = '( set +e; make test-web'
  // The step as ci.yml has it.
  assert.deepEqual(problems(wf(start(), wait())), [])
  // GitHub runs a step as bash -e and the subshell inherits it: a failing
  // vitest left before its exit code was written (#178's push run).
  has(wf(start(undefined, ''), wait()), /without set \+e first/)
  // No time limit, however the step is written.
  has(wf(start('./node_modules/.bin/vitest run'), wait()), /runs without timeout\(1\)/)
  const shapes = [
    ['      - run: |', `          ${untimed} > "$RUNNER_TEMP/vitest.log" 2>&1`, '            echo $? > "$RUNNER_TEMP/vitest.code" ) &'],
    [`      - run: ${untimed} > "$RUNNER_TEMP/vitest.log" 2>&1; echo $? > "$RUNNER_TEMP/vitest.code" ) & # beside the Go tests`],
    [`      - run: ${untimed} >> "$RUNNER_TEMP/vitest.log" 2>&1; echo $? > "$RUNNER_TEMP/vitest.code" ) &`],
    [`      - run: ${untimed} &> "$RUNNER_TEMP/vitest.log"; echo $? > "$RUNNER_TEMP/vitest.code" ) &`],
    [`      - run: ${untimed} > "$RUNNER_TEMP/vitest.txt" 2>&1; echo $? > "$RUNNER_TEMP/vitest.code" ) &`],
    [`      - run: ( set +e; npm test -- --connect-timeout 5 > "$RUNNER_TEMP/vitest.log" 2>&1; echo $? > "$RUNNER_TEMP/vitest.code" ) &`],
  ]
  for (const shape of shapes) has(wf(shape, wait()), /runs without timeout\(1\)/)
  // Stopped no sooner than the waiting step gives up: that step dies first, silent.
  has(wf(start(), wait({ minutes: 8 })), /no sooner than the waiting step's timeout-minutes \(8\)/)
  has(wf(start('timeout 600 make test-web'), wait()), /no sooner than/)
  has(wf(start('timeout --kill-after 30s 15m make test-web'), wait()), /no sooner than/)
  has(wf(start('timeout 15m make test-web'), wait({ minutesLast: true })), /no sooner than/)
  assert.deepEqual(problems(wf(start('timeout 300 make test-web'), wait())), [])
  assert.deepEqual(problems(wf(start('timeout -v --kill-after=30s 8m make test-web'), wait())), [])
  // The output is printed in a trap on EXIT: one in a comment doesn't count.
  has(wf(start(), wait({ trap: 'echo waiting' })), /in a trap on EXIT/)
  has(wf(start(), wait({ trap: `# trap 'cat "$RUNNER_TEMP/vitest.log"' EXIT` })), /in a trap on EXIT/)
  // Background work that writes nothing under $RUNNER_TEMP (the disk clean-up) is left alone.
  assert.deepEqual(
    problems(wf('      - run: |', '          ( sudo rm -rf /opt/ghc', '            touch "$RUNNER_TEMP/room-cleared" ) > /dev/null 2>&1 &')),
    [],
  )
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

test("main's required checks come only from runs that ran them, for every event", () => {
  const required = ["Quick (GitHub's runners)", 'Full (in parts)']
  const q = (s) => s.replaceAll("'", "''")
  // A job named by its own if: the required name exactly when it runs.
  const gated = (id, cond, check, other, { needs = '', status = '' } = {}) =>
    job({ id, cond: `${status}${cond}`, extra: `    name: \${{ (${cond.replace(/\s+/g, ' ')}) && '${q(check)}' || '${q(other)}' }}${needs ? `\n    needs: ${needs}` : ''}` })
  const audit = (jobs) => auditRequiredNames(workflow(jobs), required)
  const QUICK = "github.event_name == 'merge_group' || github.event_name == 'pull_request' && !github.event.pull_request.draft || github.event_name == 'push'"
  const FULL = "github.event_name == 'merge_group' || github.event_name == 'pull_request' && !github.event.pull_request.draft || github.event_name == 'push' && github.ref == 'refs/heads/main'"

  // As ci.yml writes them: fine.
  const good =
    gated('quick', QUICK, required[0], 'Quick (not run here)') +
    gated('full-split', `(${FULL})`, required[1], 'Full (not run here)', { needs: '[quick, full-part]', status: '!cancelled() && ' }) +
    job({ id: 'full-part', extra: '    name: Full, ${{ matrix.part }} ${{ matrix.args }}' })
  assert.deepEqual(audit(good), [])
  assert.deepEqual(requiredCheckCount([{ file: 'ci.yml', text: workflow(good) }], required), [])

  // A plain required name: a run that skips the job would pass for it.
  const plain = (name) => job({ id: 'full-split', cond: FULL, extra: `    name: ${name}` })
  assert.match(audit(plain('Full (in parts)')).join(), /named "Full \(in parts\)", a required check, outright/)
  assert.match(audit(plain('"Full (in parts)"')).join(), /outright/)
  assert.match(audit(plain("'Quick (GitHub''s runners)'")).join(), /outright/)
  // The name's condition isn't the job's if: in some event the skipped job has the required name.
  const draftHole = job({ id: 'full-split', cond: `!cancelled() && (${FULL})`, extra: `    name: \${{ (${FULL.replace(" && !github.event.pull_request.draft", '')}) && 'Full (in parts)' || 'Full (not run here)' }}\n    needs: [quick]` })
  assert.match(audit(draftHole).join(), /under a condition that isn't its if/)
  // The required name on the other side.
  assert.match(audit(job({ id: 'quick', cond: QUICK, extra: `    name: \${{ (${QUICK}) && 'Quick (other)' || '${q(required[0])}' }}` })).join(), /not only when it runs/)
  // The other name is required too.
  assert.match(audit(gated('full-split', QUICK, required[1], required[0])).join(), /not only when it runs/)
  // With needs, but no status function: a failed need skips it under the required name.
  assert.match(audit(gated('full-split', FULL, required[1], 'Full (not run here)', { needs: '[quick]' })).join(), /a failed need would skip it/)
  // No if at all.
  assert.match(audit(job({ id: 'quick', extra: `    name: \${{ (true) && '${q(required[0])}' || 'other' }}` })).join(), /has no if/)

  // Each required check is exactly one job's name.
  assert.match(
    requiredCheckCount([{ file: 'ci.yml', text: workflow(gated('quick', QUICK, required[0], 'Quick (not run here)')) }], required).join(),
    /no job reports "Full \(in parts\)"/,
  )
  const twice = good + gated('again', QUICK, required[1], 'Full (other)')
  assert.match(requiredCheckCount([{ file: 'ci.yml', text: workflow(twice) }], required).join(), /more than one job/)
})

test('trusted: both allow-lists, ours only', () => {
  assert.equal(trusted(GUARD), true)
  assert.equal(trusted(GUARD.split('&&')[0]), false)
  assert.equal(trusted("contains(fromJSON('[\"StayArrwhile/StayArrwhile\"]'), github.repository) && contains(fromJSON('[\"schedule\"]'), github.event_name)"), true)
  assert.equal(trusted("contains(fromJSON('[]'), github.repository) && contains(fromJSON('[\"push\"]'), github.event_name)"), false)
})
