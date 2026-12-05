import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { qualityWords } from './qualityWords'

// The same table internal/quality/words_test.go reads, so the server and
// the interface say a quality the same way.
const cases = JSON.parse(
  readFileSync(join(__dirname, '..', '..', '..', 'testdata', 'quality-words.json'), 'utf8'),
) as Array<{ name: string; words: string }>

describe('qualityWords (items 103, 92)', () => {
  it.each(cases)('$name → $words', ({ name, words }) => {
    expect(qualityWords(name)).toBe(words)
  })
})
