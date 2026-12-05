import { describe, expect, it } from 'vitest'
import { memoryReading } from './words'

const MB = 1 << 20

// Item 123: the owner's install read "511 MB · 100% of the 512 MB container
// limit" while StayArrwhile used about 83 MB; the rest was file cache.
describe('the Memory reading', () => {
  it('is the memory in use, with the reclaimable file cache said apart', () => {
    expect(
      memoryReading({ memoryBytes: 493 * MB, memoryAnonBytes: 83 * MB, memoryLimitBytes: 512 * MB }),
    ).toEqual({
      value: '83 MB',
      note: '16% of the 512 MB limit, plus 410 MB of file cache the system can reclaim',
      tone: undefined,
    })
  })

  it('warns by the memory in use alone, above 80% of the limit', () => {
    expect(
      memoryReading({ memoryBytes: 511 * MB, memoryAnonBytes: 100 * MB, memoryLimitBytes: 512 * MB }).tone,
    ).toBe(undefined)
    const high = memoryReading({
      memoryBytes: 500 * MB,
      memoryAnonBytes: 420 * MB,
      memoryLimitBytes: 512 * MB,
    })
    expect(high.tone).toBe('warn')
    expect(high.note).toBe('82% of the 512 MB limit, plus 80 MB of file cache the system can reclaim')
  })

  it('leaves the cache out when there is none to speak of', () => {
    expect(
      memoryReading({ memoryBytes: 60 * MB, memoryAnonBytes: 60 * MB, memoryLimitBytes: 1024 * MB }).note,
    ).toBe('6% of the 1.0 GB limit')
  })

  it('outside Docker: the runtime memory, and no limit', () => {
    expect(memoryReading({ memoryBytes: 52 * MB, memoryAnonBytes: 0 })).toEqual({
      value: '52 MB',
      note: 'No container limit set',
    })
  })
})
