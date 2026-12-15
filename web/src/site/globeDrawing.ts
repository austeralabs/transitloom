import { OBSERVATORY, coverageTier, type CoverageTier } from './observatoryData'

/** Natural Earth borders at 1:110m (public domain). A ring is a flat list of longitudes and latitudes in tenths of a degree. */
export type Shape = { code: string; rings: number[][] }
/** The point of the earth that faces the viewer, in degrees. */
export type View = { lon: number; lat: number }

const RAD = Math.PI / 180

/** Where a place lies on a globe of radius 1, with y down the screen; it is on the far side when z is negative. */
export function project(lon: number, lat: number, view: View) {
  const turn = (lon - view.lon) * RAD
  const ring = Math.cos(lat * RAD)
  const height = Math.sin(lat * RAD)
  const toward = ring * Math.cos(turn)
  const tilt = view.lat * RAD
  return { x: ring * Math.sin(turn), y: toward * Math.sin(tilt) - height * Math.cos(tilt), z: height * Math.sin(tilt) + toward * Math.cos(tilt) }
}

/** The inverse of `project` for the near side, or null beside the globe. */
export function unproject(x: number, y: number, view: View): View | null {
  const square = x * x + y * y
  if (square > 1) return null
  const z = Math.sqrt(1 - square)
  const tilt = view.lat * RAD
  const height = z * Math.sin(tilt) - y * Math.cos(tilt)
  const toward = z * Math.cos(tilt) + y * Math.sin(tilt)
  return { lon: turnTo(0, view.lon + Math.atan2(x, toward) / RAD), lat: Math.asin(height) / RAD }
}

/** The longitude equal to `to` that is the shortest turn away from `from`. */
export const turnTo = (from: number, to: number) => from + ((((to - from) % 360) + 540) % 360) - 180

/** The listed countries too small for the borders' scale: the globe shows them as dots. */
export const dots = (shapes: Shape[]) =>
  OBSERVATORY.countries.flatMap(({ code, lon, lat }) => (lon === null || lat === null || shapes.some((shape) => shape.code === code) ? [] : [{ code, lon, lat }]))

/** The country a place is in, or the dot within a finger's reach of it; an empty string at sea. */
export function countryAt(shapes: Shape[], { lon, lat }: View) {
  const x = lon * 10
  const y = lat * 10
  const within = ({ rings }: Shape) => {
    let inside = false
    for (const ring of rings) {
      for (let i = 0, j = ring.length - 2; i < ring.length; j = i, i += 2) {
        const [ax, ay, bx, by] = [ring[i], ring[i + 1], ring[j], ring[j + 1]]
        if (ay > y !== by > y && x < ((bx - ax) * (y - ay)) / (by - ay) + ax) inside = !inside
      }
    }
    return inside
  }
  const near = dots(shapes).find((dot) => project(dot.lon, dot.lat, { lon, lat }).z > Math.cos(1.5 * RAD))
  return near?.code ?? shapes.find(within)?.code ?? ''
}

export const TIER_COLORS: Record<CoverageTier, string> = { strong: '#e3eaff', partial: '#8ea8ff', sparse: '#4f6bb8' }
const UNLISTED = '#2b3d63'
const PICKED = '#ffba75'
const SEA = '#152443'

const tiers = new Map(OBSERVATORY.countries.map((country) => [country.code, coverageTier(country)]))

/** Draws the globe into a square of `size` pixels. */
export function drawGlobe(ctx: CanvasRenderingContext2D, size: number, shapes: Shape[], view: View, picked: string) {
  const middle = size / 2
  const radius = globeRadius(size)
  const disc = () => {
    ctx.beginPath()
    ctx.arc(middle, middle, radius, 0, Math.PI * 2)
  }
  const shade = (stops: [number, string][], from = 0, to = radius, x = middle, y = middle) => {
    const gradient = ctx.createRadialGradient(x, y, from, middle, middle, to)
    for (const [at, color] of stops) gradient.addColorStop(at, color)
    return gradient
  }

  ctx.clearRect(0, 0, size, size)
  ctx.fillStyle = shade([[0, '#7f9dff70'], [0.35, '#6384ff2e'], [1, '#6384ff00']], radius * 0.98, middle)
  ctx.fillRect(0, 0, size, size)
  disc()
  ctx.fillStyle = SEA
  ctx.fill()

  ctx.save()
  ctx.clip()
  ctx.lineJoin = 'round'
  ctx.strokeStyle = '#86a0e01f'
  ctx.lineWidth = 1
  ctx.beginPath()
  const line = (points: [number, number][]) => {
    let drawing = false
    for (const [lon, lat] of points) {
      const { x, y, z } = project(lon, lat, view)
      if (z > 0 && drawing) ctx.lineTo(middle + x * radius, middle + y * radius)
      else if (z > 0) ctx.moveTo(middle + x * radius, middle + y * radius)
      drawing = z > 0
    }
  }
  const steps = (from: number, to: number, by: number) => Array.from({ length: (to - from) / by + 1 }, (_, n) => from + n * by)
  for (const lon of steps(-180, 150, 30)) line(steps(-80, 80, 5).map((lat) => [lon, lat]))
  for (const lat of steps(-60, 60, 30)) line(steps(-180, 180, 5).map((lon) => [lon, lat]))
  ctx.stroke()

  for (const { code, rings } of shapes) {
    ctx.beginPath()
    for (const ring of rings) {
      const points: [number, number][] = []
      let seen = false
      for (let i = 0; i < ring.length; i += 2) {
        const { x, y, z } = project(ring[i] / 10, ring[i + 1] / 10, view)
        // A point on the far side moves out to the rim, so that a country crossing it stays a closed shape.
        const reach = z > 0 ? radius : (radius * 1.02) / Math.hypot(x, y)
        points.push([middle + x * reach, middle + y * reach])
        seen ||= z > 0
      }
      if (!seen) continue
      points.forEach(([x, y], n) => (n ? ctx.lineTo(x, y) : ctx.moveTo(x, y)))
      ctx.closePath()
    }
    const tier = tiers.get(code)
    ctx.fillStyle = code && code === picked ? PICKED : tier ? TIER_COLORS[tier] : UNLISTED
    ctx.fill('evenodd')
    ctx.strokeStyle = SEA
    ctx.stroke()
  }

  for (const { code, lon, lat } of dots(shapes)) {
    const { x, y, z } = project(lon, lat, view)
    if (z <= 0) continue
    ctx.beginPath()
    ctx.arc(middle + x * radius, middle + y * radius, 3.5, 0, Math.PI * 2)
    ctx.fillStyle = code === picked ? PICKED : TIER_COLORS[tiers.get(code)!]
    ctx.fill()
  }

  // Light falls from the upper left.
  disc()
  ctx.fillStyle = shade([[0, '#ffffff14'], [0.45, '#0a122600'], [1, '#070d1ccc']], 0, radius * 1.12, middle - radius * 0.42, middle - radius * 0.42)
  ctx.fill()
  ctx.restore()
  disc()
  ctx.strokeStyle = '#a9bdff59'
  ctx.lineWidth = 1.25
  ctx.stroke()
}

/** The rest of the square is left for the glow around the globe. */
export const globeRadius = (size: number) => size * 0.44
