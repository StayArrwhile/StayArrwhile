// The pre-flight's memory (field notes items 170 and 171, v0.4.4).
//
// On the build PC, a pre-flight started straight after a Full failed to
// link Go packages with "cannot allocate memory": 13.5 GB of RAM was free,
// but only 8.2 GB of commit, with Docker's VM still holding what the Full
// used. So the pre-flight logs memory while it waits for the lock and while
// it runs (tools/ci/memlog.ps1 writes the CSV every 10 s), and before its
// heavy step it waits until enough commit is free, saying so.
//
// The CSV (UTF-8, no BOM): a "# total_commit_mb=N" line, then
//   utc,free_ram_mb,free_commit_mb,vmmem_ws_mb,lock_owner
// and one row per sample.
import { readFileSync } from 'node:fs'

/** The samples in a memlog CSV: [{utc, freeRamMB, freeCommitMB, vmmemMB, owner}]. */
export function readSamples(text) {
  const out = []
  for (const line of text.split(/\r?\n/)) {
    if (!line || line.startsWith('#') || line.startsWith('utc,')) continue
    const [utc, ram, commit, vm, ...owner] = line.split(',')
    const freeCommitMB = Number(commit)
    if (!utc || !Number.isFinite(freeCommitMB)) continue
    out.push({ utc, freeRamMB: Number(ram), freeCommitMB, vmmemMB: Number(vm), owner: owner.join(',') })
  }
  return out
}

/** The total commit the CSV's first line gives (0 if not known). */
export function totalCommitMB(text) {
  const m = text.match(/^# total_commit_mb=(\d+)/m)
  return m ? Number(m[1]) : 0
}

/** The newest free commit in a memlog file, or null when there is none yet. */
export function latestFreeCommit(file) {
  try {
    const s = readSamples(readFileSync(file, 'utf8'))
    return s.length ? s[s.length - 1].freeCommitMB : null
  } catch {
    return null
  }
}

/** One line for the end of a run: the lowest free commit and when. */
export function summary(text) {
  const s = readSamples(text)
  if (!s.length) return ''
  const low = s.reduce((a, b) => (b.freeCommitMB < a.freeCommitMB ? b : a))
  const total = totalCommitMB(text)
  return `free commit fell to ${gb(low.freeCommitMB)} GB${total ? ` of ${gb(total)} GB` : ''} at ${low.utc} UTC (${s.length} samples, every 10 s)`
}

const gb = (mb) => (mb / 1024).toFixed(1)

/**
 * Waits until sample() reports at least needMB of free commit. sample
 * returns the newest free commit in MB, or null when nothing is known (no
 * sampler, not Windows): then there is nothing to wait for. Gives up after
 * maxWaitMs and says so, so a run still goes ahead. Resolves to
 * {waited, ok}: how long it waited, and whether there was enough.
 */
export async function waitForCommit({ sample, needMB, maxWaitMs = 30 * 60 * 1000, pollMs = 10 * 1000, sayEveryMs = 60 * 1000, log = console.log, sleep, clock = Date.now }) {
  const nap = sleep ?? ((ms) => new Promise((r) => setTimeout(r, ms)))
  const start = clock()
  let said = -Infinity
  for (;;) {
    const free = sample()
    const now = clock()
    if (free === null || free >= needMB) {
      if (now > start) log(`memory: ${gb(free ?? 0)} GB of commit free now; going ahead`)
      return { waited: now - start, ok: true }
    }
    if (now - start >= maxWaitMs) {
      log(
        `memory: only ${gb(free)} GB of commit free after ${Math.round(maxWaitMs / 60000)} minutes (${gb(needMB)} GB wanted); going ahead anyway. A Go link that fails with "cannot allocate memory" is this.`,
      )
      return { waited: now - start, ok: false }
    }
    if (now - said >= sayEveryMs) {
      log(`memory: waiting for ${gb(needMB)} GB of commit to be free (${gb(free)} GB now; Docker's VM gives back what a build used once it is idle)`)
      said = now
    }
    await nap(pollMs)
  }
}
