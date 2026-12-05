#!/usr/bin/env node
// The size ratchet (field notes F35 stage 2, item 9): no hand-written file
// grows past its size, and a new one stays under 800 lines. Big files hid
// the audit's bugs (downloads/service.go held four of them).
//
//   node tools/ci/size-ratchet.mjs            check; exit 1 with what to do
//   node tools/ci/size-ratchet.mjs --update   lower the limits of files that
//                                             shrank (never raises one)
//
// tools/ci/sizes.json holds each file over 800 lines and its limit. A file
// that grows past its limit fails, and so does one past 800 lines without
// one: split it. A file that shrank fails until its limit is lowered
// (--update), so the ratchet clicks. Hand-written means the code and
// scripts git tracks, not tests, stories, generated code or test data.
// Run by node --test (tools/ci, in Quick) and by the pre-flight.
import { execFileSync } from 'node:child_process'
import { readFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

export const LIMIT = 800

const here = dirname(fileURLToPath(import.meta.url))
export const ROOT = join(here, '..', '..')
export const BASELINE = join(here, 'sizes.json')

const code = /\.(go|ts|tsx|mjs|js|ps1|sh|css)$/
const skip = [
  /(_test\.go|\.test\.(ts|tsx|mjs|ps1)|\.stories\.tsx)$/, // tests and stories
  /^internal\/db\/gen\//, // sqlc
  /^internal\/api\/gen\//, // oapi-codegen
  /^web\/src\/api\/schema\.d\.ts$/, // openapi-typescript
  /^internal\/webui\/dist\//, // the built web app
  /^testdata\//,
  /^web\/e2e\//, // browser specs
  /^web\/public\//,
]

/** Whether a tracked path is a hand-written file the ratchet counts. */
export function counted(path) {
  return code.test(path) && !skip.some((re) => re.test(path))
}

/** Lines in a file's text, as wc -l counts them for a file ending in a newline. */
export function lines(text) {
  if (text === '') return 0
  const n = text.split('\n').length
  return text.endsWith('\n') ? n - 1 : n
}

/**
 * The verdict for the files' sizes against the limits: problems (each a
 * plain sentence: grown, new and too big, shrank with its limit unlowered)
 * and the limits as --update would write them.
 */
export function verdict(sizes, limits) {
  const problems = []
  const next = {}
  for (const [path, n] of Object.entries(sizes).sort()) {
    const limit = limits[path]
    if (limit === undefined) {
      if (n > LIMIT)
        problems.push(`${path} has ${n} lines; a file over ${LIMIT} lines needs splitting, not a limit (F35).`)
      continue
    }
    if (n > limit) {
      problems.push(`${path} grew to ${n} lines, past its limit of ${limit}: split it, or move what you added into a file of its own.`)
      next[path] = limit
    } else if (n > LIMIT) {
      if (n < limit) problems.push(`${path} shrank to ${n} lines (limit ${limit}): lower its limit with node tools/ci/size-ratchet.mjs --update.`)
      next[path] = n
    } else if (limit !== undefined) {
      problems.push(`${path} is down to ${n} lines, under ${LIMIT}: drop its limit with node tools/ci/size-ratchet.mjs --update.`)
    }
  }
  for (const path of Object.keys(limits).sort()) {
    if (!(path in sizes))
      problems.push(`${path} has a limit but isn't here any more: drop it with node tools/ci/size-ratchet.mjs --update.`)
  }
  return { problems, next }
}

/** Each counted tracked file's line count, read from the working tree. */
export function measure(root = ROOT) {
  const out = execFileSync('git', ['ls-files', '-z'], { cwd: root, encoding: 'utf8', maxBuffer: 64 << 20 })
  const sizes = {}
  for (const path of out.split('\0')) {
    if (!path || !counted(path)) continue
    try {
      sizes[path] = lines(readFileSync(join(root, path), 'utf8'))
    } catch {
      // deleted in the working tree, not yet in the index
    }
  }
  return sizes
}

export function readLimits(file = BASELINE) {
  return JSON.parse(readFileSync(file, 'utf8')).files
}

export function writeLimits(next, file = BASELINE) {
  const body = {
    _comment:
      'The size ratchet (tools/ci/size-ratchet.mjs, F35): each hand-written file over 800 lines and the most it may have. Lowered with --update when a file shrinks; never raised.',
    files: Object.fromEntries(Object.entries(next).sort(([a], [b]) => (a < b ? -1 : 1))),
  }
  writeFileSync(file, JSON.stringify(body, null, 2) + '\n')
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  const limits = readLimits()
  const { problems, next } = verdict(measure(), limits)
  if (process.argv.includes('--update')) {
    // Only ever lower: a grown file keeps its old limit (and still fails).
    for (const [path, n] of Object.entries(next)) if (limits[path] !== undefined && n > limits[path]) next[path] = limits[path]
    writeLimits(next)
    const grown = problems.filter((p) => p.includes(' grew to ') || p.includes('needs splitting'))
    console.log(`tools/ci/sizes.json: ${Object.keys(next).length} files over ${LIMIT} lines.`)
    for (const p of grown) console.log('✕ ' + p)
    process.exit(grown.length ? 1 : 0)
  }
  if (problems.length === 0) {
    console.log(`● File sizes: nothing grew; ${Object.keys(limits).length} files over ${LIMIT} lines hold their limits.`)
    process.exit(0)
  }
  for (const p of problems) console.log('✕ ' + p)
  process.exit(1)
}
