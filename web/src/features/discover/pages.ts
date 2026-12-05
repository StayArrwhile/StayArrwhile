/**
 * Joins an infinite row's pages, keeping the first of each title (kind and
 * TMDB id). Each TMDB page is cached on its own, so pages fetched at
 * different times can both hold a title whose popularity moved between
 * them: Discover's genre page showed Bugonia, The Abyss and others twice,
 * a row or two apart (field notes item 121).
 */
export function joinPages<T extends { kind: string; tmdbId: number }>(
  pages: { items: T[] }[] | undefined,
): T[] {
  const seen = new Set<string>()
  const out: T[] = []
  for (const p of pages ?? []) {
    for (const it of p.items) {
      const key = `${it.kind}:${it.tmdbId}`
      if (seen.has(key)) continue
      seen.add(key)
      out.push(it)
    }
  }
  return out
}
