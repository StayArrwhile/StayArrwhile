#!/usr/bin/env node
// CI's check of the commit standard (field notes F35, item 1) over a pushed
// range, the same rules as the commit-msg hook (tools/githooks/commit-rules.mjs).
//
//   node tools/ci/check-commits.mjs --before <sha> --sha <sha> [--branch <name>]
//
// --before is the push's previous tip (github.event.before), or a pull
// request's base (github.event.pull_request.base.sha). When it is all
// zeros (a new branch) or unknown here, only the new commits are checked:
// those no other branch on origin has.
//
// Never checked:
//   - commits older than the check: a commit whose tree doesn't have
//     tools/githooks/commit-rules.mjs predates the standard, and history
//     stays as it is;
//   - Dependabot's commits: GitHub's bot writes its own messages (with a
//     "deps" prefix, .github/dependabot.yml), and their bodies quote the
//     upstream changelogs, co-author lines and all.
//
// Each commit is judged by the references mode in its own tree
// (tools/githooks/commit-standard.json: items, or issues once the code is
// public), so the flip never fails the commits made before it.
// STAYARR_COMMIT_REFS overrides it for every commit.
import { execFileSync } from 'node:child_process'
import { pathToFileURL } from 'node:url'
import { checkMessage, explain, REFS_FILE, resolveMode } from '../githooks/commit-rules.mjs'

export const RULES_FILE = 'tools/githooks/commit-rules.mjs'
const ZEROS = /^0+$/

function git(cwd, args) {
  return execFileSync('git', args, { cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
}
function ok(cwd, args) {
  try {
    git(cwd, args)
    return true
  } catch {
    return false
  }
}

/** The commits to check, oldest first, and how the range was chosen. */
export function pushedCommits(cwd, { before, sha, branch }) {
  let args
  let how
  if (before && !ZEROS.test(before) && ok(cwd, ['cat-file', '-e', `${before}^{commit}`])) {
    args = [`${before}..${sha}`]
    how = `${before.slice(0, 7)}..${sha.slice(0, 7)}`
  } else {
    const others = git(cwd, ['for-each-ref', '--format=%(refname)', 'refs/remotes/origin'])
      .split('\n')
      .filter((r) => r && r !== 'refs/remotes/origin/HEAD' && (!branch || r !== `refs/remotes/origin/${branch}`))
    args = [sha, '--not', ...others]
    how = `the commits of ${sha.slice(0, 7)} no other branch on origin has (${others.length} branches)`
  }
  const list = git(cwd, ['rev-list', '--reverse', ...args])
    .split('\n')
    .filter(Boolean)
  return { list, how }
}

/** Whether a commit is under the standard: its tree has the rules. */
export function underStandard(cwd, commit) {
  return git(cwd, ['ls-tree', '--name-only', commit, '--', RULES_FILE]).trim() !== ''
}

/** The references mode a commit's own tree names (items when it has no config). */
export function modeAt(cwd, commit, env = process.env) {
  let text = null
  try {
    text = git(cwd, ['show', `${commit}:${REFS_FILE}`])
  } catch {
    // No config in that commit.
  }
  return resolveMode(text, env)
}

export function isDependabot(cwd, commit) {
  const who = git(cwd, ['log', '-1', '--format=%an%n%ae', commit])
  return /dependabot\[bot\]/i.test(who)
}

/** Checks a range; returns { checked, skipped, failures: [{ commit, subject, problems }] }. */
export function checkRange(cwd, opts, env = process.env) {
  const { list, how } = pushedCommits(cwd, opts)
  const failures = []
  let checked = 0
  let older = 0
  let bots = 0
  for (const c of list) {
    if (!underStandard(cwd, c)) {
      older++
      continue
    }
    if (isDependabot(cwd, c)) {
      bots++
      continue
    }
    checked++
    const message = git(cwd, ['log', '-1', '--format=%B', c])
    const mode = modeAt(cwd, c, env)
    const problems = checkMessage(message, { mode, stored: true })
    if (problems.length) failures.push({ commit: c, subject: message.split('\n')[0], problems, mode })
  }
  return { how, total: list.length, checked, older, bots, failures }
}

function main() {
  const args = process.argv.slice(2)
  const opt = (name) => {
    const i = args.indexOf(name)
    return i >= 0 ? args[i + 1] : undefined
  }
  const sha = opt('--sha') || git(process.cwd(), ['rev-parse', 'HEAD']).trim()
  const r = checkRange(process.cwd(), { before: opt('--before'), sha, branch: opt('--branch') })
  console.log(
    `Commit standard: ${r.how}: ${r.total} commits, ${r.checked} checked` +
      (r.older ? `, ${r.older} older than the standard (not checked)` : '') +
      (r.bots ? `, ${r.bots} by Dependabot (not checked)` : '') +
      '.',
  )
  for (const f of r.failures) {
    console.log(`\n${f.commit.slice(0, 7)} ${f.subject}`)
    console.log(explain(f.problems, { label: `Commit ${f.commit.slice(0, 7)}`, mode: f.mode }))
  }
  if (r.failures.length) {
    console.log(
      `\n✕ ${r.failures.length} commit(s) don't follow the standard. A pushed commit isn't rewritten (no force-push):` +
        ' fix the hook setup (make hooks) so the next ones do.',
    )
    process.exit(1)
  }
  console.log('● Every checked commit follows the standard.')
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) main()
