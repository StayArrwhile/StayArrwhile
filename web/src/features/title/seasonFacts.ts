import type { Episode } from '@/api/series'
import { qualityWords } from '@/lib/qualityWords'

type Key = 'quality' | 'video' | 'hdr' | 'audio' | 'subs'
const KEYS: Key[] = ['quality', 'video', 'hdr', 'audio', 'subs']

/** The subtitle languages a file has (not forced tracks), in order, once each. */
export function subtitleLanguages(e: Pick<Episode, 'copy'>): string[] {
  const subs = e.copy?.subtitles ?? []
  return [...new Set(subs.filter((s) => s.language && !s.forced).map((s) => s.language))].sort((a, b) =>
    a.localeCompare(b),
  )
}

/** "subtitles in 27 languages", "English subtitles", "no subtitles". */
export function subtitleWords(langs: string[]): string {
  if (langs.length === 0) return 'no subtitles'
  if (langs.length === 1) return `${langs[0]} subtitles`
  return `subtitles in ${langs.length} languages`
}

function factsOf(e: Episode): Record<Key, string> | null {
  if (!e.file) return null
  const c = e.copy
  return {
    quality: qualityWords(e.file.quality || c?.quality),
    video: c?.videoCodec ?? '',
    hdr: c?.hdr[0] ?? '',
    audio: c?.audio ?? '',
    // Only known when the file's facts have been read, from any source.
    subs: c ? subtitleLanguages(e).join('\n') : '',
  }
}

function say(k: Key, v: string): string {
  return k === 'subs' ? subtitleWords(v ? v.split('\n') : []) : v
}

export interface SeasonFactsWords {
  /** "All 8 episodes", "The 5 episodes here", "Most episodes here". */
  lead: string
  /** "1080p web", "H.264", "DD+ 5.1", "subtitles in 27 languages". */
  facts: string[]
  /** The languages behind the subtitle count, for Show. */
  languages: string[]
  /** Per episode id: what its file has that the season's doesn't ("720p web"). */
  differs: Map<number, string>
}

/**
 * What a season's files have in common, said once above the list, and what
 * sets a row apart (field notes item 103). A fact is the season's when more
 * than half the files here share it; a file that has something else says
 * so on its row. An episode without a file adds nothing.
 */
export function seasonFacts(eps: Episode[]): SeasonFactsWords {
  const files = eps
    .map((e) => [e, factsOf(e)] as const)
    .filter((x): x is [Episode, Record<Key, string>] => !!x[1])
  const out: SeasonFactsWords = { lead: '', facts: [], languages: [], differs: new Map() }
  if (files.length === 0) return out
  const season: Partial<Record<Key, string>> = {}
  // A file whose facts haven't been read yet neither counts nor differs.
  const known = (e: Episode, f: Record<Key, string>, k: Key) => (k === 'subs' ? !!e.copy : f[k] !== '')
  for (const k of KEYS) {
    const count = new Map<string, number>()
    let n = 0
    for (const [e, f] of files) {
      if (!known(e, f, k)) continue
      n++
      count.set(f[k], (count.get(f[k]) ?? 0) + 1)
    }
    const best = [...count.entries()].sort((a, b) => b[1] - a[1])[0]
    if (best && best[1] * 2 > n) season[k] = best[0]
  }
  for (const k of KEYS) {
    const v = season[k]
    if (v === undefined || v === '') continue
    out.facts.push(say(k, v))
    if (k === 'subs') out.languages = v.split('\n')
  }
  let differ = false
  for (const [e, f] of files) {
    // No subtitles, on a file that has been read, is a difference.
    const own = KEYS.filter((k) => known(e, f, k) && f[k] !== season[k]).map((k) => say(k, f[k]))
    if (own.length > 0) {
      differ = true
      out.differs.set(e.id, own.join(' · '))
    }
  }
  const n = files.length
  out.lead = differ
    ? 'Most episodes here'
    : n === eps.length
      ? n === 1
        ? 'The episode'
        : `All ${n} episodes`
      : n === 1
        ? 'The episode here'
        : `The ${n} episodes here`
  return out
}
