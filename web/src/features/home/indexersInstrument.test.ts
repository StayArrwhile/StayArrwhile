import { describe, expect, it } from 'vitest'
import { indexersInstrument } from './indexersInstrument'

// Item 165: Home's Indexers instrument read "2 of 6" over "● All 6
// answering". Over every way six indexers can be up, resting, failing or
// switched off (and an older server's counts, which leave some out), the
// number and the line can't disagree.
describe("Home's Indexers instrument", () => {
  it('never says all answer unless the number says so, and counts what it names', () => {
    for (let up = 0; up <= 6; up++)
      for (let resting = 0; up + resting <= 6; resting++)
        for (let failing = 0; up + resting + failing <= 6; failing++)
          for (const off of [0, 1])
            for (const told of [true, false]) {
              const total = told ? up + resting + failing : 6
              const c = told
                ? {
                    indexersUp: up,
                    indexersTotal: total,
                    indexersResting: resting,
                    indexersFailing: failing,
                    indexersOff: off,
                  }
                : { indexersUp: up, indexersTotal: total }
              const r = indexersInstrument(c)
              const said = `${JSON.stringify(c)} → ${r.value} · ${r.text}`
              if (total === 0) {
                expect(r.value, said).toMatch(/^None/)
                continue
              }
              expect(r.value, said).toBe(`${up} of ${total}`)
              const all = /answering\./.test(r.text)
              expect(all, said).toBe(up === total)
              expect(r.tone === 'ok', said).toBe(up === total)
              const named = (re: RegExp) => Number(re.exec(r.text)?.[1] ?? 0)
              if (!all) expect(named(/(\d+) failing/) + named(/(\d+) resting/), said).toBe(total - up)
              expect(r.text.includes(`${off} switched off`), said).toBe(told && off > 0)
            }
  })

  it('says the owner’s case plainly', () => {
    // Two answer of six switched on: four don't, and the line says so.
    const r = indexersInstrument({
      indexersUp: 2,
      indexersTotal: 6,
      indexersResting: 3,
      indexersFailing: 1,
      indexersOff: 1,
    })
    expect(r).toEqual({
      value: '2 of 6',
      tone: 'error',
      text: '1 failing and waiting on you, 3 resting. · 1 switched off',
    })
    expect(indexersInstrument({ indexersUp: 0, indexersTotal: 0, indexersOff: 2 }).text).toBe(
      'All 2 switched off: searches have nowhere to look.',
    )
  })
})
