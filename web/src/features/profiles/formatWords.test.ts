import { describe, expect, it } from 'vitest'
import type { CustomFormat } from '@/api/films'
import { conditionWords } from './formatWords'

const spec = (name: string, negate = false) => ({
  name,
  implementation: 'ResolutionSpecification',
  negate,
  required: true,
})
const format = (...specifications: ReturnType<typeof spec>[]) =>
  ({ id: 1, name: 'F', includeCustomFormatWhenRenaming: false, specifications }) as unknown as CustomFormat

describe('conditionWords', () => {
  it('says "not" once for a negated condition named "Not 2160p"', () => {
    expect(conditionWords(format(spec('x265'), spec('Not 2160p', true)))).toBe('x265 · Not 2160p')
    expect(conditionWords(format(spec('Non-English', true)))).toBe('Non-English')
    expect(conditionWords(format(spec('No x265', true)))).toBe('No x265')
  })

  it('adds "not" to a negated condition that doesn\'t say it', () => {
    expect(conditionWords(format(spec('HDR', true), spec('DV')))).toBe('not HDR · DV')
    expect(conditionWords(format(spec('Notable group', true)))).toBe('not Notable group')
    expect(conditionWords(format(spec('Nordic', true)))).toBe('not Nordic')
  })

  it('is empty with no conditions', () => {
    expect(conditionWords(format())).toBe('')
  })
})
