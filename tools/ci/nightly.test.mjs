// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// The Nightly on GitHub's runners (.github/workflows/nightly.yml): it runs
// everything deploy/ci.Dockerfile's green target runs, in parts that each
// fit one runner, plus the stress run, and nothing on the build PC.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { GREEN_PARTS, handBack, parseArgs, partCommand, runArgs, STRESS_ITERATIONS, STRESS_LOAD, stressScript } from './full-part.mjs'

const read = (p) => readFileSync(new URL(`../../${p}`, import.meta.url), 'utf8').replaceAll('\r\n', '\n')
const nightly = read('.github/workflows/nightly.yml')
const dockerfile = read('deploy/ci.Dockerfile')
const hasSh = spawnSync('sh', ['-c', 'exit 0']).status === 0
const hasJq = spawnSync('jq', ['--version']).status === 0

/** A job's text in the workflow (from its id line to the next job). */
function job(id) {
  const start = nightly.indexOf(`\n  ${id}:\n`)
  assert.ok(start >= 0, `nightly.yml has a ${id} job`)
  const next = nightly.slice(start + 1).search(/\n {2}[a-z][a-z0-9-]*:\n/)
  return next < 0 ? nightly.slice(start) : nightly.slice(start, start + 1 + next)
}
/** The script of a job's only `run: |` step, without its indent. */
function runScript(id) {
  const lines = job(id).split('\n')
  const at = lines.findIndex((l) => /^\s+run: \|$/.test(l))
  assert.ok(at >= 0, `${id} has a run: | step`)
  const body = []
  for (const l of lines.slice(at + 1)) {
    if (l.trim() && !l.startsWith(' '.repeat(10))) break
    body.push(l.slice(10))
  }
  return body.join('\n').trimEnd()
}
/**
 * Runs a job's script in sh with the given env and a stand-in for `gh api`
 * (answers[url] is what gh prints for that path, after its --jq; a missing
 * one fails as an unreachable GitHub would). Returns { status, stdout, output }.
 */
function runJob(id, env, answers = {}) {
  const dir = mkdtempSync(join(tmpdir(), 'stayarr-nightly-'))
  try {
    const out = join(dir, 'output')
    writeFileSync(out, '')
    for (const [i, [url, text]] of Object.entries(answers).entries()) writeFileSync(join(dir, `${i}`), `${url}\n${text}`)
    const d = dir.replaceAll('\\', '/')
    const stub = [
      'gh() {',
      '  for f in "' + d + '"/[0-9]*; do',
      '    if [ "$(head -n 1 "$f")" = "$2" ]; then tail -n +2 "$f"; return 0; fi',
      '  done',
      '  echo "gh: no answer for $2" >&2; return 1',
      '}',
    ].join('\n')
    const r = spawnSync('sh', ['-c', `set -e\n${stub}\n${runScript(id)}`], {
      encoding: 'utf8',
      env: { ...process.env, GITHUB_REPOSITORY: 'o/r', GITHUB_SHA: 'abc', GITHUB_OUTPUT: out.replaceAll('\\', '/'), ...env },
    })
    return { status: r.status, stdout: r.stdout + r.stderr, output: readFileSync(out, 'utf8') }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}
const RUNS = 'repos/o/r/actions/workflows/nightly.yml/runs?head_sha=abc&status=success&per_page=20'
const JOBS = (id) => `repos/o/r/actions/runs/${id}/jobs?filter=latest&per_page=100`

/** The matrix entries of the part job: "race rest", "e2e 1/4", "tenk", … */
function matrixParts() {
  return [...job('part').matchAll(/- \{ part: ([a-z0-9-]+), args: '?([^'}]*?)'? \}/g)].map((m) => `${m[1]} ${m[2]}`.trim())
}

test('every stage the green target needs has a part in the Nightly', () => {
  // The stages green copies a /passed from, and the part that runs each.
  const green = dockerfile.slice(dockerfile.indexOf('FROM base AS green'))
  const stages = [...green.matchAll(/^COPY --from=([a-z0-9-]+) \/passed /gm)].map((m) => m[1])
  assert.ok(stages.length >= 9, stages.join(', '))
  const parts = matrixParts()
  const covers = {
    security: ['security'],
    versions: ['security'], // the security part runs deploy/ci-versions.sh first
    lint: ['lint'],
    race: ['race rest', 'race twice', 'race app0 app1', 'race app2 app3', 'race app4 app5', 'race app6 app7'],
    'race-tenk': ['tenk'],
    long: ['fuzz', 'soak'], // the green stage runs both side by side; the Nightly gives each a runner
    web: ['web'],
    e2e: ['e2e 1/4', 'e2e 2/4', 'e2e 3/4', 'e2e 4/4'],
    budgets: ['budgets'],
  }
  for (const stage of stages) {
    assert.ok(covers[stage], `green's stage ${stage} has no Nightly part: add one to nightly.yml and tools/ci/full-part.mjs`)
    for (const p of covers[stage]) assert.ok(parts.includes(p), `nightly.yml runs ${p} (green's ${stage})`)
  }
  // ci.yml's Full parts are all here too, or what they split: a half of the
  // race suite's rest or second pass is in the whole one, and a share of
  // the browser specs in the Nightly's own shares, which run every spec.
  const ci = read('.github/workflows/ci.yml')
  for (const m of ci.matchAll(/- \{ part: ([a-z0-9-]+), args: '?([^'}]*?)'? \}/g)) {
    const part = `${m[1]} ${m[2]}`.trim()
    assert.ok(nightlyCovers(parts, part), `the Nightly runs ci.yml's Full part "${part}"`)
  }
})

