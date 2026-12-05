import type { Indexer, IndexerInput } from '@/api/indexers'

/** The edit form's starting values (secrets left empty: empty keeps them). */
export function inputFrom(ix: Indexer): IndexerInput {
  return {
    name: ix.name,
    kind: ix.kind,
    definitionId: ix.definitionId,
    url: ix.url,
    apiPath: ix.apiPath,
    apiKey: '',
    auth: ix.auth === 'cookie' ? 'cookie' : 'apikey',
    cookie: '',
    settings: { ...ix.settings },
    categories: ix.categories,
    tvCategories: ix.tvCategories,
    musicCategories: ix.musicCategories,
    priority: ix.priority,
    enabled: ix.enabled,
    enableRss: ix.enableRss,
    enableSearch: ix.enableSearch,
    minSeeders: ix.minSeeders,
    tags: ix.tags,
    flaresolverr: ix.flaresolverr,
    searchTimeoutS: ix.searchTimeoutS ?? 0,
    queryLimit: ix.queryLimit,
    grabLimit: ix.grabLimit,
    resultLimit: ix.resultLimit,
    rssIntervalMin: ix.rssIntervalMin,
  }
}

/**
 * How an indexer is used, apart from how it is reached: what a replacement
 * keeps (137 W1-4). "Replace with a direct connection" swaps the address
 * and the key, never the tags, order, limits or categories the owner set.
 * Empty category lists are left out, so the new site's own apply.
 */
export function usageOf(ix: Indexer): Partial<IndexerInput> {
  const cats = (c: number[] | undefined) => (c && c.length ? c : undefined)
  const kept: Partial<IndexerInput> = {
    priority: ix.priority,
    enableRss: ix.enableRss,
    enableSearch: ix.enableSearch,
    minSeeders: ix.minSeeders,
    tags: ix.tags,
    searchTimeoutS: ix.searchTimeoutS ?? 0,
    queryLimit: ix.queryLimit,
    grabLimit: ix.grabLimit,
    resultLimit: ix.resultLimit,
    rssIntervalMin: ix.rssIntervalMin,
    categories: cats(ix.categories),
    tvCategories: cats(ix.tvCategories),
    musicCategories: cats(ix.musicCategories),
  }
  for (const k of Object.keys(kept) as (keyof IndexerInput)[]) if (kept[k] === undefined) delete kept[k]
  return kept
}
