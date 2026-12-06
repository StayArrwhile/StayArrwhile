import { describe, expect, it } from 'vitest'
import { bulkNoun, folderChoice, movedTo, rootKindOf, skipLine } from './bulkWords'
import { bulkActions } from './selection'

describe('bulk words (F29)', () => {
  it('counts titles in words', () => {
    expect(bulkNoun('film', 1)).toBe('1 film')
    expect(bulkNoun('film', 181)).toBe('181 films')
    expect(bulkNoun('series', 1)).toBe('1 series')
    expect(bulkNoun('artist', 2)).toBe('2 artists')
  })
  it('says what is skipped and why', () => {
    expect(skipLine({ reason: 'already on HD-1080p', count: 3 })).toBe('3 already on HD-1080p')
  })
  it('offers no subtitles for music', () => {
    expect(bulkActions('artist').map((a) => a.action)).not.toContain('subtitleProfile')
    expect(bulkActions('film').map((a) => a.label)).toEqual([
      'Quality profile…',
      'Monitoring…',
      'Subtitles…',
      'Root folder…',
      'Search…',
      'Refresh…',
      'Replace what doesn’t fit…',
      'Remove…',
    ])
  })

  // Item 104: moving titles to another root folder.
  it('moves every kind to a root folder of its own kind', () => {
    for (const k of ['film', 'series', 'artist'] as const) {
      expect(bulkActions(k).map((a) => a.action)).toContain('rootFolder')
    }
    expect(rootKindOf('film')).toBe('film')
    expect(rootKindOf('series')).toBe('tv')
    expect(rootKindOf('artist')).toBe('music')
  })
  it('names a root folder with its free space', () => {
    const gb = (n: number) => `${n / 1e9} GB`
    expect(folderChoice({ path: '/mnt/films2', freeBytes: 900e9, exists: true }, gb)).toBe(
      '/mnt/films2 · 900 GB free',
    )
    expect(folderChoice({ path: '/mnt/gone', freeBytes: 0, exists: false }, gb)).toBe('/mnt/gone · not found')
  })
  it('sends a root folder only when it changes, so Save never starts a move by itself', () => {
    expect(movedTo(2, 1)).toEqual({ rootFolderId: 2 })
    expect(movedTo(1, 1)).toEqual({})
    expect(movedTo(0, 1)).toEqual({})
    expect(movedTo(2, 1, '/mnt/films2')).toEqual({})
  })
})
