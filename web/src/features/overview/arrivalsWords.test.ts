import { describe, expect, it } from 'vitest'
import { tintStyle, weekSize } from './arrivalsWords'

describe('This week', () => {
  it('sizes in GB (TB past 1000 GB)', () => {
    expect(weekSize(182e9)).toEqual({ value: '182', unit: 'GB' })
    expect(weekSize(0)).toEqual({ value: '0', unit: 'GB' })
    expect(weekSize(1.4e12)).toEqual({ value: '1.4', unit: 'TB' })
    expect(weekSize(4.2e9)).toEqual({ value: '4.2', unit: 'GB' })
    expect(weekSize(380e6)).toEqual({ value: '380', unit: 'MB' })
    expect(weekSize(2e5)).toEqual({ value: '1', unit: 'MB' })
  })
})

describe('the poster tint', () => {
  it('sets the accent only', () => {
    expect(tintStyle(undefined)).toBeUndefined()
    expect(tintStyle({ accent: '#aa8844', light: '#ccaa66', from: 'Northlight' })).toMatchObject({
      '--brass': '#aa8844',
      '--brass-light': '#ccaa66',
    })
  })
})
