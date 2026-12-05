// What Ctrl K's list says about its search.

/** The search's count, the "Ask for it" rows included: "1 result", "4 results". */
export function resultsWord(n: number): string {
  return `${n} ${n === 1 ? 'result' : 'results'}`
}

/**
 * Whether a search for what's typed is on its way: the 200 ms before it's
 * asked (typed is ahead of asked), then its answer. Meanwhile the list
 * keeps the last results, or says "Searching…", and never shows only the
 * commands for a moment. `>` (commands only) and a box with less than two
 * letters ask nothing.
 */
export function searchPending(
  typed: string,
  asked: string,
  commandsOnly: boolean,
  fetching: boolean,
): boolean {
  const term = typed.trim()
  return !commandsOnly && term.length >= 2 && (term !== asked || fetching)
}

/** What an empty list says: searching, too short, or nothing found. */
export function emptyWords(pending: boolean, asked: string, typed: string): string {
  if (pending) return 'Searching…'
  return asked.length < 2 ? 'Type at least two letters.' : `Nothing matches “${typed}”.`
}
