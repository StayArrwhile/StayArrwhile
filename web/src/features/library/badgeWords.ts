/**
 * The poster badge vocabulary (field notes item 107): where a title stands,
 * in the same words on every poster, here as on the server
 * (internal/api/badges.go). testdata/badge-words.json lists them for both
 * sides' tests.
 *
 *   ● Here · ◐ At sea 62% · ◐ Unloading · ◐ Partly here · ○/◐ Asked
 *   ▲ Wanted · ▲ Needs you · ○ Out 3 Feb · ○ Not out yet · ○ Not followed
 *   ○ Not here (Discover and search only)
 *
 * What just happened (Docked, Upgraded) is the line under a poster, never
 * its badge. In the library's own rows and grids "● Here" is left off: the
 * usual case is quiet. Discover and search, which mix in titles the library
 * doesn't have, say it.
 */
export const badgeWord = {
  here: 'Here',
  unloading: 'Unloading',
  partlyHere: 'Partly here',
  asked: 'Asked',
  wanted: 'Wanted',
  needsYou: 'Needs you',
  notOutYet: 'Not out yet',
  notFollowed: 'Not followed',
  notHere: 'Not here',
} as const

/** "At sea 62%", or "At sea" before the client says how far. */
export function atSeaWord(progress: number): string {
  return progress > 0 ? `At sea ${Math.round(progress * 100)}%` : 'At sea'
}

const dayMonth = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC' })

/** "Out 3 Feb" for a moment (unix ms), or "Not out yet" when it isn't known. */
export function outWord(atMs: number): string {
  return atMs > 0 ? `Out ${dayMonth.format(atMs)}` : badgeWord.notOutYet
}
