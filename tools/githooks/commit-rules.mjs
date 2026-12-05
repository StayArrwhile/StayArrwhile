// The commit message standard (field notes F35, item 1), shared by the
// commit-msg hook (tools/githooks/commit-msg) and CI's check over each pushed
// range (tools/ci/check-commits.mjs).
//
//   area: what changed            <- the subject, at most 72 characters
//                                 <- a blank line
//   Fixes #141. The cause,        <- the body (optional): what it serves,
//   and the detail.                  the cause and the detail
//
// The area is lowercase: import, ci, web/discover, v0.4.4.
// Merge commits ("Merge branch ..."), git's own "Revert "..."" and
// fixup!/squash! commits keep the subject git gives them.
// No attribution lines: no Co-Authored-By trailer, no "Generated with ..."
// line, and no tool or vendor named as an author (owner, 26 Nov 2026).
//
// What a body cites depends on the references mode (REFS_FILE, or the
// STAYARR_COMMIT_REFS environment variable, which wins):
//   items    the private tracker's item numbers ("Items 141, 146."): the
//            dev repo, until the code is public
//   issues   the public tracker's issues ("Fixes #141.", "See #12."); the
//            private tracker's references (item numbers, F-numbers, the
//            field notes) are refused, as nobody outside can follow them
// The cut sets issues in REFS_FILE.

export const MAX_SUBJECT = 72
export const REFS_FILE = 'tools/githooks/commit-standard.json'
export const MODES = ['items', 'issues']

const EXAMPLE = {
  items: [
    'For example:',
    '',
    '  import: finish the DB write after shutdown',
    '',
    '  Item 141. The importer wrote its last row after the store had closed,',
    "  so a restart mid-import lost the file's history.",
  ].join('\n'),
  issues: [
    'For example:',
    '',
    '  import: finish the DB write after shutdown',
    '',
    '  Fixes #141. The importer wrote its last row after the store had closed,',
    "  so a restart mid-import lost the file's history.",
  ].join('\n'),
}

const STANDARD = {
  items: [
    'The standard: a subject of at most 72 characters, "area: what changed",',
    'with a lowercase area; then, optionally, a blank line and a body with the',
    'item numbers, the cause and the detail. No Co-Authored-By or other',
    'attribution lines.',
  ],
  issues: [
    'The standard: a subject of at most 72 characters, "area: what changed",',
    'with a lowercase area; then, optionally, a blank line and a body with the',
    'issue it serves ("Fixes #123", "See #123"), the cause and the detail. No',
    'Co-Authored-By or other attribution lines.',
  ],
}

