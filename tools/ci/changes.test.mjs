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
  const r = classify(['README.md', 'CONTRIBUTING.md', 'docs/releasing.md', 'docs/start-here/install.md', 'docs/assets/showcase/home.webp', 'tools/showcase/README.md', '.github/pull_request_template.md'])
  assert.equal(r.docsOnly, true)
  assert.match(r.why, /^documentation only \(7 files\): the app's tests aren't needed$/)
})

test('a mixed change runs everything (a merge group is judged on its own pull request: see ci.yml)', () => {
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
    'docs/releases/v0.4.5/notes.md',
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

/**
 * The tracked files a build reads by name: every //go:embed pattern (from
 * its Go file's folder; a folder means every file under it), and every
 * Dockerfile COPY or ADD source from the build context (not --from another
 * stage). COPY . . copies everything and names nothing, so it's left out.
 */
function readByBuild(tracked, readText) {
  const expand = (pattern) => {
    const re = new RegExp(
      `^${pattern
        .split('/')
        .map((seg) => seg.replace(/[.+^${}()|\\]/g, '\\$&').replaceAll('*', '[^/]*').replaceAll('?', '[^/]'))
        .join('/')}(/.*)?$`,
    )
    return tracked.filter((p) => re.test(p))
  }
  const read = []
  for (const f of tracked.filter((p) => p.endsWith('.go'))) {
    for (const m of readText(f).matchAll(/^\/\/go:embed\s+(.+)$/gm)) {
      for (const pat of m[1].trim().split(/\s+/)) read.push({ by: f, files: expand(path.posix.join(path.posix.dirname(f), pat.replace(/^all:/, ''))) })
    }
  }
  for (const f of tracked.filter((p) => /(^|\/)([^/]*\.)?Dockerfile$/.test(p))) {
    for (const line of readText(f).split(/\r?\n/)) {
      const m = /^\s*(?:COPY|ADD)\s+(.*)$/i.exec(line)
      if (!m || /--from=/.test(m[1])) continue
      const args = m[1].split(/\s+/).filter((a) => a && !a.startsWith('--'))
      for (const src of args.slice(0, -1)) if (src !== '.' && src !== './') read.push({ by: f, files: expand(src.replace(/^\.\//, '').replace(/\/$/, '')) })
    }
  }
  return read
}

test('nothing a build embeds or copies by name is classed as documentation (READ_BY_BUILD_OR_TESTS is complete)', () => {
  const root = path.join(import.meta.dirname, '..', '..')
  const tracked = execFileSync('git', ['ls-files', '-z'], { cwd: root, encoding: 'utf8' }).split('\0').filter(Boolean)
  const read = readByBuild(tracked, (f) => fs.readFileSync(path.join(root, f), 'utf8'))
  // It finds what it should: the migrations, the indexer definitions, the web app's build.
  const all = read.flatMap((r) => r.files)
  for (const want of [/^internal\/db\/migrations\/.+\.sql$/, /^indexer-definitions\/.+\.yml$/, /^internal\/indexers\/cardigann\/own\//, /^web\/package\.json$/]) {
    assert.ok(all.some((p) => want.test(p)), `${want} is read by a build`)
  }
  const docs = read.flatMap((r) => r.files.filter(isDocumentation).map((p) => `${p} (${r.by})`))
  assert.deepEqual(docs, [], 'a build reads these, but tools/ci/changes.mjs calls them documentation: add their folder to READ_BY_BUILD_OR_TESTS')
  // And it would see one: a Dockerfile copying a guide, an embed of a Markdown file outside internal/.
  const fake = ['deploy/x.Dockerfile', 'docs/guide.md', 'tools/x/x.go', 'tools/x/notes.md', 'README.md']
  const text = { 'deploy/x.Dockerfile': 'FROM a AS b\nCOPY --from=b /x /y\nCOPY docs/guide.md /g\nCOPY . .\n', 'tools/x/x.go': 'package x\n\n//go:embed notes.md\nvar notes string\n' }
  const hits = readByBuild(fake, (f) => text[f] ?? '').flatMap((r) => r.files.filter(isDocumentation))
  assert.deepEqual(hits.sort(), ['docs/guide.md', 'tools/x/notes.md'])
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
