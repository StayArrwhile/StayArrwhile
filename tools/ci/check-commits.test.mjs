// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// A throwaway repository in a temp folder, with invented authors.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { REFS_FILE } from '../githooks/commit-rules.mjs'
import { checkRange, modeAt, RULES_FILE } from './check-commits.mjs'

let dir
const people = {
  dev: { GIT_AUTHOR_NAME: 'Test Dev', GIT_AUTHOR_EMAIL: 'dev@example.invalid' },
  bot: { GIT_AUTHOR_NAME: 'dependabot[bot]', GIT_AUTHOR_EMAIL: '49699333+dependabot[bot]@users.noreply.github.com' },
}
const git = (args, who = people.dev) =>
  execFileSync('git', args, {
    cwd: dir,
    encoding: 'utf8',
    env: { ...process.env, ...who, GIT_COMMITTER_NAME: who.GIT_AUTHOR_NAME, GIT_COMMITTER_EMAIL: who.GIT_AUTHOR_EMAIL },
  }).trim()
const commit = (message, file, who) => {
  writeFileSync(join(dir, file), `${message}\n${Math.random()}\n`)
  git(['add', '-A'])
  git(['-c', 'commit.gpgsign=false', 'commit', '-q', '--no-verify', '-m', message], who)
  return git(['rev-parse', 'HEAD'])
}

const sha = {}
before(() => {
  dir = mkdtempSync(join(tmpdir(), 'stayarr-commits-'))
  git(['init', '-q', '-b', 'main'])
  sha.old = commit('Old style subject from before the standard existed, far longer than seventy-two', 'a.txt')
  mkdirSync(join(dir, 'tools', 'githooks'), { recursive: true })
  writeFileSync(join(dir, RULES_FILE), '// rules\n')
  sha.adds = commit('f35: the commit standard', 'b.txt')
  // A branch on "origin" (a remote-tracking ref, as CI's full checkout has).
  git(['update-ref', 'refs/remotes/origin/main', sha.adds])
  git(['checkout', '-q', '-b', 'work/x'])
  sha.good = commit('ci: a good one', 'c.txt')
  sha.bad = commit('Bad subject', 'd.txt')
  sha.bot = commit('Bump x from 1 to 2\n\nCo-authored-by: Upstream <u@example.invalid>', 'e.txt', people.bot)

  // The references mode flips part way along work/y: each commit is judged
  // by the config in its own tree.
  git(['checkout', '-q', '-b', 'work/y', sha.adds])
  sha.item = commit('ci: one\n\nItem 141. Before the flip.', 'f.txt')
  writeFileSync(join(dir, REFS_FILE), '{ "refs": "issues" }\n')
  sha.flip = commit('ci: bodies cite public issues', 'g.txt')
  sha.itemAfter = commit('ci: two\n\nItem 142. After the flip.', 'h.txt')
  sha.issue = commit('ci: three\n\nFixes #3. After the flip.\n#4 starts a line, as git keeps it.', 'i.txt')
})
after(() => rmSync(dir, { recursive: true, force: true }))

test("each commit is judged by its own tree's references mode", () => {
  assert.equal(modeAt(dir, sha.item, {}), 'items')
  assert.equal(modeAt(dir, sha.flip, {}), 'issues')
  const r = checkRange(dir, { before: sha.adds, sha: sha.issue, branch: 'work/y' }, {})
  assert.equal(r.checked, 4)
  assert.deepEqual(
    r.failures.map((f) => [f.commit, f.mode]),
    [[sha.itemAfter, 'issues']],
  )
  assert.match(r.failures[0].problems.join('\n'), /cites an item number \("Item 142"\)/)
})

test('STAYARR_COMMIT_REFS judges every commit in that mode', () => {
  const issues = checkRange(dir, { before: sha.adds, sha: sha.issue, branch: 'work/y' }, { STAYARR_COMMIT_REFS: 'issues' })
  assert.deepEqual(
    issues.failures.map((f) => f.commit),
    [sha.item, sha.itemAfter],
  )
  const items = checkRange(dir, { before: sha.adds, sha: sha.issue, branch: 'work/y' }, { STAYARR_COMMIT_REFS: 'items' })
  assert.equal(items.failures.length, 0)
})

test('the pushed range is checked, and a bad subject fails', () => {
  const r = checkRange(dir, { before: sha.adds, sha: sha.bot, branch: 'work/x' })
  assert.equal(r.total, 3)
  assert.equal(r.checked, 2)
  assert.equal(r.bots, 1)
  assert.deepEqual(
    r.failures.map((f) => f.commit),
    [sha.bad],
  )
})

test('a new branch (before all zeros) checks only what no other branch has', () => {
  const r = checkRange(dir, { before: '0'.repeat(40), sha: sha.good, branch: 'work/x' })
  assert.equal(r.total, 1)
  assert.equal(r.failures.length, 0)
})

test("an unknown before is treated as a new branch", () => {
  const r = checkRange(dir, { before: 'f'.repeat(40), sha: sha.bad, branch: 'work/x' })
  assert.equal(r.total, 2)
  assert.equal(r.failures.length, 1)
})

test('commits older than the standard are never checked', () => {
  const r = checkRange(dir, { before: '', sha: sha.adds, branch: 'main' })
  // origin/main is this branch, so both commits count as new; the old one is skipped.
  assert.equal(r.total, 2)
  assert.equal(r.older, 1)
  assert.equal(r.checked, 1)
  assert.equal(r.failures.length, 0)
})