/** Whether the Nightly's parts run what one of ci.yml's Full parts runs. */
function nightlyCovers(parts, part) {
  if (parts.includes(part)) return true
  const half = /^race (rest|twice)[01]$/.exec(part)
  if (half) return parts.includes(`race ${half[1]}`)
  const share = /^e2e \d+\/\d+$/.test(part)
  if (!share) return false
  const n = parts.map((p) => /^e2e \d+\/(\d+)$/.exec(p)?.[1]).find(Boolean)
  return Boolean(n) && Array.from({ length: Number(n) }, (_, i) => `e2e ${i + 1}/${n}`).every((p) => parts.includes(p))
}

test("the Nightly covers ci.yml's Full parts: whole, or split there and whole here", () => {
  const nightly = ['race rest', 'race twice', 'e2e 1/4', 'e2e 2/4', 'e2e 3/4', 'e2e 4/4', 'security']
  for (const p of ['race rest0', 'race rest1', 'race twice0', 'race twice1', 'e2e 1/6', 'e2e 6/6', 'security']) assert.ok(nightlyCovers(nightly, p), p)
  assert.ok(!nightlyCovers(['race twice', 'e2e 1/4', 'e2e 2/4', 'e2e 3/4', 'e2e 4/4'], 'race rest0'), 'a half needs its whole')
  assert.ok(!nightlyCovers(['race rest', 'e2e 1/4', 'e2e 2/4', 'e2e 4/4'], 'e2e 1/6'), 'every share of the specs')
  assert.ok(!nightlyCovers(nightly, 'race app0 app1'), 'anything else by name')
})

