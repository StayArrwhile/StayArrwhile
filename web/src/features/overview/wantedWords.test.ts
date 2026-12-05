import { wantedCount, type Pressure } from './wantedWords'

const base: Pressure = {
  monitored: 500,
  onDisk: 387,
  wanted: 113,
  cutoffUnmet: 4,
  failed: 0,
  reading: 77,
  word: 'Stormy',
}

// Field notes item 5: the rail counted films and series as one number.
describe('the Wanted rail subtitle', () => {
  it('counts each kind', () => {
    expect(wantedCount({ ...base, wantedFilms: 78, wantedEpisodes: 35, wantedAlbums: 0 })).toBe(
      '113 missing (78 films · 35 episodes) · 4 below cutoff',
    )
  })
  it('says one, not ones', () => {
    expect(wantedCount({ ...base, cutoffUnmet: 0, wantedFilms: 1, wantedEpisodes: 0, wantedAlbums: 1 })).toBe(
      '2 missing (1 film · 1 album) · 0 below cutoff',
    )
  })
  it('stays plain when nothing is missing', () => {
    expect(wantedCount({ ...base, wantedFilms: 0, wantedEpisodes: 0, wantedAlbums: 0 })).toBe(
      '0 missing · 4 below cutoff',
    )
  })
})
