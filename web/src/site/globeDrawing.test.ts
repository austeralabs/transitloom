import { describe, expect, it } from 'vitest'
import { countryAt, project, turnTo, unproject } from './globeDrawing'
import world from './world.json'

describe('globe', () => {
  const view = { lon: 170, lat: 25 }

  it('finds the place under a point again, across the date line too', () => {
    for (const [lon, lat] of [[170, 25], [-150, 60], [120, -20]]) {
      const { x, y, z } = project(lon, lat, view)
      expect(z).toBeGreaterThan(0)
      const back = unproject(x, y, view)!
      expect(back.lon).toBeCloseTo(lon)
      expect(back.lat).toBeCloseTo(lat)
    }
    expect(project(-10, -25, view).z).toBeCloseTo(-1)
    expect(unproject(0.8, 0.8, view)).toBeNull()
  })

  it('turns the short way round', () => {
    expect(turnTo(170, -170)).toBe(190)
    expect(turnTo(-725, 0)).toBe(-720)
  })

  it('names the country at a place', () => {
    expect(countryAt(world, { lon: 32.9, lat: 39.9 })).toBe('TR')
    expect(countryAt(world, { lon: 10, lat: 51 })).toBe('DE')
    expect(countryAt(world, { lon: 28.2, lat: -29.5 })).toBe('LS')
    expect(countryAt(world, { lon: 104.5, lat: 1.5 })).toBe('SG')
    expect(countryAt(world, { lon: -30, lat: 30 })).toBe('')
  })
})
