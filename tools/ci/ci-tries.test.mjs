// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// deploy/ci-tries.sh, the scanners' retry: run in sh with stand-in commands
// (no scanner, no network).
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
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
