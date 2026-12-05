#!/usr/bin/env node
// The pre-push hook (field notes F35, item 2): stops a push whose new
// commits add one of the owner's details, in a line or a file name. The
// details are learnt as the release's privacy check learns them, from
// .dev\owner-details.txt in the main checkout and this PC (see
// owner-details.mjs). A hit names the commit, file and line, never the value.
//
// Where there is no details file (another machine, CI) it says so and lets
// the push through. Installed by `make hooks`; git runs tools/githooks/pre-push.
import { existsSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { loadOwnerDetails, mainRoot, scanPush } from './owner-details.mjs'

const repo = process.cwd()
const stdin = readFileSync(0, 'utf8')
const root = mainRoot(repo)
const listFile = join(root, '.dev', 'owner-details.txt')

if (!existsSync(listFile)) {
  console.error(`pre-push: there is no .dev${process.platform === 'win32' ? '\\' : '/'}owner-details.txt in ${root}, so the personal-details check didn't run.`)
  process.exit(0)
}

const details = loadOwnerDetails({ repo, extraFile: listFile })
const { commits, hits } = scanPush(repo, stdin, details)
if (!hits.length) {
  console.error(`pre-push: ${commits} new commit(s) checked for the owner's details (${details.length} of them): none found.`)
  process.exit(0)
}

console.error(`pre-push: the push is stopped. ${hits.length} added line(s) name one of the owner's details (the values aren't shown):`)
for (const h of hits) {
  console.error(`  ✕ ${h.commit.slice(0, 7)} ${h.file}${h.line ? `:${h.line}` : ''}: ${h.what}`)
}
console.error(
  [
    '',
    'Replace each with a neutral example: a 192.0.2.x address, //nas/share/Media, C:\\Users\\you,',
    'an invented name. A commit that already has it must change before it leaves: amend it',
    "if it is the last one, or rewrite this branch's unpushed commits (git rebase -i, never a",
    'pushed one), then push again.',
  ].join('\n'),
)
process.exit(1)
