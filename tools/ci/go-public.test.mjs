// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// A fake gh stands in for GitHub: nothing here reaches the network.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { ACTIONS_APP_ID, apply, commandLine, main, mainRuleset, plan, REQUIRED_CHECKS, VARIABLES } from './go-public.mjs'

const script = fileURLToPath(new URL('./go-public.mjs', import.meta.url))

/** A fake exec: records each call, answers from a table of handlers. */
function fakeExec(answers = {}) {
  const calls = []
  const exec = (args, input) => {
    calls.push({ args, input: input ? JSON.parse(input) : undefined })
    const key = args.filter((a) => !a.startsWith('-') && a !== 'api').join(' ')
    for (const [pattern, answer] of Object.entries(answers)) {
      if (key.includes(pattern)) return typeof answer === 'function' ? answer(args) : answer
    }
    return { status: 0, stdout: '', stderr: '' }
  }
  return { exec, calls }
}

test('the plan: every setting the flip needs, nothing on the org', () => {
  const calls = plan({ repo: 'o/r' })
  const lines = calls.map((c) => `${c.method} ${c.path}`)
  assert.deepEqual(lines, [
    'PATCH /repos/o/r',
    'PUT /repos/o/r/vulnerability-alerts',
    'PUT /repos/o/r/automated-security-fixes',
    'PUT /repos/o/r/private-vulnerability-reporting',
    'PUT /repos/o/r/actions/permissions',
    'PUT /repos/o/r/actions/permissions/selected-actions',
    'PUT /repos/o/r/actions/permissions/workflow',
    'PUT /repos/o/r/actions/permissions/fork-pr-contributor-approval',
    'POST /repos/o/r/rulesets',
    'POST /repos/o/r/rulesets',
    ...Object.keys(VARIABLES).map((v) => `PATCH /repos/o/r/actions/variables/${v}`),
  ])
  assert.ok(calls.every((c) => c.path.startsWith('/repos/o/r')), 'repo settings only: the org needs the owner')
  const byPath = Object.fromEntries(calls.map((c) => [`${c.method} ${c.path}`, c.body]))
  assert.deepEqual(byPath['PATCH /repos/o/r'].security_and_analysis.secret_scanning_push_protection, { status: 'enabled' })
  assert.equal(byPath['PATCH /repos/o/r'].allow_forking, true)
  assert.deepEqual(byPath['PUT /repos/o/r/actions/permissions/workflow'], { default_workflow_permissions: 'read', can_approve_pull_request_reviews: false })
  assert.equal(byPath['PUT /repos/o/r/actions/permissions/fork-pr-contributor-approval'].approval_policy, 'all_external_contributors')
  assert.equal(byPath['PUT /repos/o/r/actions/permissions'].sha_pinning_required, true)
  assert.equal(VARIABLES.FULL_RUNNER, 'hosted')
  assert.equal(VARIABLES.PUBLISH_IMAGES, 'true')
})

test("main's ruleset: pull requests, Quick and Full by name from Actions, no force-push or deletion", () => {
  const rs = mainRuleset()
  assert.deepEqual(rs.conditions.ref_name.include, ['~DEFAULT_BRANCH'])
  const types = rs.rules.map((r) => r.type)
  assert.deepEqual(types, ['deletion', 'non_fast_forward', 'pull_request', 'required_status_checks'])
  const checks = rs.rules.find((r) => r.type === 'required_status_checks').parameters.required_status_checks
  assert.deepEqual(checks, REQUIRED_CHECKS.map((context) => ({ context, integration_id: ACTIONS_APP_ID })))
  assert.deepEqual(
    checks.map((c) => c.context),
    ["Quick (GitHub's runners)", 'Full (in parts)'],
  )
  assert.ok(mainRuleset({ linearHistory: true }).rules.some((r) => r.type === 'required_linear_history'))
  assert.equal(rs.bypass_actors[0].actor_type, 'OrganizationAdmin')
})

test('the readme-overhaul branch goes only when asked', () => {
  assert.ok(!plan().some((c) => c.method === 'DELETE'))
  const del = plan({ deleteReadmeOverhaul: true }).at(-1)
  assert.equal(`${del.method} ${del.path}`, 'DELETE /repos/StayArrwhile/StayArrwhile/git/refs/heads/readme-overhaul')
})

test('a dry run prints every call and makes none', () => {
  const { exec, calls } = fakeExec()
  const out = []
  assert.equal(main(['--repo', 'o/r'], { exec, log: (s) => out.push(s) }), 0)
  assert.equal(calls.length, 0)
  const text = out.join('\n')
  for (const c of plan({ repo: 'o/r' })) assert.ok(text.includes(`gh api --method ${c.method} ${c.path}`), c.path)
  assert.match(text, /a dry run/)
  assert.match(text, /runner group/)
  assert.match(text, /Social preview/)
  assert.match(text, /DOCKERHUB_TOKEN/)
})

