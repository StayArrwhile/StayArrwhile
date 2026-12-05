import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { findSettings, settingsIndex } from './settingsIndex'

const features = join(__dirname, '..', 'features')
const source = (files: string[]) => files.map((f) => readFileSync(join(features, f), 'utf8')).join('\n')
const esc = (t: string) => t.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

describe('the palette’s settings index (v0.3.3)', () => {
  it('names only groups and fields the pages really have', () => {
    for (const e of settingsIndex) {
      const s = source(e.files)
      expect(s, `${e.page} · ${e.group}: #${e.hash}`).toContain(`id="${e.hash}"`)
      // A SettingsGroup's title, or an h2 of its own (Profiles).
      expect(s, `${e.page} · ${e.group}: its heading`).toMatch(
        new RegExp(`title="${esc(e.group)}"|<h2[^>]*>\\s*${esc(e.group)}[\\s{<]`),
      )
      for (const f of e.fields) {
        expect(s, `${e.page} · ${e.group}: “${f}”`).toMatch(new RegExp(`(label|title)="${esc(f)}"`))
      }
    }
  })

  it('finds a group by its heading and a field by its label, best match first', () => {
    expect(findSettings('q')).toEqual([])
    const quiet = findSettings('quiet')
    expect(quiet[0]?.entry.hash).toBe('quiet-hours')
    expect(quiet[0]?.field).toBeUndefined()
    expect(findSettings('port')[0]).toMatchObject({
      field: 'Port',
      entry: { path: '/settings/general', hash: 'server' },
    })
    expect(findSettings('hardlink')[0]).toMatchObject({
      field: 'Hardlinks',
      entry: { hash: 'import-behaviour' },
    })
    expect(findSettings('flaresolverr')[0]?.entry).toMatchObject({
      path: '/indexers',
      hash: 'search-settings',
    })
    // v0.4.0: the stalled rescue's "No seeders for" rule too.
    expect(findSettings('seeders').map((h) => h.entry.page)).toEqual([
      'Files and naming',
      'Autopilot',
      'Profiles',
    ])
  })
})
