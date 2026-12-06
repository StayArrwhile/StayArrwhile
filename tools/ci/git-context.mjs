#!/usr/bin/env node
// docker build for deploy/ci.Dockerfile from a linked git worktree too.
//
//   node tools/ci/git-context.mjs <docker build arguments…>
//
// CI reads git inside the build (gen-check's diff, the commit it records).
// In a linked worktree .git is a file naming the worktree's folder inside the
// main checkout's .git, a host path the build can't see, so the build failed
// at its first git command. This adds that .git as the build context
// "gitcommon" (deploy/ci.Dockerfile points the worktree at it); from a normal
// checkout it adds nothing. make ci and tools/ci/full-part.mjs build through it.
import { spawnSync } from 'node:child_process'
import { readFileSync, statSync } from 'node:fs'
import { dirname, isAbsolute, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..', '..')

/**
 * The extra docker build arguments for a checkout at root: [] for a normal
 * one, ['--build-context', 'gitcommon=<main .git>'] for a linked worktree.
 */
export function gitContextArgs(root = ROOT) {
  const dotgit = join(root, '.git')
  let isFile = false
  try {
    isFile = statSync(dotgit).isFile()
  } catch {
    return []
  }
  if (!isFile) return []
  const m = /^gitdir:\s*(.+?)\s*$/m.exec(readFileSync(dotgit, 'utf8'))
  if (!m) throw new Error(`${dotgit} is a file but names no gitdir`)
  const gitdir = isAbsolute(m[1]) ? m[1] : resolve(root, m[1])
  // <main .git>/worktrees/<name>: its commondir file says where the main .git is ("../..").
  let common
  try {
    common = resolve(gitdir, readFileSync(join(gitdir, 'commondir'), 'utf8').trim())
  } catch {
    throw new Error(`${gitdir} has no commondir: is this a linked worktree of a git checkout?`)
  }
  return ['--build-context', `gitcommon=${common}`]
}

function main(argv = process.argv.slice(2)) {
  const args = ['build', ...gitContextArgs(), ...argv]
  const r = spawnSync('docker', args, { cwd: ROOT, stdio: 'inherit' })
  return r.status ?? 1
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) process.exit(main())
