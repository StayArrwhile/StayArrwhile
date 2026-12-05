// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// Everything here is invented: a throwaway repository in a temp folder, a
// temp details list, documentation addresses (192.0.2.x). Nothing real is read.
import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { addedLines, loadOwnerDetails, outgoingCommits, scanPush } from './owner-details.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const who = { GIT_AUTHOR_NAME: 'Test Dev', GIT_AUTHOR_EMAIL: 'dev@example.invalid', GIT_COMMITTER_NAME: 'Test Dev', GIT_COMMITTER_EMAIL: 'dev@example.invalid' }
let dir
const git = (args) => execFileSync('git', args, { cwd: dir, encoding: 'utf8', env: { ...process.env, ...who } }).trim()
const write = (file, text) => {
  mkdirSync(dirname(join(dir, file)), { recursive: true })
  writeFileSync(join(dir, file), text)
}
const commit = (message) => {
  git(['add', '-A'])
  git(['-c', 'commit.gpgsign=false', 'commit', '-q', '--no-verify', '-m', message])
  return git(['rev-parse', 'HEAD'])
}
const ZERO = '0'.repeat(40)
const pushLine = (sha, remoteSha = ZERO) => `refs/heads/work/x ${sha} refs/heads/work/x ${remoteSha}\n`

// The invented details: a share name, a documentation address, a share path.
const LIST = '# a comment\n\nInventedShareName\n192.0.2.44\n\\\\fakenas\\fakemedia\nab\n'
const VALUES = ['InventedShareName', '192.0.2.44', 'fakenas', 'fakemedia']
let details
const sha = {}

before(() => {
  dir = mkdtempSync(join(tmpdir(), 'stayarr-prepush-'))
  git(['init', '-q', '-b', 'main'])
  write('old.txt', 'already pushed: 192.0.2.44\n')
  sha.base = commit('docs: already on origin')
  git(['update-ref', 'refs/remotes/origin/main', sha.base])
  git(['checkout', '-q', '-b', 'work/x'])
  write('.dev/owner-details.txt', LIST)
  writeFileSync(join(dir, '.git', 'info', 'exclude'), '.dev/\n')
  write('notes.md', 'line one\nthe share is on inventedsharename\nline three\n')
  write('old.txt', 'already pushed: 192.0.2.10\n') // removes the value: not a hit
  sha.one = commit('docs: notes')
  write('src/config.go', 'package x\n\nconst a = 1\nconst share = `\\\\fakenas\\fakemedia\\films`\n')
  write('fakemedia-paths.txt', 'nothing here\n')
  sha.two = commit('src: config')
  details = loadOwnerDetails({ repo: dir, extraFile: join(dir, '.dev', 'owner-details.txt'), installEnv: '', userName: 'tester-invented', addresses: ['192.0.2.7'] })
})
after(() => rmSync(dir, { recursive: true, force: true }))

test('the details are the list (comments, blanks and short lines dropped) plus what the PC knows', () => {
  const values = details.map((d) => d.value)
  for (const v of ['InventedShareName', '192.0.2.44', '\\\\fakenas\\fakemedia', 'fakenas', 'fakemedia', '//fakenas/fakemedia', 'tester-invented', '192.0.2.7', 'dev@example.invalid']) {
    assert.ok(values.includes(v), `${v} should be a detail`)
  }
  assert.ok(!values.includes('ab'), 'lines under 3 characters are dropped')
  assert.ok(!values.some((v) => v.startsWith('#')), 'comments are dropped')
})

test('the outgoing commits are those no remote-tracking branch has', () => {
  assert.deepEqual(outgoingCommits(dir, pushLine(sha.two)), [sha.two, sha.one])
  assert.deepEqual(outgoingCommits(dir, pushLine(sha.two, sha.one)), [sha.two])
  assert.deepEqual(outgoingCommits(dir, `(delete) ${ZERO} refs/heads/work/x ${sha.one}\n`), [])
})

test('added lines carry their new line numbers; removed lines are not scanned', () => {
  const lines = addedLines(dir, sha.one)
  assert.ok(lines.some((l) => l.file === 'notes.md' && l.line === 2 && /inventedsharename/.test(l.text)))
  assert.ok(lines.some((l) => l.file === 'notes.md' && l.line === 0))
  assert.ok(!lines.some((l) => /192\.0\.2\.44/.test(l.text)), 'the removed line is not an added one')
})

test('a push is scanned: lines and file names, case ignored', () => {
  const { commits, hits } = scanPush(dir, pushLine(sha.two), details)
  assert.equal(commits, 2)
  const at = hits.map((h) => `${h.commit.slice(0, 7)} ${h.file}:${h.line}`)
  assert.ok(at.includes(`${sha.one.slice(0, 7)} notes.md:2`), at.join('\n'))
  assert.ok(at.includes(`${sha.two.slice(0, 7)} src/config.go:4`), at.join('\n'))
  const nameHit = hits.find((h) => h.commit === sha.two && h.line === 0)
  assert.ok(nameHit, at.join('\n'))
  assert.match(nameHit.file, /^\(file \d of git show --name-only [0-9a-f]{7}\)$/, 'a name that holds a detail is not printed')
  assert.match(nameHit.what, /in the file's name/)
  assert.ok(!hits.some((h) => h.file === 'old.txt'), 'the pushed value in old.txt was already on origin')
})

test("a merge's own additions are scanned, not what it brings in", () => {
  git(['checkout', '-q', '-b', 'side', sha.base])
  write('side.txt', 'side work\n')
  commit('side: work')
  git(['checkout', '-q', 'work/x'])
  git(['merge', '-q', '--no-ff', '--no-commit', 'side'])
  write('side.txt', 'side work\nadded in the merge: 192.0.2.44\n')
  const merge = commit("Merge branch 'side' into work/x")
  const { hits } = scanPush(dir, pushLine(merge, sha.two), details)
  assert.ok(hits.some((h) => h.commit === merge && h.file === 'side.txt' && h.line === 2), JSON.stringify(hits))
})

test('the hook stops the push and never prints a value', () => {
  const r = spawnSync(process.execPath, [join(here, 'pre-push.mjs'), 'origin', 'https://example.invalid/repo.git'], { cwd: dir, input: pushLine(sha.two), encoding: 'utf8' })
  assert.equal(r.status, 1, r.stderr)
  assert.match(r.stderr, /the push is stopped/)
  assert.match(r.stderr, /notes\.md:2: a line of \.dev\\owner-details\.txt/)
  for (const v of VALUES) assert.ok(!r.stderr.toLowerCase().includes(v.toLowerCase()), `the output names ${v}`)
})

test('without the details file the hook says so and lets the push through', () => {
  rmSync(join(dir, '.dev'), { recursive: true, force: true })
  const r = spawnSync(process.execPath, [join(here, 'pre-push.mjs'), 'origin', 'https://example.invalid/repo.git'], { cwd: dir, input: pushLine(sha.two), encoding: 'utf8' })
  assert.equal(r.status, 0, r.stderr)
  assert.match(r.stderr, /owner-details\.txt .*didn't run/)
})
