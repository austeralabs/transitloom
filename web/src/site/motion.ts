import { useEffect, useRef, type RefObject } from 'react'

export const clamp = (value: number, low = 0, high = 1) => Math.min(high, Math.max(low, value))
export const smooth = (t: number) => t * t * (3 - 2 * t)
export const stillMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

// Shares of the data path's scroll follow how much happens in each step, so that none feels rushed: a little, then a lot.
const STEP_STARTS = [0, 0.125, 0.29, 0.625]

/** Which of the data path's four steps a progress from 0 to 1 is on. */
export const stepAt = (progress: number) => STEP_STARTS.findLastIndex((start) => progress >= start)

/** Where each step of the data path comes to rest: the picture has done what that step says, and the next has not begun. */
export const STEP_ENDS = [0.1, 0.27, 0.6, 1]

/**
 * The data path's progress is its place on the page, so scrolling and clicking a step can never disagree. Wide screens hold the
 * section while it plays out; on a phone it scrolls past under a picture that stays. `headerHeight` applies to the wide layout.
 */
const scrollSpan = (height: number, viewport: number, wide: boolean, headerHeight = 64) => (wide ? height - viewport + headerHeight : height - viewport * 0.45)
const startTop = (viewport: number, wide: boolean) => (wide ? 0 : viewport * 0.35)

export const progressAtTop = (top: number, height: number, viewport: number, wide: boolean) =>
  clamp((startTop(viewport, wide) - top) / Math.max(1, scrollSpan(height, viewport, wide)))

/** Where the section's top must be on the screen for a given progress: the inverse of `progressAtTop`. */
export const topForProgress = (progress: number, height: number, viewport: number, wide: boolean) =>
  startTop(viewport, wide) - progress * scrollSpan(height, viewport, wide)

/** Moves a value part of the way to its target, so that a wheel's separate notches read as one glide; arrives exactly once close. */
export function glide(current: number, target: number, closeEnough: number, rate = 0.16) {
  const next = current + (target - current) * rate
  return Math.abs(target - next) < closeEnough ? target : next
}

export type ThreadPiece = { fromX: number; toX: number; startY: number; bendY: number; sag: number; endY: number; dye?: string }
/** A point on the thread. `leg` is its piece; `crossing` runs 0 to 1 while it crosses the page, and is null on a margin. */
export type ThreadPoint = { x: number; y: number; leg: number; crossing: number | null }

/** Each piece runs down one margin, curves across to the other in the gap between sections, and runs on down. */
export function pieceToPath({ fromX, toX, startY, bendY, sag, endY }: ThreadPiece) {
  return `M${fromX} ${startY}L${fromX} ${bendY}C${fromX} ${bendY + sag} ${toX} ${bendY + sag} ${toX} ${bendY + sag * 2}L${toX} ${endY}`
}

/** The thread as points in page order, with y always rising: only the crossing needs many of them. */
export function threadPoints(pieces: ThreadPiece[], perCrossing = 90): ThreadPoint[] {
  const points: ThreadPoint[] = []
  pieces.forEach(({ fromX, toX, startY, bendY, sag, endY }, leg) => {
    points.push({ x: fromX, y: startY, leg, crossing: null })
    for (let n = 0; n <= perCrossing; n++) {
      const t = n / perCrossing
      const u = 1 - t
      points.push({
        x: fromX * (u * u * u + 3 * u * u * t) + toX * (3 * u * t * t + t * t * t),
        y: bendY + sag * (3 * u * u * t + 3 * u * t * t + 2 * t * t * t),
        leg,
        crossing: t,
      })
    }
    points.push({ x: toX, y: endY, leg, crossing: null })
  })
  return points
}

/** Where the thread is at a height of the page, between its two nearest points. */
export function pointAtHeight(points: ThreadPoint[], y: number): ThreadPoint & { angle: number } {
  let low = 0
  let high = points.length - 1
  while (low < high) {
    const middle = (low + high) >> 1
    if (points[middle].y < y) low = middle + 1
    else high = middle
  }
  const after = points[low]
  const before = points[Math.max(0, low - 1)]
  const span = after.y - before.y
  const share = span > 0 ? clamp((y - before.y) / span) : 1
  const angle = Math.atan2(after.y - before.y, after.x - before.x)
  return {
    x: before.x + (after.x - before.x) * share,
    y: before.y + span * share,
    leg: after.leg,
    crossing: after.crossing === null || before.crossing === null ? null : before.crossing + (after.crossing - before.crossing) * share,
    angle: span === 0 && after.x === before.x ? Math.PI / 2 : angle,
  }
}

/** Draws on scroll, at most once per frame, for as long as `draw` says it is still gliding; `layout` runs whenever the page changes size. */
export function useScrollDrawing(root: RefObject<Element | null>, layout: () => void, draw: () => boolean) {
  const latest = useRef({ layout, draw })
  useEffect(() => {
    latest.current = { layout, draw }
  })

  useEffect(() => {
    let queued = false
    const frame = () => {
      queued = false
      if (latest.current.draw()) request()
    }
    const request = () => {
      if (!queued) {
        queued = true
        requestAnimationFrame(frame)
      }
    }
    const relayout = () => {
      latest.current.layout()
      request()
    }
    const observer = new ResizeObserver(relayout)
    if (root.current) observer.observe(root.current)
    window.addEventListener('scroll', request, { passive: true })
    document.fonts?.ready.then(relayout)
    relayout()
    return () => {
      observer.disconnect()
      window.removeEventListener('scroll', request)
    }
  }, [root])
}
