// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { checkMessage, cleanMessage, explain, MAX_SUBJECT, modeFrom, MODES, resolveMode } from './commit-rules.mjs'

const passes = (msg) => assert.deepEqual(checkMessage(msg), [], `should pass: ${JSON.stringify(msg)}`)
const fails = (msg, re) => {
  const p = checkMessage(msg)
  assert.ok(p.length > 0, `should fail: ${JSON.stringify(msg)}`)
  if (re) assert.ok(p.some((x) => re.test(x)), `expected ${re} in:\n${p.join('\n')}`)
}

test('good subjects pass, with or without a body', () => {
  passes('import: finish the DB write after shutdown')
  passes('ci: Quick on hosted runners\n')
  passes('web/discover: keep the carousel still under reduced motion')
  passes('v0.4.4: release notes')
  passes('f35: commit standard and the push guard')
  passes('import: finish the DB write\n\nItem 141. The cause, and the detail.\nMore detail.')
  passes('a'.repeat(5) + ': ' + 'b'.repeat(MAX_SUBJECT - 7))
})

test('the subject is at most 72 characters', () => {
  fails('import: ' + 'x'.repeat(MAX_SUBJECT - 7), /73 characters; keep it to 72/)
})

test('the subject is "area: what changed" with a lowercase area', () => {
  fails('Finish the DB write after shutdown', /form "area: what changed"/)
  fails('Import: finish the DB write', /"Import" isn't lowercase: write "import:"/)
  fails('F35: plan', /write "f35:"/)
  fails('import:finish the DB write', /form/)
  fails('import:  finish', /form/)
  fails('web discover: two words', /form/)
  fails('-x: leading dash', /start with a letter or a digit/)
  fails('import: ', /form/)
})

test('a body needs a blank line after the subject', () => {
  fails('import: finish the DB write\nItem 141.', /second line must be blank/)
})

test("merge, revert, fixup and squash commits keep git's subjects", () => {
  passes("Merge branch 'claude/f35-stage1' into main")
  passes("Merge remote-tracking branch 'origin/main' into claude/x")
  passes('Merge pull request #12 from GREMLINX/claude/x\n\nci: tiers')
  passes('Revert "import: finish the DB write"\n\nThis reverts commit 0123456789abcdef.')
  passes('fixup! import: finish the DB write after shutdown, with a long subject past the limit')
  passes('squash! ci: tiers')
})

test('attribution lines are refused, anywhere and in any case', () => {
  fails('ci: tiers\n\nCo-Authored-By: Someone <someone@example.invalid>', /Co-Authored-By/)
  fails('ci: tiers\n\nco-authored-by: Someone <someone@example.invalid>', /Co-Authored-By/)
  fails('ci: tiers\n\n🤖 Generated with [a tool](https://example.invalid)', /Generated with/)
  fails('ci: tiers\n\nGenerated with care', /Generated with/)
  fails('ci: tiers\n\nWritten with Claude.', /names an assistant or its maker/)
  fails('ci: tiers\n\nAn ANTHROPIC model helped.', /names an assistant or its maker/)
  fails('ci: thanks claude', /The subject names an assistant/)
  fails("Merge branch 'x'\n\nCo-Authored-By: A <a@example.invalid>", /Co-Authored-By/)
})

test("the local rules file and settings folder aren't attribution", () => {
  passes('docs: CLAUDE.md gains make hooks')
  passes('ci: ignore .claude/worktrees\n\nThe .claude folder holds local worktrees; CLAUDE.md is unchanged.')
  passes('build: code generated with sqlc 1.31')
  passes('ci: land claude/f35-stage1-0770b5\n\nFrom the branch claude/v0.4.4-core.')
  fails('ci: land claude/x, thanks Claude', /names an assistant/)
})

const issues = { mode: 'issues' }
const passesIn = (msg, opts) => assert.deepEqual(checkMessage(msg, opts), [], `should pass: ${JSON.stringify(msg)}`)
const failsIn = (msg, opts, re) => {
  const p = checkMessage(msg, opts)
  assert.ok(p.some((x) => re.test(x)), `expected ${re} for ${JSON.stringify(msg)} in:\n${p.join('\n')}`)
}

test('items mode (the dev repo) takes the private tracker\'s references and #123 alike', () => {
  passes('import: finish the DB write\n\nItems 141, 146. The cause.')
  passes('ci: tiers\n\nF35 stage 1, in the field notes.')
  passes('import: finish the DB write\n\nFixes #141. The cause.')
})

test('issues mode takes public issue numbers', () => {
  passesIn('import: finish the DB write after shutdown\n\nFixes #141. The importer wrote its last row\nafter the store had closed. See #12 too.', issues)
  passesIn('web/discover: keep the carousel still\n\nPart of #7 and #8.', issues)
  passesIn('ci: press F5 to reload, F12 for the tools', issues) // keys, not F-numbers
  passesIn('Merge pull request #12 from someone/work/x\n\nci: tiers', issues)
  passesIn('deps: bump 3 items in the lockfile', issues)
})

test("issues mode refuses the private tracker's references", () => {
  failsIn('import: finish the DB write\n\nItem 141. The cause.', issues, /cites an item number \("Item 141"\).*Fixes #123/)
  failsIn('import: finish the DB write\n\nitems 141, 146.', issues, /an item number/)
  failsIn('api: Delete reads the title (item 181c)', issues, /The subject cites an item number/)
  failsIn('ci: tiers\n\nStage 1 of F35.', issues, /an F-number \("F35"\)/)
  failsIn('ci: tiers\n\nAs the field notes say.', issues, /the field notes/)
  failsIn('ci: tiers\n\nSee field-notes.md.', issues, /the field notes/)
  failsIn('f35: the commit standard', issues, /area "f35" names the private tracker/)
  failsIn('field-notes: tick 141', issues, /area "field-notes" names the private tracker/)
})

test("issues mode refuses a line git would drop as a comment, but only in the hook", () => {
  failsIn('import: finish the DB write\n\n#141 is fixed by this.', issues, /starts with #, so git drops it.*"Fixes #141"/)
  // A stored message (CI reads git's) kept the line: it is text there.
  passesIn('import: finish the DB write\n\n#141 is fixed by this.', { ...issues, stored: true })
  // git's own comment lines are not issue numbers.
  passesIn('ci: tiers\n# Please enter the commit message\n#\n', issues)
})

test('issues mode drops the old branch prefix from the names that pass', () => {
  failsIn('ci: land claude/x', issues, /names an assistant/)
  failsIn("Merge branch 'claude/x' into main", issues, /names an assistant/)
  passesIn('docs: CLAUDE.md stays local', issues)
})

test('the mode: STAYARR_COMMIT_REFS wins, then the config, then items', () => {
  assert.equal(modeFrom('{"refs": "issues"}'), 'issues')
  assert.equal(modeFrom('{"refs": "items"}'), 'items')
  assert.equal(modeFrom('{"refs": "tickets"}'), 'items')
  assert.equal(modeFrom('not json'), 'items')
  assert.equal(resolveMode('{"refs": "issues"}', {}), 'issues')
  assert.equal(resolveMode(null, {}), 'items')
  assert.equal(resolveMode('{"refs": "items"}', { STAYARR_COMMIT_REFS: 'issues' }), 'issues')
  assert.equal(resolveMode('{"refs": "issues"}', { STAYARR_COMMIT_REFS: 'items' }), 'items')
  assert.equal(resolveMode('{"refs": "issues"}', { STAYARR_COMMIT_REFS: 'nonsense' }), 'issues')
  assert.equal(MODES.includes(modeFrom(readFileSync(new URL('./commit-standard.json', import.meta.url), 'utf8'))), true)
})

test("a stored message's lines that start with # are text", () => {
  assert.equal(cleanMessage('ci: tiers\n\n# A heading\nbody', { stored: true }), 'ci: tiers\n\n# A heading\nbody')
  // In the hook's file it is a comment git drops; stored, git kept it.
  passes('ci: tiers\n\n# thanks Claude')
  failsIn('ci: tiers\n\n# thanks Claude', { stored: true }, /Line 3 names an assistant/)
})

test('the explanation follows the mode', () => {
  const items = explain(['x'], { mode: 'items' })
  assert.match(items, /item numbers, the cause and the detail/)
  assert.match(items, /Item 141\. The importer/)
  const text = explain(['x'], { mode: 'issues' })
  assert.match(text, /\(CONTRIBUTING\.md\)/)
  assert.match(text, /issue it serves \("Fixes #123", "See #123"\)/)
  assert.match(text, /Fixes #141\. The importer/)
  assert.doesNotMatch(text, /field notes|item numbers/i)
})

test("git's comment lines and the scissors are not the message", () => {
  passes('ci: tiers\n# Please enter the commit message\n#\n# On branch x\n')
  passes('ci: tiers\n\n# ------------------------ >8 ------------------------\n# Do not modify\ndiff --git a/x b/x\n+Co-Authored-By: x')
  assert.equal(cleanMessage('\n\nci: tiers  \r\n\r\nbody\n\n\n'), 'ci: tiers\n\nbody')
  fails('# only a comment\n', /empty/)
  fails('', /empty/)
})

test('the explanation names every problem and shows an example', () => {
  const text = explain(checkMessage('Import: ' + 'x'.repeat(80)))
  assert.match(text, /isn't lowercase/)
  assert.match(text, /characters; keep it to 72/)
  assert.match(text, /For example:\n\n {2}import: finish the DB write after shutdown/)
})
