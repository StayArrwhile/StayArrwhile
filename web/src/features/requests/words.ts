/** 'film' | 'series' | 'album' for a request kind. */
export function kindWord(kind: string) {
  return kind === 'series' ? 'series' : kind === 'music' ? 'album' : 'film'
}
