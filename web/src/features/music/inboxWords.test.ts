import { describe, expect, it } from 'vitest'
import {
  bestGuess,
  guessArtist,
  guessArtists,
  inboxFacts,
  inboxGroup,
  inboxLede,
  inboxTone,
  shortPath,
} from './inboxWords'

describe('Music inbox words', () => {
  it('says every state with a symbol word, never colour alone', () => {
    expect(inboxTone('sure')).toEqual({ tone: 'ok', words: 'Sure' })
    expect(inboxTone('unsure')).toEqual({ tone: 'warn', words: 'Not sure' })
    expect(inboxTone('unknown').words).toBe('Not identified')
    expect(inboxTone('had').words).toBe('In the library already')
    expect(inboxTone('waiting').words).toBe('Waiting')
    expect(inboxTone('filed').words).toBe('Filed')
    expect(inboxTone('undoing')).toEqual({ tone: 'progress', words: 'Being undone' })
    // Failed: files a filing (or an Undo) couldn't put back; the note says where.
    expect(inboxTone('failed')).toEqual({ tone: 'error', words: 'Files out of place' })
  })
  it('puts a sure album under Needs you in Ask me, and waiting in Automatic', () => {
    expect(inboxGroup({ state: 'sure' }, 'ask')).toBe('needs')
    expect(inboxGroup({ state: 'sure' }, 'automatic')).toBe('waiting')
    expect(inboxGroup({ state: 'unsure' }, 'automatic')).toBe('needs')
    expect(inboxGroup({ state: 'had' }, 'ask')).toBe('needs')
    expect(inboxGroup({ state: 'filed' }, 'ask')).toBe('filed')
    expect(inboxGroup({ state: 'undoing' }, 'ask')).toBe('waiting')
    expect(inboxGroup({ state: 'ignored' }, 'ask')).toBe('ignored')
  })
  it('opens the page with how things stand', () => {
    expect(inboxLede({ mode: 'off', items: [] })).toContain('The music inbox is off')
    expect(inboxLede({ mode: 'ask', items: [] })).toContain('Nothing in the inbox')
    const item = (state: 'sure' | 'unsure' | 'filed') => ({ state }) as never
    expect(inboxLede({ mode: 'ask', items: [item('sure'), item('unsure'), item('filed')] })).toBe(
      '2 albums wait for you: file it, pick its match, or leave it.',
    )
    expect(inboxLede({ mode: 'automatic', items: [item('filed')] })).toBe('Nothing waits for you.')
  })
  it('lists what an album holds, and a file’s new place in short', () => {
    expect(inboxFacts({ files: 8, size: 10, loose: false }, (n) => `${n} B`)).toBe('8 files · 10 B')
    expect(inboxFacts({ files: 1, size: 3, loose: true }, (n) => `${n} B`)).toBe(
      '1 file · 3 B · loose tracks',
    )
    expect(shortPath('/media/music/The Northern Arc/Glass Weather (2022)/01 - Barometer Falling.flac')).toBe(
      'Glass Weather (2022)/01 - Barometer Falling.flac',
    )
  })
})

describe('Music inbox guesses', () => {
  it('names a guess’s artist with what tells two of one name apart', () => {
    expect(guessArtist({ artist: 'Saltmarsh', artistType: 'Group', artistCountry: 'GB' })).toBe(
      'Saltmarsh (Group, GB)',
    )
    expect(
      guessArtist({
        artist: 'Saltmarsh',
        artistType: 'Person',
        artistCountry: 'NZ',
        artistDisambiguation: 'folk singer',
      }),
    ).toBe('Saltmarsh (Person, NZ, folk singer)')
    expect(guessArtist({ artist: 'Tidewater' })).toBe('Tidewater')
  })
  it('files the best guess as shown, by its ids', () => {
    const g = { groupMbid: 'g1', artistMbid: 'a1' } as never
    expect(bestGuess({ plan: g, guesses: [] })).toEqual({ groupMbid: 'g1', artistMbid: 'a1' })
    expect(bestGuess({ plan: undefined, guesses: [g] })).toEqual({ groupMbid: 'g1', artistMbid: 'a1' })
    expect(bestGuess({ plan: undefined, guesses: [] })).toEqual({})
  })
})

describe('Music inbox guesses described alike', () => {
  it('adds the MusicBrainz id where two artists read the same', () => {
    const g = (artistMbid: string) => ({
      artist: 'Saltmarsh',
      artistType: 'Group',
      artistCountry: 'GB',
      artistMbid,
    })
    expect(guessArtists([g('1a2b3c4d-0000'), g('5e6f7a8b-0000')])).toEqual([
      'Saltmarsh (Group, GB, MusicBrainz 1a2b3c4d)',
      'Saltmarsh (Group, GB, MusicBrainz 5e6f7a8b)',
    ])
    expect(
      guessArtists([g('00000000-0000-4000-9000-000000000301'), g('00000000-0000-4000-9000-000000000302')]),
    ).toEqual([
      'Saltmarsh (Group, GB, MusicBrainz 00000000-0000-4000-9000-000000000301)',
      'Saltmarsh (Group, GB, MusicBrainz 00000000-0000-4000-9000-000000000302)',
    ])
    expect(guessArtists([g('a'), { ...g('b'), artistCountry: 'NZ' }])).toEqual([
      'Saltmarsh (Group, GB)',
      'Saltmarsh (Group, NZ)',
    ])
  })
})
