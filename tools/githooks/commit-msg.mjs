#!/usr/bin/env node
// The commit-msg hook (field notes F35, item 1): refuses a message that
// doesn't follow the commit standard (tools/githooks/commit-rules.mjs).
// Installed by `make hooks` (git config core.hooksPath tools/githooks);
// git runs tools/githooks/commit-msg, which runs this with the message file.
//
// The references mode (items or issues) is the committing checkout's own
// tools/githooks/commit-standard.json (git runs hooks at its top), or
// STAYARR_COMMIT_REFS.
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { checkMessage, explain, REFS_FILE, resolveMode } from './commit-rules.mjs'

const file = process.argv[2]
if (!file) {
  console.error('usage: node tools/githooks/commit-msg.mjs <message file>')
  process.exit(2)
}

/** The committing checkout's config text, or null when it has none. */
function configText() {
  try {
    const top = execFileSync('git', ['rev-parse', '--show-toplevel'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim()
    return readFileSync(join(top, REFS_FILE), 'utf8')
  } catch {
    return null
  }
}

const mode = resolveMode(configText())
const problems = checkMessage(readFileSync(file, 'utf8'), { mode })
if (problems.length) {
  console.error(explain(problems, { mode }))
  console.error(`\nYour message is kept: \`git commit -e -F "${file}"\` starts from it.`)
  process.exit(1)
}