test("the green stages and the Nightly's parts run the same scripts", () => {
  for (const part of GREEN_PARTS) assert.equal(partCommand(part).script, `sh deploy/ci-green.sh ${part}`)
  for (const part of ['lint', 'long', 'web', 'budgets']) {
    const stage = dockerfile.slice(dockerfile.indexOf(`FROM base AS ${part}\n`))
    assert.match(stage.slice(0, stage.indexOf('\nFROM ', 1)), new RegExp(`sh deploy/ci-green\\.sh ${part} \\\\`), `ci.Dockerfile's ${part} stage runs deploy/ci-green.sh ${part}`)
  }
  // The long stage is the fuzz and the soak, which the Nightly runs apart.
  const green = readFileSync(new URL('../../deploy/ci-green.sh', import.meta.url), 'utf8')
  assert.match(green, /^ {2}long\)\n {4}sh "\$0" fuzz [^\n]*&\n[\s\S]*?sh "\$0" soak [^\n]*&$/m)
  // Neither leans on go test's default 10-minute timeout.
  assert.match(green, /^ {2}fuzz\)\n {4}go test -count=1 -timeout 30m -run TestFuzzNoPanic/m)
  assert.match(green, /^ {2}soak\)\n {4}STAYARR_SOAK_DAYS=2 go test -count=1 -timeout 30m -run TestSoakAccelerated/m)
  // vitest has no timeout of its own: wherever CI runs it (Quick, the web
  // part, the build PC's vitest stage), timeout(1) stops a run that hangs,
  // with vitest its own child. Under make, make's shell died on the signal,
  // timeout returned at once and a stuck vitest was left running.
  const vitest = /\btimeout -k 30s 8m \.\/node_modules\/\.bin\/vitest run\b/
  for (const file of ['deploy/ci-green.sh', 'deploy/ci.Dockerfile', '.github/workflows/ci.yml']) {
    const lines = read(file)
      .split('\n')
      .filter((l) => !/^\s*#/.test(l))
    assert.ok(lines.some((l) => vitest.test(l)), `${file} runs vitest under timeout(1)`)
    for (const line of lines.filter((l) => /\bmake test-web\b|\bvitest run\b|\bnpm (run )?test\b/.test(l))) {
      assert.match(line, vitest, `${file}: ${line.trim()}`)
    }
  }
  assert.equal(partCommand('tenk').script, 'sh deploy/ci-race.sh tenk')
  assert.match(dockerfile, /FROM base AS race-tenk\n[\s\S]*?sh deploy\/ci-race\.sh tenk/)
})

test("the stress run: shares of internal/app's tests and the rest, three times each, on a starved CPU", () => {
  assert.equal(STRESS_ITERATIONS, 3)
  const app = stressScript('app 2/4', '/out')
  // internal/app's tests listed as deploy/ci-race.sh lists them, every 4th from the 2nd.
  assert.equal(app[0], "go test -race -list '.*' ./internal/app | grep -E '^(Test|Example|Fuzz)' > /tmp/app-tests")
  assert.equal(app[1], "awk -v n=4 -v i=2 'NR % n == i' /tmp/app-tests > /tmp/share")
  assert.equal(app[2], 'test -s /tmp/share', 'an empty share fails, never runs the whole package')
  assert.equal(app.at(-1), `/tmp/stress -out /out -load ${STRESS_LOAD} -n 3 -pkgs ./internal/app -run "^($(paste -sd '|' /tmp/share))\\$"`)
  assert.match(stressScript('app 4/4', '/out')[1], /-v i=0 /, 'the last share takes the rows NR % n == 0')
  assert.deepEqual(stressScript('rest', '/tmp/stress'), [
    `/tmp/stress -out /tmp/stress -load ${STRESS_LOAD} -n 3 -pkgs "$(go list ./... | grep -v '/internal/app$' | paste -sd, -)"`,
  ])
  for (const bad of ['', 'app', 'app 0/4', 'app 5/4']) assert.throws(() => stressScript(bad, '/out'), /stress needs its shard/, bad)
  const s = partCommand('stress', ['app 1/4'], { out: true }).script.split('\n')
  assert.deepEqual(s.slice(0, 2), ['set -e', 'go build -o /tmp/stress ./tools/stress'])
  assert.deepEqual(s.slice(2), stressScript('app 1/4', '/out'))
  assert.match(partCommand('stress', ['rest']).script, /-out \/tmp\/stress /)
  // The matrix: every share of the package once, and the rest.
  const shards = job('stress').match(/shard: \[([^\]]+)\]/)[1].split(',').map((x) => x.trim())
  assert.deepEqual(shards, ['app 1/4', 'app 2/4', 'app 3/4', 'app 4/4', 'rest'])
  const picks = shards.filter((x) => x !== 'rest').map((x) => /-v i=(\d+) /.exec(stressScript(x, '/out')[1])[1])
  assert.deepEqual(picks.map(Number).sort(), [0, 1, 2, 3])
})

