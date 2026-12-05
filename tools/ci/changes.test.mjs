// node --test tools/ci   (CI's Quick tier runs these)
// tools/ci/changes.mjs: which changes are documentation only, so CI can
// skip Full's long tests for them.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { test } from 'node:test'
import { changedPaths, classify, diffRange, isDocumentation } from './changes.mjs'

test('a documentation-only change: Markdown anywhere, docs/, the README pictures', () => {
  const r = classify(['README.md', 'CONTRIBUTING.md', 'docs/releasing.md', 'docs/start-here/install.md', 'assets/showcase/home.webp', 'tools/showcase/README.md', '.github/pull_request_template.md'])
  assert.equal(r.docsOnly, true)
  assert.match(r.why, /^documentation only \(7 files\): the app's tests aren't needed$/)
})

test('a mixed change runs everything (so does a merge group holding a docs pull request and a code one)', () => {
  const r = classify(['README.md', 'internal/api/handlers.go'])
  assert.equal(r.docsOnly, false)
  assert.match(r.why, /^internal\/api\/handlers\.go isn't documentation, so everything runs$/)
  assert.equal(classify(['docs/releasing.md', 'tools/release.ps1']).docsOnly, false)
  assert.equal(classify(['README.md', '.github/workflows/ci.yml']).docsOnly, false)
})

test('documentation a build or a test reads runs everything: docs/brand, embedded Markdown, release notes, ...', () => {
  for (const p of [
    'docs/brand/stayarrwhile-wordmark.svg', // the web app's tests read it
    'docs/brand/README.md',
    'internal/indexers/cardigann/definitions/NOTICE.md', // go:embed
    'docs/release-notes-0.4.5.md', // the Windows bundle copies it
    'release/v0.4.5/notes.md',
    'deploy/windows/README.md', // the bundle ships it
    'testdata/parser/README.md',
    'web/README.md',
  ]) {
    assert.equal(isDocumentation(p), false, p)
    const r = classify(['README.md', p])
    assert.equal(r.docsOnly, false, p)
    assert.match(r.why, /is read by a build or a test, so everything runs$/, p)
  }
  assert.equal(classify(['docs/brand/stayarrwhile-wordmark.svg']).docsOnly, false)
})

test('nothing to compare runs everything: a manual run, a new branch, no files', () => {
  assert.equal(diffRange('workflow_dispatch', 'a', 'b'), null)
  assert.equal(diffRange('schedule', 'a', 'b'), null)
  assert.equal(diffRange('push', '0000000000000000000000000000000000000000', 'b'), null)
  assert.equal(diffRange('pull_request', '', 'b'), null)
  assert.deepEqual(diffRange('pull_request', 'a', 'b'), ['a...b'])
  assert.deepEqual(diffRange('merge_group', 'a', 'b'), ['a', 'b'])
  assert.deepEqual(diffRange('push', 'a', 'b'), ['a', 'b'])
  assert.equal(classify([]).docsOnly, false)
  assert.deepEqual(
    changedPaths(['a', 'b'], () => {
      throw new Error('fatal: bad revision')
    }),
    [],
  )
})

// A real repository: a pull request's change is what it added since it left
// main, not what main did meanwhile; a rename counts both names.
test('the ranges in git: a pull request from where it left main, renames by both names', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'changes-'))
  const git = (...args) => execFileSync('git', ['-C', dir, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim()
  const write = (p, text) => {
    fs.mkdirSync(path.dirname(path.join(dir, p)), { recursive: true })
    fs.writeFileSync(path.join(dir, p), text)
  }
  // As the other tests' fixtures: no signing, no hooks.
  const commit = (...args) => git('-c', 'commit.gpgsign=false', 'commit', '-q', '--no-verify', ...args)
  git('init', '-q', '-b', 'main')
  git('config', 'user.email', 'ci@example.org')
  git('config', 'user.name', 'CI')
  write('README.md', 'one\n')
  write('main.go', 'package main\n')
  git('add', '-A')
  commit('-m', 'one')
  const base = git('rev-parse', 'HEAD')
  git('switch', '-q', '-c', 'work/docs')
  write('README.md', 'two\n')
  commit('-am', 'docs')
  const head = git('rev-parse', 'HEAD')
  git('switch', '-q', 'main')
  write('main.go', 'package main // changed on main meanwhile\n')
  commit('-am', 'code on main')
  const mainNow = git('rev-parse', 'HEAD')
  const inDir = (args) => execFileSync('git', ['-C', dir, ...args], { encoding: 'utf8' })

  assert.deepEqual(changedPaths(diffRange('pull_request', mainNow, head), inDir), ['README.md'])
  assert.equal(classify(changedPaths(diffRange('pull_request', mainNow, head), inDir)).docsOnly, true)
  // The merge group or a push compares the two commits themselves.
  assert.deepEqual(changedPaths(diffRange('push', base, mainNow), inDir), ['main.go'])
  // A code file renamed to Markdown is still a change to code.
  git('mv', 'main.go', 'main.md')
  commit('-m', 'rename')
  assert.deepEqual(changedPaths(diffRange('push', mainNow, git('rev-parse', 'HEAD')), inDir).sort(), ['main.go', 'main.md'])
  fs.rmSync(dir, { recursive: true, force: true })
})
