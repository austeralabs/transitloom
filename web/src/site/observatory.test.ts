import { describe, expect, it } from 'vitest'
import { OBSERVATORY, coverageTier } from './observatoryData'

describe('observatoryData', () => {
  it('classifies country coverage tiers consistently', () => {
    expect(coverageTier({ activeGtfs: 50, realtimeFeeds: 12 })).toBe('strong')
    expect(coverageTier({ activeGtfs: 8, realtimeFeeds: 1 })).toBe('partial')
    expect(coverageTier({ activeGtfs: 2, realtimeFeeds: 0 })).toBe('sparse')
  })

  it('has valid unique ISO-2 country entries', () => {
    const codes = new Set(OBSERVATORY.countries.map((c) => c.code))
    expect(codes.size).toBe(OBSERVATORY.countries.length)
    expect(codes.has('TR')).toBe(true)
  })
})