test("a part's findings reach this machine through --out", () => {
  assert.deepEqual(parseArgs(['security', '', '--load', 'b.tar', '--out', '/tmp/o']), { part: 'security', args: [''], save: '', load: 'b.tar', out: '/tmp/o', cacheFrom: '', cacheTo: '' })
  assert.throws(() => parseArgs(['security', '--out']), /--out needs a folder/)
  assert.equal(partCommand('security', [], { out: true }).env.SEC_OUT, '/out')
  assert.equal(partCommand('security').env.SEC_OUT, '/tmp/security')
  const args = runArgs({ name: 'n', image: 'i', env: {}, script: 'true', emulate: false, out: '/tmp/o' })
  assert.deepEqual(args.slice(args.indexOf('-v'), args.indexOf('-v') + 2), ['-v', '/tmp/o:/out'])
  assert.ok(!runArgs({ name: 'n', image: 'i', env: {}, script: 'true', emulate: false }).includes('-v'))
  // The container runs as root: /out goes back to this machine's user when the part ends, however it ends.
  assert.equal(handBack('set -e\nfalse', '1001:118'), "trap 'chown -R 1001:118 /out' EXIT\nset -e\nfalse")
  assert.equal(handBack('set -e\nfalse', ''), 'set -e\nfalse')
})

