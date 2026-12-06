// The guard for work a step starts in the background for a later step to
// wait for (vitest beside the Go tests in ci.yml's Quick), part of
// tools/ci/workflow-guards.mjs. Such work writes its output to a file under
// $RUNNER_TEMP, and the step that waits for it prints that file:
//
//   - the work runs under timeout(1), so a hang ends;
//   - timeout(1) stops it before the waiting step's timeout-minutes, so the
//     step lives to print it;
//   - a subshell that records the work's exit code (echo $? > …) turns
//     errexit off first (set +e): GitHub runs a step as bash -e, the
//     subshell inherits it, and a failing command left it before the code
//     was written, so the waiting step waited out its time;
//   - a later step prints the output in a trap on EXIT, however it ends.
//
// It reads the workflow's steps (a run block on one line or many, comments
// left out), not one exact shape. Work that writes nothing under
// $RUNNER_TEMP (the disk clean-up, to /dev/null) isn't its business.

const indentOf = (line) => line.length - line.trimStart().length

/** A line without its shell comment (a # outside quotes, at the start or after a space). */
export function uncommented(line) {
  let quote = ''
  for (let i = 0; i < line.length; i++) {
    const c = line[i]
    if (quote) {
      if (c === quote) quote = ''
    } else if (c === "'" || c === '"') {
      quote = c
    } else if (c === '#' && (i === 0 || /\s/.test(line[i - 1]))) {
      return line.slice(0, i).trimEnd()
    }
  }
  return line
}

/**
 * The steps of every steps: list, each as { line, run, timeoutMinutes }. A
 * text with no steps: key (a list of steps on its own) is read as one.
 */
