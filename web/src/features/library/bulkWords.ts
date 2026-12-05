import type { BulkKind, BulkResult } from '@/api/bulk'

/** The changes a bulk action makes (F29). */
export type BulkAction =
  'profile' | 'monitored' | 'subtitleProfile' | 'rootFolder' | 'search' | 'refresh' | 'delete'

/** "1 film", "12 series", "3 artists". */
export function bulkNoun(kind: BulkKind, n: number): string {
  if (kind === 'series') return `${n} series`
  const one = kind === 'film' ? 'film' : 'artist'
  return n === 1 ? `1 ${one}` : `${n} ${one}s`
}

/** A skipped group in words: "3 already on HD-1080p". */
export function skipLine(s: BulkResult['skipped'][number]): string {
  return `${s.count} ${s.reason}`
}

/** The root folders' kind for a kind of title (item 104). */
export function rootKindOf(kind: BulkKind): 'film' | 'tv' | 'music' {
  return kind === 'film' ? 'film' : kind === 'series' ? 'tv' : 'music'
}

/** A root folder to move to, as a choice: "/mnt/films2 · 1.2 TB free". */
export function folderChoice(
  f: { path: string; freeBytes: number; exists: boolean },
  bytes: (n: number) => string,
): string {
  return f.exists ? `${f.path} · ${bytes(f.freeBytes)} free` : `${f.path} · not found`
}

/**
 * The update's rootFolderId: only when it changes, so a Save of other
 * settings never starts a move, and never while one runs (the title keeps
 * its old folder until its files are there).
 */
export function movedTo(picked: number, current: number, movingTo?: string): { rootFolderId?: number } {
  return !movingTo && picked > 0 && picked !== current ? { rootFolderId: picked } : {}
}
