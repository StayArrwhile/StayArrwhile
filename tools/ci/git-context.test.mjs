// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { test } from 'node:test'
import { gitContextArgs } from './git-context.mjs'

const ROOT = new URL('../../', import.meta.url)
const read = (p) => readFileSync(new URL(p, ROOT), 'utf8')

function tree(build) {
  const dir = mkdtempSync(join(tmpdir(), 'stayarr-gitctx-'))
  try {
    return build(dir)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

test('a normal checkout, or none, adds no build context', () => {
  tree((dir) => {
    assert.deepEqual(gitContextArgs(dir), [])
    mkdirSync(join(dir, '.git'))
    assert.deepEqual(gitContextArgs(dir), [])
  })
})

test("a linked worktree adds the main checkout's .git as gitcommon", () => {
  tree((dir) => {
    const main = join(dir, 'main', '.git')
    const wtGit = join(main, 'worktrees', 'side')
    mkdirSync(wtGit, { recursive: true })
    writeFileSync(join(wtGit, 'commondir'), '../..\n')
    writeFileSync(join(wtGit, 'HEAD'), 'ref: refs/heads/work/x\n')
    const wt = join(dir, 'side')
    mkdirSync(wt)
    writeFileSync(join(wt, '.git'), `gitdir: ${wtGit}\n`)
    assert.deepEqual(gitContextArgs(wt), ['--build-context', `gitcommon=${resolve(main)}`])
    // A relative gitdir, as git writes with worktree.useRelativePaths.
    writeFileSync(join(wt, '.git'), 'gitdir: ../main/.git/worktrees/side\n')
    assert.deepEqual(gitContextArgs(wt), ['--build-context', `gitcommon=${resolve(main)}`])
  })
})

test('a .git file that is no linked worktree says so', () => {
  tree((dir) => {
    writeFileSync(join(dir, '.git'), 'nothing here\n')
    assert.throws(() => gitContextArgs(dir), /names no gitdir/)
    mkdirSync(join(dir, 'g'))
    writeFileSync(join(dir, '.git'), `gitdir: ${join(dir, 'g')}\n`)
    assert.throws(() => gitContextArgs(dir), /has no commondir/)
  })
})

test('ci.Dockerfile points a worktree at gitcommon, and every build of it passes the context', () => {
  const df = read('deploy/ci.Dockerfile')
  // The default holds a note, not nothing: BuildKit reused a passed .git for an empty stage.
  assert.match(df.replaceAll('\r\n', '\n'), /^FROM scratch AS gitcommon\nCOPY --from=nogit \/nogit\/ \/$/m)
  assert.match(df, /^COPY --from=gitcommon \/ \/git-common\/$/m)
  assert.match(df, /printf 'gitdir: \/git-common\/worktrees\/%s\\n'/)
  assert.match(df, /&& git rev-parse HEAD$/m, 'the base stage fails at once if git still cannot read the checkout')
  assert.match(read('tools/ci/full-part.mjs'), /\['build', \.\.\.gitContextArgs\(ROOT\), '-f', 'deploy\/ci\.Dockerfile'/)
  assert.match(read('Makefile'), /^\tnode tools\/ci\/git-context\.mjs -f deploy\/ci\.Dockerfile /m)
})
