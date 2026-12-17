import { expect, it } from 'vitest'
import { extendEnd, serviceStatus, validPosition } from '../format'

const today = new Date(2026, 11, 17)

it('uses inclusive local calendar days and the same two-week warning as the overview', () => {
  expect(serviceStatus('20261216', today)).toBe('expired')
  expect(serviceStatus('20261217', today)).toBe('soon')
  expect(serviceStatus('20261231', today)).toBe('soon')
  expect(serviceStatus('20270101', today)).toBe('later')
  expect(serviceStatus('', today)).toBe('unknown')
  expect(serviceStatus('20260230', today)).toBe('unknown')
})

it('extends from today if expired and clamps dates at month end', () => {
  expect(extendEnd('2025-01-01', 3, today)).toBe('2027-03-17')
  expect(extendEnd('2027-01-31', 3, today)).toBe('2027-04-30')
  expect(extendEnd('2027-08-31', 6, today)).toBe('2028-02-29')
  expect(extendEnd('2028-02-29', 12, today)).toBe('2029-02-28')
})

it('keeps zero coordinates, leaves missing or invalid locations off the map', () => {
  expect(validPosition({ latitude: 0, longitude: 0 })).toBe(true)
  expect(validPosition({ latitude: null, longitude: 26 })).toBe(false)
  expect(validPosition({ latitude: 38, longitude: null })).toBe(false)
  expect(validPosition({ latitude: 38, longitude: 190 })).toBe(false)
  expect(validPosition({ latitude: NaN, longitude: 0 })).toBe(false)
})
