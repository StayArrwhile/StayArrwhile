// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// The Nightly on GitHub's runners (.github/workflows/nightly.yml): it runs
// everything deploy/ci.Dockerfile's green target runs, in parts that each
// fit one runner, plus the stress run, and nothing on the build PC.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { GREEN_PARTS, parseArgs, partCommand, runArgs, STRESS_LOAD, stressArgs } from './full-part.mjs'

const read = (p) => readFileSync(new URL(`../../${p}`, import.meta.url), 'utf8').replaceAll('\r\n', '\n')
const nightly = read('.github/workflows/nightly.yml')
const dockerfile = read('deploy/ci.Dockerfile')

/** A job's text in the workflow (from its id line to the next job). */
function job(id) {
  const start = nightly.indexOf(`\n  ${id}:\n`)
  assert.ok(start >= 0, `nightly.yml has a ${id} job`)
  const next = nightly.slice(start + 1).search(/\n {2}[a-z][a-z0-9-]*:\n/)
  return next < 0 ? nightly.slice(start) : nightly.slice(start, start + 1 + next)
}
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
  // ci.yml's Full parts are all here too.
  const ci = read('.github/workflows/ci.yml')
  for (const m of ci.matchAll(/- \{ part: ([a-z0-9-]+), args: '?([^'}]*?)'? \}/g)) assert.ok(parts.includes(`${m[1]} ${m[2]}`.trim()), `${m[1]} ${m[2]}`)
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
  assert.equal(partCommand('tenk').script, 'sh deploy/ci-race.sh tenk')
  assert.match(dockerfile, /FROM base AS race-tenk\n[\s\S]*?sh deploy\/ci-race\.sh tenk/)
})

test('the stress run: internal/app once a shard, the rest three times, on a starved CPU', () => {
  assert.equal(stressArgs('app 2/3'), '-n 1 -pkgs ./internal/app')
  assert.match(stressArgs('rest'), /^-n 3 -pkgs "\$\(go list \.\/\.\.\. \| grep -v '\/internal\/app\$'/)
  assert.throws(() => stressArgs(''), /stress needs its shard/)
  assert.throws(() => stressArgs('app'), /stress needs its shard/)
  const s = partCommand('stress', ['app 1/3'], { out: true }).script
  assert.match(s, /go build -o \/tmp\/stress \.\/tools\/stress/)
  assert.match(s, new RegExp(`/tmp/stress -out /out -load ${STRESS_LOAD} -n 1 -pkgs \\./internal/app`))
  assert.match(partCommand('stress', ['rest']).script, /-out \/tmp\/stress /)
  const shards = job('stress').match(/shard: \[([^\]]+)\]/)[1].split(',').map((x) => x.trim())
  assert.deepEqual(shards, ['app 1/3', 'app 2/3', 'app 3/3', 'rest'])
  for (const sh of shards) assert.doesNotThrow(() => stressArgs(sh), sh)
})

test("a part's findings reach this machine through --out", () => {
  assert.deepEqual(parseArgs(['security', '', '--load', 'b.tar', '--out', '/tmp/o']), { part: 'security', args: [''], save: '', load: 'b.tar', out: '/tmp/o' })
  assert.throws(() => parseArgs(['security', '--out']), /--out needs a folder/)
  assert.equal(partCommand('security', [], { out: true }).env.SEC_OUT, '/out')
  assert.equal(partCommand('security').env.SEC_OUT, '/tmp/security')
  const args = runArgs({ name: 'n', image: 'i', env: {}, script: 'true', emulate: false, out: '/tmp/o' })
  assert.deepEqual(args.slice(args.indexOf('-v'), args.indexOf('-v') + 2), ['-v', '/tmp/o:/out'])
  assert.ok(!runArgs({ name: 'n', image: 'i', env: {}, script: 'true', emulate: false }).includes('-v'))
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
  // One verdict, and the nightly image only after it, on main.
  assert.match(job('verdict'), /name: Nightly \(everything\)/)
  assert.match(job('images'), /needs: verdict/)
  assert.match(job('images'), /needs\.verdict\.result == 'success'/)
  assert.match(job('images'), /github\.ref == 'refs\/heads\/main'/)
})
