// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// deploy/ci-tries.sh, the scanners' retry: run in sh with stand-in commands
// (no scanner, no network).
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

const ROOT = fileURLToPath(new URL('../../', import.meta.url))
const hasSh = spawnSync('sh', ['-c', 'exit 0']).status === 0

/**
 * Runs `tries` in sh, from the repo's root as ci-security.sh does, with a
 * stand-in command that exits with the given codes in turn (and counts its
 * runs in a file). Returns { status, stdout, runs }.
 */
function run(ok, codes, { errexit = true } = {}) {
  const dir = mkdtempSync(join(tmpdir(), 'stayarr-tries-'))
  try {
    const count = join(dir, 'runs').replaceAll('\\', '/')
    const script = [
      errexit ? 'set -eu' : 'set -u',
      '. deploy/ci-tries.sh',
      `codes="${codes.join(' ')}"`,
      'scanner() {',
      `  n=$(cat "${count}" 2>/dev/null || echo 0); n=$((n + 1)); echo "$n" > "${count}"`,
      '  set -- $codes; shift $((n - 1)); return "${1:-0}"',
      '}',
      `if tries "${ok}" scanner; then echo RESULT ok; else echo "RESULT failed $?"; fi`,
      // tries leaves the caller's errexit as it found it.
      'case $- in *e*) echo ERREXIT on ;; *) echo ERREXIT off ;; esac',
    ].join('\n')
    const r = spawnSync('sh', ['-c', script], { cwd: ROOT, encoding: 'utf8', env: { ...process.env, TRIES_PAUSE: '0' } })
    let runs = 0
    try {
      runs = Number(readFileSync(join(dir, 'runs'), 'utf8').trim())
    } catch {
      runs = 0
    }
    return { status: r.status, stdout: r.stdout + r.stderr, runs }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

test('a scanner that answers at once runs once', { skip: !hasSh && 'no sh here' }, () => {
  const r = run('0', [0])
  assert.match(r.stdout, /RESULT ok/)
  assert.equal(r.runs, 1)
})

test('an exit code that means it ran is not an error (OSV-Scanner: 1 = found something)', { skip: !hasSh && 'no sh here' }, () => {
  const r = run('0 1', [1])
  assert.match(r.stdout, /RESULT ok/)
  assert.equal(r.runs, 1)
})

test('a dropped connection is tried again, and a later success passes', { skip: !hasSh && 'no sh here' }, () => {
  const r = run('0', [1, 2, 0])
  assert.match(r.stdout, /RESULT ok/)
  assert.equal(r.runs, 3)
  assert.match(r.stdout, /exited 1 \(try 1 of 3\)/)
  assert.match(r.stdout, /exited 2 \(try 2 of 3\)/)
})

test('three failures fail, with the last exit code, and the script goes on to report it', { skip: !hasSh && 'no sh here' }, () => {
  const r = run('0 1', [127, 127, 128])
  assert.match(r.stdout, /RESULT failed 128/)
  assert.match(r.stdout, /failed 3 times \(exit 128\)/)
  assert.equal(r.runs, 3)
  assert.equal(r.status, 0, 'set -e did not end the caller')
})

test("the caller's errexit is left as it was", { skip: !hasSh && 'no sh here' }, () => {
  assert.match(run('0', [3, 0]).stdout, /ERREXIT on/)
  assert.match(run('0', [3, 0], { errexit: false }).stdout, /ERREXIT off/)
})

test('ci-security.sh asks govulncheck and OSV-Scanner through tries, and OSV-Scanner from its offline databases next', () => {
  const sh = readFileSync(join(ROOT, 'deploy', 'ci-security.sh'), 'utf8')
  assert.match(sh, /^\. deploy\/ci-tries\.sh$/m)
  assert.match(sh, /tries 0 govuln\b/)
  assert.match(sh, /tries "0 1" osv\b/)
  assert.match(sh, /tries "0 1" osv --offline-vulnerabilities --download-offline-databases/)
  // A scanner's error can't be swallowed into JSON that reads as clean.
  assert.doesNotMatch(sh, /govulncheck[^\n]*\|\| true/)
  assert.doesNotMatch(sh, /osv-scanner[^\n]*\|\| true/)
})

/**
 * ci-security.sh's npm_audit, run through tries in sh from the repo's root,
 * with a stand-in npm (a shell function) that prints the given documents in
 * turn and exits 1, as npm audit does both for a finding and for a registry
 * it couldn't reach. Returns { stdout, runs, file }.
 */
function npmAudit(docs) {
  const sh = readFileSync(join(ROOT, 'deploy', 'ci-security.sh'), 'utf8').replaceAll('\r\n', '\n')
  const fn = /^npm_audit\(\) \{[\s\S]*?^\}$/m.exec(sh)?.[0]
  assert.ok(fn, 'ci-security.sh defines npm_audit')
  const dir = mkdtempSync(join(tmpdir(), 'stayarr-npm-audit-'))
  try {
    const at = (f) => join(dir, f).replaceAll('\\', '/')
    docs.forEach((d, i) => writeFileSync(join(dir, `doc${i + 1}`), d))
    const script = [
      'set -eu',
      '. deploy/ci-tries.sh',
      'npm() {',
      `  n=$(cat "${at('runs')}" 2>/dev/null || echo 0); n=$((n + 1)); echo "$n" > "${at('runs')}"`,
      `  cat "${at('doc')}$n" 2>/dev/null || cat "${at('doc' + docs.length)}"`,
      '  return 1',
      '}',
      fn,
      `if tries 0 npm_audit "${at('npm-audit.json')}" --omit=dev; then echo RESULT ok; else echo RESULT failed; fi`,
    ].join('\n')
    const r = spawnSync('sh', ['-c', script], { cwd: ROOT, encoding: 'utf8', env: { ...process.env, TRIES_PAUSE: '0' } })
    let runs = 0
    let file = ''
    try {
      runs = Number(readFileSync(join(dir, 'runs'), 'utf8').trim())
      file = readFileSync(join(dir, 'npm-audit.json'), 'utf8')
    } catch {
      // nothing ran
    }
    return { stdout: r.stdout + r.stderr, runs, file }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

const npmError = '{\n  "message": "503 Service Unavailable - POST https://registry.npmjs.org/-/npm/v1/security/advisories/bulk",\n  "error": {"summary": "", "detail": ""}\n}\n'
const npmReport = '{\n  "auditReportVersion": 2,\n  "vulnerabilities": {},\n  "metadata": {}\n}\n'

test("ci-security.sh's npm audit counts only a report: npm's error is tried again, and fails the part", { skip: !hasSh && 'no sh here' }, () => {
  const sh = readFileSync(join(ROOT, 'deploy', 'ci-security.sh'), 'utf8')
  assert.match(sh, /tries 0 npm_audit "\$out\/npm-audit\.json" --omit=dev/)
  assert.match(sh, /tries 0 npm_audit "\$out\/npm-audit-dev\.json"/)
  assert.doesNotMatch(sh, /^\(cd web && npm audit[^\n]*\|\| true$/m, 'an npm audit whose answer nothing reads')
  // The registry answers 503 once, then the report comes: tried again, and passes.
  const again = npmAudit([npmError, npmReport])
  assert.match(again.stdout, /RESULT ok/)
  assert.equal(again.runs, 2)
  assert.match(again.file, /"auditReportVersion"/)
  // A report with findings (npm exits 1 for those too) counts at once.
  assert.equal(npmAudit([npmReport]).runs, 1)
  // The registry never answers: three tries, then the part fails.
  const never = npmAudit([npmError])
  assert.match(never.stdout, /RESULT failed/)
  assert.equal(never.runs, 3)
})