export function stepsOf(text) {
  const lines = text.split(/\r?\n/)
  const steps = []
  const lists = lines.some((l) => /^\s*steps:\s*$/.test(l)) ? lines : ['steps:', ...lines]
  const shift = lists === lines ? 0 : 1
  for (let i = 0; i < lists.length; i++) {
    if (!/^\s*steps:\s*$/.test(lists[i])) continue
    const owner = lists === lines ? indentOf(lists[i]) : -1
    let item = -1
    let step = null
    for (let j = i + 1; j < lists.length; j++) {
      const l = lists[j]
      if (l.trim() === '' || /^\s*#/.test(l)) continue
      const n = indentOf(l)
      if (n <= owner && !/^\s*-\s/.test(l)) break
      if (item < 0 && /^\s*-\s/.test(l)) item = n
      if (n < item) break
      if (n === item && /^\s*-\s/.test(l)) {
        step = { line: j + 1 - shift, keys: [] }
        steps.push(step)
        step.keys.push({ text: l.replace(/^(\s*)-(\s)/, '$1 $2'), at: j })
      } else if (step) {
        step.keys.push({ text: l, at: j })
      }
      i = j
    }
  }
  return steps.map(({ line, keys }) => {
    const keyIndent = indentOf(keys[0].text)
    let run = ''
    let timeoutMinutes = NaN
    for (let k = 0; k < keys.length; k++) {
      const { text: l } = keys[k]
      if (indentOf(l) !== keyIndent) continue
      const m = /^\s*([\w-]+):\s*(.*)$/.exec(l)
      if (!m) continue
      if (m[1] === 'timeout-minutes') timeoutMinutes = Number(m[2].replace(/\s+#.*$/, ''))
      if (m[1] !== 'run') continue
      if (/^[|>][-+]?\s*$/.test(m[2])) {
        const body = []
        for (let b = k + 1; b < keys.length && indentOf(keys[b].text) > keyIndent; b++) body.push(keys[b].text.trim())
        run = body.join('\n')
      } else {
        run = m[2]
      }
    }
    return { line, run: run.split('\n').map(uncommented).join('\n'), timeoutMinutes }
  })
}

/** The work a run block sends to the background: each ( … ) & subshell or … & command. */
export function backgroundUnits(run) {
  const units = []
  const lines = run.split('\n')
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i]
    if (!/(^|[^&>])&\s*$/.test(l)) continue
    const head = l.replace(/&\s*$/, '').trimEnd()
    if (!head.endsWith(')')) {
      units.push({ text: head, subshell: false })
      continue
    }
    // Back to the ( that this ) closes, across lines.
    let depth = 0
    const text = [...lines.slice(0, i), head].join('\n')
    for (let p = text.length - 1; p >= 0; p--) {
      if (text[p] === ')') depth++
      else if (text[p] === '(') depth--
      if (depth === 0) {
        units.push({ text: text.slice(p + 1, -1), subshell: true })
        break
      }
    }
  }
  return units
}

const TEMP = String.raw`"?\$(?:RUNNER_TEMP|\{RUNNER_TEMP\})/([^"\s;)&|]+)"?`

/** The files a command line writes under $RUNNER_TEMP, and the one its exit code goes to. */
function tempFiles(unit) {
  const code = new RegExp(String.raw`echo\s+\$\?\s*>>?\s*${TEMP}`).exec(unit)?.[1]
  const out = new Set()
  for (const m of unit.matchAll(new RegExp(String.raw`(?:&>>?|\d?>>?)\s*${TEMP}`, 'g'))) {
    if (m[1] !== code) out.add(m[1])
  }
  return { logs: [...out], code }
}

/** timeout(1)'s limit in minutes, read the way timeout reads its arguments; NaN without one. */
export function timeoutLimit(unit) {
  for (const m of unit.matchAll(/(?:^|[;&|(]|\b(?:then|do|else))\s*timeout\s+([^;&|\n]*)/g)) {
    const words = m[1].trim().split(/\s+/)
    let w = 0
    while (w < words.length && words[w].startsWith('-')) {
      if (/^(-k|-s|--kill-after|--signal)$/.test(words[w])) w++
      w++
    }
    const d = /^(\d+(?:\.\d+)?)([smhd]?)$/.exec(words[w] ?? '')
    if (d) return Number(d[1]) * { '': 1 / 60, s: 1 / 60, m: 1, h: 60, d: 1440 }[d[2]]
  }
  return NaN
}

/** Whether a run block prints a file under $RUNNER_TEMP in a trap on EXIT. */
function trapsPrint(run, file) {
  const name = file.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const cat = new RegExp(String.raw`\bcat\s+"?\$(?:RUNNER_TEMP|\{RUNNER_TEMP\})/${name}"?(?=[\s;|&]|$)`)
  for (const l of run.split('\n')) {
    const m = /^\s*trap\s+(?:'([^']*)'|"([^"]*)")\s+(.*)$/.exec(l)
    if (m && /\b(EXIT|0)\b/.test(m[3]) && cat.test(m[1] ?? m[2])) return true
  }
  return false
}

/** Problems with the background work in one workflow (or composite action), as sentences. */
export function auditBackground(text) {
  const steps = stepsOf(text)
  const problems = []
  steps.forEach((step, s) => {
    for (const unit of backgroundUnits(step.run)) {
      const { logs, code } = tempFiles(unit.text)
      if (logs.length === 0) continue
      const what = `step at line ${step.line}: the work it starts in the background (its output in $RUNNER_TEMP/${logs[0]})`
      const limit = timeoutLimit(unit.text)
      if (Number.isNaN(limit)) {
        problems.push(`${what} runs without timeout(1) and a time limit: a hang lasts until the step waiting for it is killed`)
      }
      if (unit.subshell && code && !/(^|[;(\s])set\s+\+e\b/.test(unit.text)) {
        problems.push(
          `${what} records its exit code in $RUNNER_TEMP/${code} without set +e first: the step runs as bash -e, so a failing command leaves the subshell before the code is written`,
        )
      }
      for (const log of logs) {
        const waiter = steps.slice(s + 1).find((t) => trapsPrint(t.run, log))
        if (!waiter) {
          problems.push(
            `${what}: no later step prints $RUNNER_TEMP/${log} in a trap on EXIT (trap 'cat "$RUNNER_TEMP/${log}"' EXIT), so a step that fails or runs out of time shows nothing`,
          )
        } else if (!Number.isNaN(waiter.timeoutMinutes) && !Number.isNaN(limit) && !(limit < waiter.timeoutMinutes)) {
          problems.push(
            `${what}: timeout(1) stops it no sooner than the waiting step's timeout-minutes (${waiter.timeoutMinutes}): stop it sooner, so that step lives to print it`,
          )
        }
      }
    }
  })
  return problems
}