// "area: what changed". The area: lowercase letters, digits and . / _ -,
// starting with a letter or digit (v0.4.4, web/discover).
const SUBJECT = /^([a-z0-9][a-z0-9._/-]*): (\S.*)$/
const PASS_THROUGH = /^(Merge (branch|remote-tracking branch|pull request|tag|commit) |Merge [0-9a-f]{7,40}|Revert "|(fixup|squash|amend)! )/

/** The mode a config file's text names (REFS_FILE's JSON); 'items' when it names none. */
export function modeFrom(text) {
  try {
    const refs = JSON.parse(text)?.refs
    if (MODES.includes(refs)) return refs
  } catch {
    // An unreadable file counts as no file.
  }
  return 'items'
}

/** The mode: STAYARR_COMMIT_REFS when set to a known mode, else the config text's. */
export function resolveMode(configText, env = process.env) {
  const forced = (env.STAYARR_COMMIT_REFS ?? '').trim()
  if (MODES.includes(forced)) return forced
  return configText == null ? 'items' : modeFrom(configText)
}

/**
 * The message as git stores it: comment lines dropped (git's default
 * commentChar, #), everything below the scissors line of `commit -v` dropped,
 * trailing blank lines dropped. A stored message (CI reads them from git) is
 * already clean: its lines that start with # are text, so only the blank
 * lines are trimmed.
 */
export function cleanMessage(raw, { stored = false } = {}) {
  const lines = raw.replace(/\r\n/g, '\n').split('\n')
  const out = []
  for (const line of lines) {
    if (!stored && /^# -+ >8 -+$/.test(line)) break
    if (!stored && line.startsWith('#')) continue
    out.push(line.replace(/\s+$/, ''))
  }
  while (out.length && out[out.length - 1] === '') out.pop()
  while (out.length && out[0] === '') out.shift()
  return out.join('\n')
}

/** Lines that attribute the work to a tool or its maker, or say "Generated with". */
function attributionProblems(lines, mode) {
  const problems = []
  lines.forEach((line, i) => {
    const where = i === 0 ? 'The subject' : `Line ${i + 1}`
    if (/^\s*co-authored-by\s*:/i.test(line)) {
      problems.push(`${where} is a Co-Authored-By trailer. Commits carry no co-author or attribution lines: remove it.`)
      return
    }
    if (/^\W*generated with\b/i.test(line)) {
      problems.push(`${where} says "Generated with ...". Commits carry no attribution lines: remove it.`)
      return
    }
    // The local, git-ignored rules file and settings folder are file names,
    // not attribution; so were the old branch prefix's names, until the cut.
    let words = line.replace(/\bCLAUDE\.md\b/gi, '').replace(/\.claude\b/gi, '')
    if (mode === 'items') words = words.replace(/\bclaude\/[\w./-]*/gi, '')
    if (/\b(claude|anthropic)\b/i.test(words)) {
      problems.push(`${where} names an assistant or its maker. Commits carry no attribution lines: reword or remove it.`)
    }
  })
  return problems
}

// The private tracker's references, refused in issues mode: "Item 141",
// "items 141, 146", "item 181c", the F-numbers (F13 and up: F1 to F12 are
// keys), and the field notes themselves.
const PRIVATE_REFS = [
  [/\bitems?\s+\d{1,4}[a-z]?\b/i, 'an item number'],
  [/\bF(1[3-9]|[2-9]\d|\d{3})\b/, 'an F-number'],
  [/\bfield[- ]?notes?\b/i, 'the field notes'],
]

/** Issues mode: references the public can't follow, and #123 lines git would drop. */
function referenceProblems(lines) {
  const problems = []
  lines.forEach((line, i) => {
    const where = i === 0 ? 'The subject' : `Line ${i + 1}`
    for (const [re, what] of PRIVATE_REFS) {
      const m = re.exec(line)
      if (m) {
        problems.push(
          `${where} cites ${what} ("${m[0]}"), which only the private tracker knows. Cite the public issue instead ("Fixes #123", "See #123"), or describe it.`,
        )
        break
      }
    }
  })
  return problems
}

/**
 * The problems with a commit message, as sentences; none means it passes.
 * `raw` may still hold git's comment lines (the hook's file); `stored` says
 * it is a message git already stored (CI's check). `mode` is the references
 * mode, items or issues.
 */
export function checkMessage(raw, { mode = 'items', stored = false } = {}) {
  const msg = cleanMessage(raw, { stored })
  const problems = []
  if (!stored && mode === 'issues') {
    // git drops a line that starts with # when the message was written in an
    // editor, so "#123 ..." at the start of a line would vanish from the commit.
    raw
      .replace(/\r\n/g, '\n')
      .split('\n')
      .forEach((line) => {
        if (/^#\d/.test(line)) {
          problems.push(
            `"${line.slice(0, 20)}" starts with #, so git drops it as a comment: write "Fixes ${line.match(/^#\d+/)[0]}" or "See ${line.match(/^#\d+/)[0]}" instead.`,
          )
        }
      })
  }
  if (!msg) return [...problems, 'The message is empty. ' + EXAMPLE[mode]]
  const lines = msg.split('\n')
  const subject = lines[0]

  if (!PASS_THROUGH.test(subject)) {
    if (subject.length > MAX_SUBJECT) {
      problems.push(
        `The subject is ${subject.length} characters; keep it to ${MAX_SUBJECT}. Move the ${mode === 'issues' ? 'issue numbers' : 'item numbers'}, the cause and the detail into the body, below a blank line.`,
      )
    }
    const m = SUBJECT.exec(subject)
    if (!m) {
      const area = /^([^:\s]+):/.exec(subject)
      if (area && area[1] !== area[1].toLowerCase()) {
        problems.push(`The subject's area "${area[1]}" isn't lowercase: write "${area[1].toLowerCase()}:".`)
      } else if (area && !/^[a-z0-9]/.test(area[1])) {
        problems.push(`The subject's area "${area[1]}" must start with a letter or a digit.`)
      } else {
        problems.push(
          'The subject isn\'t in the form "area: what changed" (a lowercase area such as import, ci, web/discover or v0.4.4, a colon and a space, then what changed).',
        )
      }
    } else if (mode === 'issues' && /^(f\d+|field-notes?)$/.test(m[1])) {
      problems.push(`The subject's area "${m[1]}" names the private tracker: name the part of the code instead (import, ci, web/discover).`)
    }
    if (lines.length > 1 && lines[1] !== '') {
      problems.push('The second line must be blank: it separates the subject from the body.')
    }
  }

  problems.push(...attributionProblems(lines, mode))
  if (mode === 'issues') problems.push(...referenceProblems(lines))
  return problems
}

/** The text to print for a refused message. */
export function explain(problems, { label = 'This commit message', mode = 'items' } = {}) {
  const where = mode === 'issues' ? 'CONTRIBUTING.md' : 'field notes F35'
  return [
    `${label} doesn't follow the commit standard (${where}):`,
    ...problems.map((p) => `  ✕ ${p}`),
    '',
    ...STANDARD[mode],
    '',
    EXAMPLE[mode],
  ].join('\n')
}
