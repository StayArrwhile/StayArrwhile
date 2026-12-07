#!/usr/bin/env node
// Is a change documentation only? Then CI skips Full's long tests (the race
// suite, the browser specs, the security checks), and Full's verdict says
// so and passes (.github/workflows/ci.yml, the changes job). Quick runs in
// full either way, the documentation's own checks included.
//
//   node tools/ci/changes.mjs --event <pull_request|merge_group|push> --base <sha> --head <sha>
//
// "Changed" is a pull request's diff from where it left its base
// (base...head), a merge group's from its base (base..head), and a push's
// before..after (--base is the push's before). Renames count both names.
// A manual run, a push that made its branch, or anything git can't answer
// is never documentation only: everything runs.
//
// CI runs this file as the change's base has it (git show
// <base>:tools/ci/changes.mjs), never the change's own copy, so no change
// decides for itself; a base without it runs everything. So it imports
// nothing but node's own modules, and keeps its arguments: the next
// change's CI calls this copy with them.
//
// Documentation: Markdown anywhere, everything under docs/, and the
// README's pictures (assets/). Except what a build or a test reads, found
// by searching the repo (go:embed, every read of a file in Go, the web
// app's tests and its build, the Dockerfiles, the release tools):
//   docs/brand/               the web app's tests read the wordmark (Wordmark.test.tsx), tools/icons
//                             makes the app's icons from it, and make media writes the README's screens there
//   docs/release-notes-*.md   the Windows bundle copies it into the zip (deploy/windows/build-bundle.ps1),
//                             and the release command checks it
//   docs/releases/            the release command's notes and asset lists
//   internal/                 Markdown there is in the binary (the indexer definitions' README and
//                             NOTICE: //go:embed definitions own)
//   deploy/                   the Windows bundle ships deploy/windows/README.md; the Dockerfiles
//   testdata/                 the tests' own files
//   web/                      the web app's build and tests
import { execFileSync } from 'node:child_process'
import { writeFileSync } from 'node:fs'
import path from 'node:path'
import { pathToFileURL } from 'node:url'

export const DOCUMENTATION = [/\.md$/i, /^docs\//, /^assets\//]
export const READ_BY_BUILD_OR_TESTS = [
  /^docs\/brand\//,
  /^docs\/release-notes-[^/]*\.md$/i,
  /^docs\/releases\//,
  /^internal\//,
  /^indexer-definitions\//, // copied whole into the image (deploy/Dockerfile), its README and NOTICE too
  /^deploy\//,
  /^testdata\//,
  /^web\//,
]

export function isDocumentation(p) {
  return DOCUMENTATION.some((r) => r.test(p)) && !READ_BY_BUILD_OR_TESTS.some((r) => r.test(p))
}

/** { docsOnly, why } for a list of changed paths. */
export function classify(paths) {
  if (!paths.length) return { docsOnly: false, why: 'no changed files could be named, so everything runs' }
  const other = paths.find((p) => !isDocumentation(p))
  if (other) {
    const read = DOCUMENTATION.some((r) => r.test(other))
    return { docsOnly: false, why: `${other} ${read ? 'is read by a build or a test' : "isn't documentation"}, so everything runs` }
  }
  return { docsOnly: true, why: `documentation only (${paths.length} file${paths.length === 1 ? '' : 's'}): the app's tests aren't needed` }
}

const ZERO = /^0+$/

/** git diff's arguments for an event's change, or null when everything must run. */
export function diffRange(event, base, head) {
  if (!base || ZERO.test(base) || !head) return null
  if (event === 'pull_request') return [`${base}...${head}`]
  if (event === 'merge_group' || event === 'push') return [base, head]
  return null
}

/** The changed paths: [] when git can't say. */
export function changedPaths(range, git = (args) => execFileSync('git', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })) {
  try {
    return git(['diff', '--name-only', '--no-renames', '-z', ...range]).split('\0').filter(Boolean)
  } catch {
    return []
  }
}

function argsOf(argv) {
  const out = {}
  for (let i = 0; i < argv.length; i += 2) {
    const m = /^--(event|base|head)$/.exec(argv[i])
    if (!m) throw new Error(`changes: unknown argument ${argv[i]}`)
    out[m[1]] = argv[i + 1] ?? ''
  }
  return out
}

if (process.argv[1] && pathToFileURL(path.resolve(process.argv[1])).href === import.meta.url) {
  const a = argsOf(process.argv.slice(2))
  const range = diffRange(a.event, a.base, a.head)
  const paths = range ? changedPaths(range) : []
  const { docsOnly, why } = range ? classify(paths) : { docsOnly: false, why: `a ${a.event || 'run'} with nothing to compare, so everything runs` }
  console.log(range ? `changes: ${paths.length} file${paths.length === 1 ? '' : 's'} changed (git diff ${range.join(' ')})` : 'changes: no range')
  for (const p of paths.slice(0, 50)) console.log(`  ${isDocumentation(p) ? 'documentation' : 'other        '}  ${p}`)
  if (paths.length > 50) console.log(`  ... and ${paths.length - 50} more`)
  console.log(`changes: ${why}`)
  if (process.env.GITHUB_OUTPUT) writeFileSync(process.env.GITHUB_OUTPUT, `docs_only=${docsOnly}\n`, { flag: 'a' })
  if (process.env.GITHUB_STEP_SUMMARY) writeFileSync(process.env.GITHUB_STEP_SUMMARY, `### What changed\n\n${why}.\n`, { flag: 'a' })
}