test('the Nightly runs on GitHub\'s runners only, once a commit, and keeps what a release reads', () => {
  assert.doesNotMatch(nightly, /runs-on:[^\n]*self-hosted/)
  assert.doesNotMatch(nightly, /pc-lock/)
  assert.match(nightly, /^ {2}schedule:\n {4}- cron: '30 1 \* \* \*'$/m)
  assert.doesNotMatch(nightly, /^ {2}(push|pull_request):/m)
  // Already green on this commit: not run again (unless asked).
  assert.match(job('green'), /actions\/workflows\/nightly\.yml\/runs\?head_sha=\$GITHUB_SHA&status=success/)
  for (const id of ['base', 'part', 'stress']) assert.match(job(id), /needs\.green\.outputs\.skip != 'true'/, id)
  // The base image once, loaded by every part and shard.
  assert.match(job('base'), /full-part\.mjs base --save/)
  for (const id of ['part', 'stress']) {
    assert.match(job(id), /--load "\$RUNNER_TEMP\/base\/base\.tar"/, id)
    assert.match(job(id), /--out /, id)
  }
  // The security part's findings, for tools/release.ps1.
  assert.match(job('part'), /name: security-\$\{\{ github\.sha \}\}/)
  // The stress findings: .stress is hidden, so the upload must include hidden files.
  assert.match(job('stress'), /path: \.stress\/\n\s+# [^\n]*\n\s+# [^\n]*\n\s+include-hidden-files: true/)
  // The schedule always runs the stress shards (a boolean input is null there).
  assert.match(job('stress'), /github\.event_name == 'schedule' \|\| inputs\.stress/)
  // One verdict, and the nightly image only after it and the stress run, on main.
  assert.match(job('verdict'), /name: Nightly \(everything\)/)
  assert.match(job('images'), /needs: \[verdict, stress\]/)
  assert.match(job('images'), /needs\.verdict\.result == 'success'/)
  assert.match(job('images'), /needs\.stress\.result == 'success'/)
  assert.match(job('images'), /github\.ref == 'refs\/heads\/main'/)
  // The Nightly track starts with v1.0.0: its image needs PUBLISH_NIGHTLY as
  // well as PUBLISH_IMAGES, which stays true for releases alone.
  assert.match(job('images'), /vars\.PUBLISH_IMAGES == 'true'\n\s+&& vars\.PUBLISH_NIGHTLY == 'true'\n/)
})

test('a run without the stress run is never a Nightly, whoever started it', { skip: !hasSh && 'no sh here' }, () => {
  // The verdict reads the stress jobs' result alone: no input or event lets it off.
  assert.doesNotMatch(job('verdict'), /inputs\.|event_name/)
  const verdict = (STRESS, BASE = 'success', PARTS = 'success') => runJob('verdict', { BASE, PARTS, STRESS }).status
  assert.equal(verdict('success'), 0)
  for (const s of ['skipped', 'failure', 'cancelled', '']) assert.equal(verdict(s), 1, `stress ${s || '(none)'}`)
  assert.equal(verdict('success', 'success', 'failure'), 1)
  assert.equal(verdict('success', 'failure', 'skipped'), 1)
  assert.match(runJob('verdict', { BASE: 'success', PARTS: 'success', STRESS: 'skipped' }).stdout, /The stress run is skipped: this run isn't a Nightly/)
})

test('a commit counts as done only for a run whose stress jobs all passed', { skip: !hasSh && 'no sh here' }, () => {
  const skip = (answers, AGAIN = 'false') => {
    const r = runJob('green', { AGAIN }, answers)
    assert.equal(r.status, 0, r.stdout)
    return r.output.trim()
  }
  // No passed run: the Nightly runs.
  assert.equal(skip({ [RUNS]: '' }), 'skip=false')
  // A run that passed with its stress run off (or from before the verdict needed it) doesn't count.
  assert.equal(skip({ [RUNS]: '7', [JOBS(7)]: 'no' }), 'skip=false')
  // One that passed everything does, even after one that didn't.
  assert.equal(skip({ [RUNS]: '7\n8', [JOBS(7)]: 'no', [JOBS(8)]: 'passed' }), 'skip=true')
  assert.match(runJob('green', { AGAIN: 'false' }, { [RUNS]: '8', [JOBS(8)]: 'passed' }).stdout, /A Nightly \(run 8\) already passed abc, its stress run included/)
  // "again" runs it anyway, without asking.
  assert.equal(skip({}, 'true'), 'skip=false')
  // GitHub unreachable, for the list or a run's jobs: the Nightly runs, never skips on a guess.
  assert.equal(skip({}), 'skip=false')
  assert.equal(skip({ [RUNS]: '7' }), 'skip=false')
})

test("the green job's filter: passed only when every Stress job succeeded, and there are some", { skip: !hasJq && 'no jq here (CI has it)' }, () => {
  const filter = /--jq '(\[\.jobs\[\] \| select\(\.name \| startswith\("Stress, "\)\)\][^']*)'/.exec(runScript('green'))[1]
  const jq = (names) => {
    const jobs = names.map(([name, conclusion]) => ({ name, conclusion }))
    const r = spawnSync('jq', ['-r', filter], { input: JSON.stringify({ jobs }), encoding: 'utf8' })
    assert.equal(r.status, 0, r.stderr)
    return r.stdout.trim()
  }
  const parts = [['Everything, lint', 'success'], ['Nightly (everything)', 'success']]
  const shards = ['app 1/4', 'app 2/4', 'app 3/4', 'app 4/4', 'rest'].map((s) => [`Stress, ${s}`, 'success'])
  assert.equal(jq([...parts, ...shards]), 'passed')
  assert.equal(jq(parts), 'no', 'no stress job at all')
  // A matrix job skipped by its if: is one job, its name unexpanded.
  assert.equal(jq([...parts, ['Stress, ${{ matrix.shard }}', 'skipped']]), 'no')
  assert.equal(jq([...parts, ...shards.slice(1), ['Stress, app 1/4', 'failure']]), 'no')
})
