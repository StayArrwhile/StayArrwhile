#!/usr/bin/env node
// The workflows' guard rails (F26 gate 3), checked by node --test in Quick
// so a change to .github can't quietly drop one:
//
//   - no pull_request_target trigger (it hands a fork's code this repo's token);
//   - a top-level permissions block, never write-all, and write permissions
//     only on a job that runs on trusted events;
//   - a job that can run on the build PC (self-hosted in runs-on) names this
//     project's own repos and only trusted events (push, manual runs, the
//     schedule, a published release) in its if, or, when runs-on chooses
//     its runner by an expression, in that expression;
//   - secrets only in such a trusted job, and never "secrets: inherit";
//   - every action from another repo pinned to a full commit SHA, and every
//     image to a digest (Dependabot keeps the pins current);
//   - every checkout without persisted credentials;
//   - an upload whose path has a folder or file starting with a dot (.stress/)
//     sets include-hidden-files: true: upload-artifact skips them by default,
//     and the upload only warns "No files were found";
//   - values a fork controls (its branch name, a title, a body, a commit
//     message) reach a script only through env, never pasted into it;
//   - main's required checks (tools/ci/go-public.mjs) come only from a run
//     that ran them: each is one job's name, made by an expression that
//     gives it another name in a pull request's run from a branch of this
//     repo (which skips the job: its push run has the verdict), never a
//     plain name. GitHub counts a skipped check as passed; a skipped job's
//     check carries its name expression's text, not the required name;
//   - the merge queue (merge_group) is treated like a pull request, never
//     like a push: it is not a trusted event, so no job that can reach the
//     build PC, write, or read a secret runs for it; and in a workflow it
//     triggers, a job that can carry a required check's name runs in every
//     merge group (its if starts with the merge_group case), so the queue
//     never takes a skipped stand-in for a verdict.
//
//   node tools/ci/workflow-guards.mjs     checks .github; exit 1 with what to fix
//
// These guards keep the workflow files honest. They can't stop a pull
// request that edits a workflow from running its own copy: that is what
// GitHub's approval for outside contributors and the runner group limited
// to this repo's trusted workflows are for (tools/ci/go-public.mjs).
import { readdirSync, readFileSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { REQUIRED_CHECKS } from './go-public.mjs'

const here = dirname(fileURLToPath(import.meta.url))
export const ROOT = join(here, '..', '..')
export const OWN_REPOS = ['GREMLINX/StayArrwhile', 'StayArrwhile/StayArrwhile']
// A release too: only maintainers publish one. Never merge_group: a merge
// group runs pull requests' code, like a pull request.
export const TRUSTED_EVENTS = ['push', 'workflow_dispatch', 'schedule', 'release']
// How a required-check job's if must start in a workflow the merge queue triggers.
export const MERGE_GROUP_FIRST = /^\$\{\{\s*github\.event_name == 'merge_group'(\s*&&\s*!cancelled\(\))?\s*\|\|/

const indentOf = (line) => line.length - line.trimStart().length

/** A key's value at a given indent, joining a block scalar's lines (if: >-). */
function valueOf(lines, key, indent) {
  const re = new RegExp(`^ {${indent}}${key}:\\s*(.*)$`)
  for (let i = 0; i < lines.length; i++) {
    const m = re.exec(lines[i])
    if (!m) continue
    let value = m[1]
    if (/^[>|][-+]?\s*$/.test(value) || value === '') {
      const more = []
      for (let j = i + 1; j < lines.length; j++) {
        if (lines[j].trim() === '') continue
        if (indentOf(lines[j]) <= indent) break
        more.push(lines[j].trim())
      }
      value = more.join(' ')
    }
    return value.replace(/\s+#.*$/, '')
  }
  return ''
}

/** The lists in contains(fromJSON('[...]'), <what>) in an expression. */
function allowLists(text, what) {
  const re = new RegExp(`contains\\(\\s*fromJSON\\('(\\[[^']*\\])'\\)\\s*,\\s*${what.replace('.', '\\.')}\\s*\\)`, 'g')
  const lists = []
  for (const m of text.matchAll(re)) {
    try {
      lists.push(JSON.parse(m[1]))
    } catch {
      lists.push(null)
    }
  }
  return lists
}

/** Whether an expression holds the trusted guard: our repos and trusted events only. */
export function trusted(text) {
  const repos = allowLists(text, 'github.repository')
  const events = allowLists(text, 'github.event_name')
  return (
    repos.some((l) => Array.isArray(l) && l.length > 0 && l.every((r) => OWN_REPOS.includes(r))) &&
    events.some((l) => Array.isArray(l) && l.length > 0 && l.every((e) => TRUSTED_EVENTS.includes(e)))
  )
}

/** The jobs of a workflow: [{ id, lines }]. */
function jobsOf(lines) {
  const start = lines.findIndex((l) => /^jobs:\s*$/.test(l))
  if (start < 0) return []
  const jobs = []
  for (let i = start + 1; i < lines.length; i++) {
    const m = /^ {2}([A-Za-z0-9_-]+):\s*$/.exec(lines[i])
    if (m) jobs.push({ id: m[1], lines: [] })
    else if (/^\S/.test(lines[i])) break
    else if (jobs.length) jobs.at(-1).lines.push(lines[i])
  }
  return jobs
}

// Values a fork or an outsider chooses.
const UNTRUSTED = /github\.head_ref|github\.event\.(pull_request\.(head\.ref|head\.label|title|body)|issue\.|comment\.|review\.|head_commit\.(message|author)|commits)/

/** Problems with uses: lines (workflows and composite actions alike). */
export function auditUses(text) {
  const problems = []
  text.split(/\r?\n/).forEach((line, i) => {
    const m = /^\s*(?:-\s+)?uses:\s*([^\s#]+)/.exec(line)
    if (!m) return
    const ref = m[1]
    if (ref.startsWith('./')) return
    if (ref.startsWith('docker://')) {
      if (!/@sha256:[0-9a-f]{64}$/.test(ref)) problems.push(`line ${i + 1}: ${ref} isn't pinned to a digest (@sha256:…)`)
      return
    }
    if (!/@[0-9a-f]{40}$/.test(ref)) problems.push(`line ${i + 1}: ${ref} isn't pinned to a full commit SHA (with its version in a comment)`)
  })
  return problems
}

/**
 * The with: block of the step whose uses: line is lines[i], as { key: value }
 * (a block scalar's lines joined by newlines).
 */
export function stepWith(lines, i) {
  const keyIndent = indentOf(lines[i].replace(/-(\s+)uses/, ' $1uses'))
  const out = {}
  let inWith = false
  let childIndent = -1
  let key = ''
  for (let j = i + 1; j < lines.length; j++) {
    const l = lines[j]
    if (l.trim() === '' || /^\s*#/.test(l)) continue
    const n = indentOf(l)
    if (n < keyIndent || (n === keyIndent - 2 && /^\s*-\s/.test(l))) break // the step ended
    if (n === keyIndent) {
      inWith = /^\s*with:\s*$/.test(l)
      continue
    }
    if (!inWith) continue
    if (childIndent < 0) childIndent = n
    const m = n === childIndent ? /^\s*([A-Za-z0-9_-]+):\s*(.*)$/.exec(l) : null
    if (m) {
      key = m[1]
      out[key] = /^[>|][-+]?\s*$/.test(m[2]) ? '' : m[2].replace(/\s+#.*$/, '')
    } else if (key) {
      out[key] = (out[key] ? `${out[key]}\n` : '') + l.trim()
    }
  }
  return out
}

/** Whether a path names a hidden file or folder (a part that starts with a dot), outside ${{ … }}. */
export function hiddenPath(path) {
  return path
    .replace(/\$\{\{[^}]*\}\}/g, 'x')
    .split('\n')
    .map((p) => p.trim().replace(/^['"]|['"]$/g, '').replace(/^!/, ''))
    .some((p) => p.split('/').some((part) => /^\.[^./]/.test(part)))
}

/** Problems with upload-artifact steps: a hidden path without include-hidden-files: true. */
export function auditUploads(text) {
  const lines = text.split(/\r?\n/)
  const problems = []
  lines.forEach((line, i) => {
    if (!/^\s*(?:-\s+)?uses:\s*actions\/upload-artifact@/.test(line)) return
    const w = stepWith(lines, i)
    if (hiddenPath(w.path ?? '') && (w['include-hidden-files'] ?? '').trim() !== 'true') {
      problems.push(
        `line ${i + 1}: the upload of ${(w.path ?? '').split('\n')[0]} names a hidden folder or file, which upload-artifact leaves out: add include-hidden-files: true`,
      )
    }
  })
  return problems
}

// A pull request's run from a branch of this repo: it skips the jobs its
// push run already ran on the same commit.
export const SAME_REPO_PR =
  "github.event_name == 'pull_request' && github.event.pull_request.head.repo.full_name == github.repository"
const LITERAL = "'((?:[^']|'')*)'"
const unquote = (s) => s.replaceAll("''", "'")
const RENAMED = new RegExp(
  `^\\$\\{\\{\\s*\\(\\s*${SAME_REPO_PR.replace(/[.()|[\]]/g, '\\$&').replace(/\s+/g, '\\s*')}\\s*\\)\\s*&&\\s*${LITERAL}\\s*\\|\\|\\s*${LITERAL}\\s*\\}\\}$`,
)

/** A job's name as written (its YAML quotes taken off a plain one). */
function nameOf(job) {
  const raw = valueOf(job.lines, 'name', 4).trim()
  if (/^'.*'$/.test(raw)) return unquote(raw.slice(1, -1))
  if (/^".*"$/.test(raw)) return raw.slice(1, -1)
  return raw
}

/** The required checks a name can report: a plain name, or the strings in its expression. */
function requiredIn(name, required) {
  if (!/\$\{\{/.test(name)) return required.filter((r) => r === name)
  const strings = [...name.matchAll(new RegExp(LITERAL, 'g'))].map((m) => unquote(m[1]))
  return required.filter((r) => strings.includes(r))
}

/** Problems with the jobs of one workflow that can report a required check. */
export function auditRequiredNames(text, required = REQUIRED_CHECKS) {
  const problems = []
  for (const job of jobsOf(text.split(/\r?\n/))) {
    const name = nameOf(job)
    for (const check of requiredIn(name, required)) {
      if (!/\$\{\{/.test(name)) {
        problems.push(
          `job ${job.id} is named "${check}", a required check, outright: a run that skips it reports a skipped "${check}", which GitHub counts as passed. Name it \${{ (${SAME_REPO_PR}) && '<another name>' || '${check}' }}`,
        )
        continue
      }
      const m = RENAMED.exec(name)
      if (!m || unquote(m[2]) !== check || required.includes(unquote(m[1]))) {
        problems.push(
          `job ${job.id} can be named "${check}", a required check, but not only as \${{ (${SAME_REPO_PR}) && '<another name>' || '${check}' }}: a pull request's run from a branch of this repo skips it, and its skipped check must not carry the required name`,
        )
      }
    }
  }
  return problems
}

/** Each required check is one job's name across the workflows: [problem]. */
export function requiredCheckCount(workflows, required = REQUIRED_CHECKS) {
  const problems = []
  for (const check of required) {
    const jobs = workflows.flatMap(({ file, text }) =>
      jobsOf(text.split(/\r?\n/))
        .filter((job) => requiredIn(nameOf(job), [check]).length)
        .map((job) => `${file} ${job.id}`),
    )
    if (jobs.length === 0) problems.push(`no job reports "${check}", which main's ruleset requires: every pull request would wait for it`)
    if (jobs.length > 1) problems.push(`"${check}" is the name of more than one job (${jobs.join(', ')}): the ruleset's check is one job's verdict`)
  }
  return problems
}

/** The problems with one workflow file's text, as sentences. */
export function auditWorkflow(text) {
  const lines = text.split(/\r?\n/)
  const problems = [...auditUses(text), ...auditUploads(text), ...auditRequiredNames(text)]

  const onStart = lines.findIndex((l) => /^(on|"on"|'on'):/.test(l))
  const onBlock = []
  for (let i = onStart; onStart >= 0 && i < lines.length; i++) {
    if (i > onStart && /^\S/.test(lines[i])) break
    onBlock.push(lines[i])
  }
  if (onBlock.some((l) => /\bpull_request_target\b/.test(l.replace(/(^|\s)#.*$/, '')))) {
    problems.push('it runs on pull_request_target, which hands a fork\'s code this repo\'s token: use pull_request')
  }
  // The merge queue: every job that can carry a required name runs in every merge group.
  if (onBlock.some((l) => /^\s*merge_group\s*:/.test(l))) {
    for (const job of jobsOf(lines)) {
      if (!requiredIn(nameOf(job), REQUIRED_CHECKS).length) continue
      if (!MERGE_GROUP_FIRST.test(valueOf(job.lines, 'if', 4).trim())) {
        problems.push(
          `job ${job.id} can report a required check in a merge group, but its if doesn't start with github.event_name == 'merge_group' ||: skipped, its check would stand in as passed`,
        )
      }
    }
  }

  const top = lines.findIndex((l) => /^permissions:/.test(l))
  if (top < 0) problems.push('it has no top-level permissions block (least privilege: contents: read)')
  else {
    const block = [lines[top]]
    for (let i = top + 1; i < lines.length && !/^\S/.test(lines[i]); i++) block.push(lines[i])
    if (block.some((l) => /write-all|:\s*write\b/.test(l))) problems.push('its top-level permissions grant write: grant it on the job that needs it')
  }

  for (const job of jobsOf(lines)) {
    const where = `job ${job.id}`
    const cond = valueOf(job.lines, 'if', 4)
    const runsOn = valueOf(job.lines, 'runs-on', 4)
    const guarded = trusted(cond)
    if (/self-hosted/.test(runsOn)) {
      const isExpression = /\$\{\{/.test(runsOn)
      if (isExpression ? !(trusted(runsOn) || guarded) : !guarded) {
        problems.push(
          `${where} can run on the build PC but doesn't name this project's own repos and only trusted events (${TRUSTED_EVENTS.join(', ')}) in its ${isExpression ? 'runs-on expression or if' : 'if'}`,
        )
      }
    }
    const body = job.lines.join('\n')
    const perms = job.lines.findIndex((l) => /^ {4}permissions:/.test(l))
    if (perms >= 0) {
      const block = [job.lines[perms]]
      for (let i = perms + 1; i < job.lines.length && indentOf(job.lines[i]) > 4; i++) block.push(job.lines[i])
      if (block.some((l) => /write-all|:\s*write\b/.test(l)) && !guarded) {
        problems.push(`${where} grants write permissions but doesn't run on trusted events only (its if)`)
      }
    }
    if (/\bsecrets\s*:\s*inherit\b/.test(body)) problems.push(`${where} passes every secret on (secrets: inherit)`)
    if (/\$\{\{[^}]*\bsecrets\./.test(body) && !guarded) {
      problems.push(`${where} uses a secret but doesn't run on trusted events only (its if)`)
    }
    // Each checkout: persist-credentials: false in its with:.
    job.lines.forEach((line, i) => {
      if (!/uses:\s*actions\/checkout@/.test(line)) return
      const stepIndent = indentOf(line.replace(/-\s+uses/, ' uses'))
      let ok = false
      for (let j = i + 1; j < job.lines.length; j++) {
        const l = job.lines[j]
        if (l.trim() === '') continue
        if (/^\s*-\s/.test(l) && indentOf(l) < stepIndent) break
        if (indentOf(l) < stepIndent) break
        if (/^\s*persist-credentials:\s*false\b/.test(l)) ok = true
      }
      if (!ok) problems.push(`${where}: a checkout keeps its credentials (add persist-credentials: false)`)
    })
    job.lines.forEach((line) => {
      if (!UNTRUSTED.test(line)) return
      // KEY: ${{ … }} (env) and if: are fine; anything else may land in a script.
      if (/^\s*[A-Za-z_][A-Za-z0-9_-]*:\s*\$\{\{.*\}\}\s*$/.test(line) && !/^\s*run:/.test(line)) return
      if (/^\s*if:/.test(line) || /^\s*name:/.test(line)) return
      problems.push(`${where}: "${line.trim().slice(0, 60)}" puts a value a fork chooses where a script reads it: pass it through env`)
    })
  }
  return problems
}

/** Every workflow and composite action under .github, with its problems. */
export function auditRepo(root = ROOT) {
  const out = []
  const wf = join(root, '.github', 'workflows')
  const workflows = []
  for (const f of readdirSync(wf).filter((f) => /\.ya?ml$/.test(f)).sort()) {
    const path = join(wf, f)
    const text = readFileSync(path, 'utf8')
    const file = relative(root, path).replaceAll('\\', '/')
    workflows.push({ file, text })
    out.push({ file, problems: auditWorkflow(text) })
  }
  out.push({ file: '.github/workflows (main\'s required checks)', problems: requiredCheckCount(workflows) })
  const actions = join(root, '.github', 'actions')
  for (const d of readdirSync(actions, { withFileTypes: true }).filter((d) => d.isDirectory())) {
    for (const name of ['action.yml', 'action.yaml']) {
      let text
      try {
        text = readFileSync(join(actions, d.name, name), 'utf8')
      } catch {
        continue
      }
      out.push({ file: `.github/actions/${d.name}/${name}`, problems: [...auditUses(text), ...auditUploads(text)] })
    }
  }
  return out
}

function main() {
  const results = auditRepo()
  let bad = 0
  for (const r of results) {
    if (!r.problems.length) continue
    bad += r.problems.length
    console.log(`✕ ${r.file}:`)
    for (const p of r.problems) console.log(`    ${p}`)
  }
  if (bad) process.exit(1)
  const files = results.filter((r) => !r.file.endsWith(')')).length
  console.log(`● ${files} workflow files keep their guard rails, and main's required checks come only from runs that ran them.`)
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) main()