test('--apply refuses a repo that is still private, and changes nothing', () => {
  const { exec, calls } = fakeExec({ 'repos/o/r': { status: 0, stdout: 'private\n', stderr: '' } })
  const out = []
  assert.equal(main(['--repo', 'o/r', '--apply'], { exec, log: (s) => out.push(s) }), 1)
  assert.equal(calls.length, 1)
  assert.match(out.join('\n'), /is private, not public/)
})

test('--apply on a public repo makes every call, sets new variables, and replaces a ruleset of the same name', () => {
  const { exec, calls } = fakeExec({
    'repos/o/r/rulesets': (args) =>
      args.includes('--jq') ? { status: 0, stdout: args.at(-1).includes('"main"') ? '42\n' : '', stderr: '' } : { status: 0, stdout: '{}', stderr: '' },
    'repos/o/r/actions/variables/': (args) =>
      args.includes('PATCH') ? { status: 1, stdout: '', stderr: 'gh: Not Found (HTTP 404)' } : { status: 0, stdout: '', stderr: '' },
    'repos/o/r': (args) => (args.includes('--jq') ? { status: 0, stdout: 'public\n', stderr: '' } : { status: 0, stdout: '{}', stderr: '' }),
  })
  const out = []
  assert.equal(main(['--repo', 'o/r', '--apply', '--delete-readme-overhaul'], { exec, log: (s) => out.push(s) }), 0)
  const made = calls.filter((c) => c.args.includes('--method')).map((c) => `${c.args[2]} ${c.args[3]}`)
  assert.ok(made.includes('PUT /repos/o/r/rulesets/42'), 'the main ruleset is replaced')
  assert.ok(made.includes('POST /repos/o/r/rulesets'), 'the tag ruleset is new')
  for (const v of Object.keys(VARIABLES)) assert.ok(made.includes(`PATCH /repos/o/r/actions/variables/${v}`))
  assert.equal(made.filter((m) => m === 'POST /repos/o/r/actions/variables').length, Object.keys(VARIABLES).length)
  assert.ok(made.includes('DELETE /repos/o/r/git/refs/heads/readme-overhaul'))
  const ruleset = calls.find((c) => c.args[3] === '/repos/o/r/rulesets/42')
  assert.equal(ruleset.input.name, 'main')
  assert.match(out.join('\n'), /All \d+ settings are made/)
})

test('a failing call is reported, the rest still run', () => {
  const { exec } = fakeExec({
    'private-vulnerability-reporting': { status: 1, stdout: '', stderr: 'gh: Forbidden (HTTP 403)' },
    'repos/o/r': (args) => (args.includes('--jq') ? { status: 0, stdout: 'public\n', stderr: '' } : { status: 0, stdout: '', stderr: '' }),
  })
  const out = []
  assert.equal(main(['--repo', 'o/r', '--apply'], { exec, log: (s) => out.push(s) }), 1)
  const text = out.join('\n')
  assert.match(text, /✕ PUT \/repos\/o\/r\/private-vulnerability-reporting/)
  assert.match(text, /● PUT \/repos\/o\/r\/actions\/permissions\/workflow/)
  assert.match(text, /1 of \d+ calls failed/)
})

test('the command line shows the body it sends', () => {
  const line = commandLine({ method: 'PUT', path: '/x', body: { a: 1 } })
  assert.match(line, /^gh api --method PUT \/x --input - <<'JSON'\n\{\n {2}"a": 1\n\}\nJSON$/)
  assert.equal(commandLine({ method: 'PUT', path: '/y' }), 'gh api --method PUT /y')
  const { exec, calls } = fakeExec()
  apply({ method: 'PUT', path: '/y' }, exec)
  assert.deepEqual(calls[0].args, ['api', '--method', 'PUT', '/y'])
})

test('the command line tool runs a fake gh named by GO_PUBLIC_GH', () => {
  const dir = mkdtempSync(join(tmpdir(), 'stayarr-gopublic-'))
  try {
    const log = join(dir, 'calls.jsonl')
    const fake = join(dir, 'gh.mjs')
    writeFileSync(
      fake,
      [
        "import { appendFileSync, readFileSync } from 'node:fs'",
        'const args = process.argv.slice(2)',
        `appendFileSync(${JSON.stringify(log)}, JSON.stringify(args) + '\\n')`,
        "if (args.includes('--jq') && args.at(-1) === '.visibility') { console.log('private'); process.exit(0) }",
      ].join('\n'),
    )
    const dry = spawnSync(process.execPath, [script], { encoding: 'utf8', env: { ...process.env, GO_PUBLIC_GH: fake } })
    assert.equal(dry.status, 0, dry.stderr)
    assert.match(dry.stdout, /gh api --method PUT \/repos\/StayArrwhile\/StayArrwhile\/actions\/permissions\/workflow/)
    const real = spawnSync(process.execPath, [script, '--apply'], { encoding: 'utf8', env: { ...process.env, GO_PUBLIC_GH: fake } })
    assert.equal(real.status, 1)
    assert.match(real.stdout, /is private, not public/)
    const seen = readFileSync(log, 'utf8').trim().split('\n').map((l) => JSON.parse(l))
    assert.deepEqual(seen, [['api', '/repos/StayArrwhile/StayArrwhile', '--jq', '.visibility']])
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})
