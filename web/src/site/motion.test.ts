import { describe, expect, it } from 'vitest'
import { clamp, glide, pointAtHeight, progressAtTop, smooth, STEP_ENDS, stepAt, topForProgress, threadPoints, type ThreadPiece } from './motion'

const PIECES: ThreadPiece[] = [
  { fromX: 1000, toX: 20, startY: 100, bendY: 400, sag: 60, endY: 900 },
  { fromX: 20, toX: 1000, startY: 900, bendY: 900, sag: 60, endY: 1500 },
]

describe('site motion', () => {
  it('keeps the thread always going down, so a height names one place on it', () => {
    const points = threadPoints(PIECES)
    for (let i = 1; i < points.length; i++) expect(points[i].y).toBeGreaterThanOrEqual(points[i - 1].y)
  })

  it('says where the thread is on a margin and across the page', () => {
    const points = threadPoints(PIECES)
    expect(pointAtHeight(points, 300)).toMatchObject({ x: 1000, y: 300, leg: 0, crossing: null })
    const middle = pointAtHeight(points, 460)
    expect(middle.leg).toBe(0)
    expect(middle.x).toBeCloseTo(510, -1)
    expect(middle.crossing).toBeCloseTo(0.5, 1)
    expect(pointAtHeight(points, 1200)).toMatchObject({ x: 1000, leg: 1, crossing: null })
  })

  it('stays on the thread beyond both ends', () => {
    const points = threadPoints(PIECES)
    expect(pointAtHeight(points, 0).y).toBe(100)
    expect(pointAtHeight(points, 9999).y).toBe(1500)
  })

  it('crosses in the direction each piece runs', () => {
    const points = threadPoints(PIECES)
    expect(Math.cos(pointAtHeight(points, 460).angle)).toBeLessThan(0)
    expect(Math.cos(pointAtHeight(points, 960).angle)).toBeGreaterThan(0)
  })

  it('glides towards its target and then stops there', () => {
    let value = 0
    for (let i = 0; i < 200 && value !== 100; i++) value = glide(value, 100, 0.5)
    expect(value).toBe(100)
    expect(glide(0, 100, 0.5)).toBeLessThan(100)
  })

  it('finds the same place by scrolling and by clicking a step', () => {
    for (const wide of [true, false]) {
      for (const progress of STEP_ENDS) {
        expect(progressAtTop(topForProgress(progress, 1500, 800, wide), 1500, 800, wide)).toBeCloseTo(progress, 5)
      }
    }
    expect(progressAtTop(500, 1500, 800, true)).toBe(0)
    expect(progressAtTop(-5000, 1500, 800, true)).toBe(1)
  })

  it('rests each step on itself', () => {
    expect(STEP_ENDS.map(stepAt)).toEqual([0, 1, 2, 3])
  })

  it('keeps the four steps in range at both ends of the scroll', () => {
    expect([0, 0.12, 0.125, 0.29, 0.62, 0.625, 1].map(stepAt)).toEqual([0, 0, 1, 2, 2, 3, 3])
  })

  it('stays between its ends', () => {
    expect(clamp(-1)).toBe(0)
    expect(clamp(2)).toBe(1)
    expect(smooth(0)).toBe(0)
    expect(smooth(1)).toBe(1)
  })
})
