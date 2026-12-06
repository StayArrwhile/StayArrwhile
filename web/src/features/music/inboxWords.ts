import type { Tone } from '@/components/primitives'
import type { InboxGuess, InboxItem, InboxList } from '@/api/inbox'

/** An album's state as a symbol and a word, never colour alone. */
export function inboxTone(state: InboxItem['state']): { tone: Tone; words: string } {
  switch (state) {
    case 'sure':
      return { tone: 'ok', words: 'Sure' }
    case 'unsure':
      return { tone: 'warn', words: 'Not sure' }
    case 'unknown':
      return { tone: 'idle', words: 'Not identified' }
    case 'had':
      return { tone: 'idle', words: 'In the library already' }
    case 'waiting':
    case 'new':
      return { tone: 'progress', words: 'Waiting' }
    case 'filing':
      return { tone: 'progress', words: 'Being filed' }
    case 'filed':
      return { tone: 'ok', words: 'Filed' }
    case 'undoing':
      return { tone: 'progress', words: 'Being undone' }
    case 'failed':
      // Files a filing or an Undo couldn't put back: the note says where.
      return { tone: 'error', words: 'Files out of place' }
    case 'ignored':
      return { tone: 'idle', words: 'Ignored' }
  }
  return { tone: 'idle', words: state }
}

/** Which of the page's sections an album is in. */
export type InboxGroup = 'needs' | 'waiting' | 'filed' | 'ignored'

export function inboxGroup(it: Pick<InboxItem, 'state'>, mode: InboxList['mode']): InboxGroup {
  switch (it.state) {
    case 'filed':
      return 'filed'
    case 'ignored':
      return 'ignored'
    case 'new':
    case 'waiting':
    case 'filing':
    case 'undoing':
      return 'waiting'
    case 'sure':
      // In Automatic a sure album is filed at the next look.
      return mode === 'automatic' ? 'waiting' : 'needs'
  }
  return 'needs'
}

/** The page's opening sentence. */
export function inboxLede(list: Pick<InboxList, 'mode' | 'items'>): string {
  if (list.mode === 'off') return 'The music inbox is off. Turn it on under Files and naming.'
  const needs = list.items.filter((i) => inboxGroup(i, list.mode) === 'needs').length
  if (list.items.length === 0)
    return 'Nothing in the inbox: drop unsorted music into the _inbox folder in your music folder.'
  if (needs === 0) return 'Nothing waits for you.'
  return `${needs === 1 ? '1 album waits' : `${needs} albums wait`} for you: file it, pick its match, or leave it.`
}

/** "8 files · 393 MB · Artist/Album (2022) from its tags". */
export function inboxFacts(
  it: Pick<InboxItem, 'files' | 'size' | 'loose'>,
  bytes: (n: number) => string,
): string {
  const parts = [`${it.files} ${it.files === 1 ? 'file' : 'files'}`, bytes(it.size)]
  if (it.loose) parts.push('loose tracks')
  return parts.join(' · ')
}

/** A path's last two parts, for a file's move in the plan: "Glass Weather (2022)/01 - Barometer Falling.flac". */
export function shortPath(p: string): string {
  const parts = p.split(/[\\/]/).filter(Boolean)
  return parts.slice(-2).join('/')
}

/**
 * A guess's artist, with what tells two of one name apart:
 * "Saltmarsh (Group, GB)", "Saltmarsh (Person, NZ, the folk singer)".
 */
export function guessArtist(
  g: Pick<InboxGuess, 'artist' | 'artistType' | 'artistCountry' | 'artistDisambiguation'>,
): string {
  const about = [g.artistType, g.artistCountry, g.artistDisambiguation].filter(Boolean).join(', ')
  return about ? `${g.artist} (${about})` : g.artist
}

/** The ids of an album's best guess as shown (its plan's, or its first guess's), for File it. */
export function bestGuess(it: Pick<InboxItem, 'plan' | 'guesses'>): {
  groupMbid?: string
  artistMbid?: string
} {
  const g = it.plan ?? it.guesses[0]
  return g ? { groupMbid: g.groupMbid, artistMbid: g.artistMbid } : {}
}

/**
 * Each guess's artist (guessArtist), with the MusicBrainz id added where
 * two read the same: its first part when that tells them apart, else the
 * whole id.
 */
export function guessArtists(
  gs: Array<
    Pick<InboxGuess, 'artist' | 'artistType' | 'artistCountry' | 'artistDisambiguation' | 'artistMbid'>
  >,
): string[] {
  const names = gs.map(guessArtist)
  const short = (id: string) => id.split('-')[0] ?? id
  const count = (xs: string[], x: string) => xs.filter((y) => y === x).length
  const shorts = gs.map((g, i) => `${names[i]}\u0000${short(g.artistMbid)}`)
  return gs.map((g, i) => {
    const name = names[i] ?? g.artist
    if (count(names, name) < 2) return name
    const id = count(shorts, shorts[i] ?? '') < 2 ? short(g.artistMbid) : g.artistMbid
    return name.endsWith(')') ? `${name.slice(0, -1)}, MusicBrainz ${id})` : `${name} (MusicBrainz ${id})`
  })
}
