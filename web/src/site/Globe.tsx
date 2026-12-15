import { useEffect, useRef, useState, type PointerEvent } from 'react'
import { Pause, Play } from 'lucide-react'
import { t } from '../i18n'
import { countryAt, drawGlobe, globeRadius, turnTo, unproject, type Shape, type View } from './globeDrawing'
import { clamp, glide, stillMotion } from './motion'
import { OBSERVATORY } from './observatoryData'

const DEGREES_PER_SECOND = 3
/** How long a country that was picked or dragged to stays in front before the globe turns on. */
const HOLD_MS = 3000

export function Globe({ code, onPick }: { code: string; onPick: (code: string) => void }) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const [turning, setTurning] = useState(true)
  const view = useRef<View>({ lon: 20, lat: 24 })
  const target = useRef<View | null>(null)
  const heldUntil = useRef(0)
  const drag = useRef<{ x: number; y: number; view: View; moved: boolean } | null>(null)
  const shapes = useRef<Shape[]>([])

  useEffect(() => {
    if (stillMotion()) setTurning(false)
    import('./world.json').then((world) => {
      shapes.current = world.default
    })
  }, [])

  useEffect(() => {
    const place = OBSERVATORY.countries.find((country) => country.code === code)
    if (!place || place.lon === null || place.lat === null) return
    target.current = { lon: turnTo(view.current.lon, place.lon), lat: clamp(place.lat - 8, -50, 50) }
    heldUntil.current = performance.now() + HOLD_MS
  }, [code])

  useEffect(() => {
    const element = canvas.current
    const ctx = element?.getContext('2d')
    if (!element || !ctx) return
    let frame = 0
    let last = 0
    let drawn = ''
    const draw = (now: number) => {
      frame = requestAnimationFrame(draw)
      const passed = Math.min(50, now - last)
      last = now
      const at = view.current
      if (target.current) {
        const still = stillMotion()
        const next: View = {
          lon: glide(at.lon, target.current.lon, 0.05, still ? 1 : 0.07),
          lat: glide(at.lat, target.current.lat, 0.05, still ? 1 : 0.07),
        }
        if (next.lon === target.current.lon && next.lat === target.current.lat) target.current = null
        view.current = next
      } else if (turning && !drag.current && now > heldUntil.current) {
        view.current = { lon: at.lon + (DEGREES_PER_SECOND * passed) / 1000, lat: at.lat }
      }
      const size = element.clientWidth
      const scale = Math.min(window.devicePixelRatio || 1, 2)
      const state = [view.current.lon, view.current.lat, size, scale, code, shapes.current.length].join()
      if (state === drawn) return
      drawn = state
      if (element.width !== Math.round(size * scale)) element.width = element.height = Math.round(size * scale)
      ctx.setTransform(scale, 0, 0, scale, 0, 0)
      drawGlobe(ctx, size, shapes.current, view.current, code)
    }
    const observer = new IntersectionObserver(([entry]) => {
      cancelAnimationFrame(frame)
      if (entry.isIntersecting) frame = requestAnimationFrame(draw)
    })
    observer.observe(element)
    return () => {
      observer.disconnect()
      cancelAnimationFrame(frame)
    }
  }, [code, turning])

  const placeAt = (event: PointerEvent<HTMLCanvasElement>) => {
    const box = event.currentTarget.getBoundingClientRect()
    const radius = globeRadius(box.width)
    return unproject((event.clientX - box.left - box.width / 2) / radius, (event.clientY - box.top - box.height / 2) / radius, view.current)
  }
  const listed = (place: View | null) => {
    const found = place && countryAt(shapes.current, place)
    return OBSERVATORY.countries.some((country) => country.code === found) ? found : null
  }

  return (
    <div className="globe">
      <canvas
        ref={canvas}
        role="img"
        aria-label={t('Globe of open transit data coverage')}
        onPointerDown={(event) => {
          if (!placeAt(event)) return
          event.currentTarget.setPointerCapture(event.pointerId)
          target.current = null
          drag.current = { x: event.clientX, y: event.clientY, view: view.current, moved: false }
        }}
        onPointerMove={(event) => {
          const from = drag.current
          if (!from) {
            event.currentTarget.style.cursor = listed(placeAt(event)) ? 'pointer' : ''
            return
          }
          const [x, y] = [event.clientX - from.x, event.clientY - from.y]
          from.moved ||= Math.hypot(x, y) > 5
          if (!from.moved) return
          const degrees = 60 / globeRadius(event.currentTarget.clientWidth)
          view.current = { lon: from.view.lon - x * degrees, lat: clamp(from.view.lat + y * degrees, -70, 70) }
        }}
        onPointerUp={(event) => {
          const from = drag.current
          drag.current = null
          if (!from) return
          heldUntil.current = performance.now() + HOLD_MS
          const found = from.moved ? null : listed(placeAt(event))
          if (found) onPick(found)
        }}
        onPointerCancel={() => {
          drag.current = null
        }}
      />
      <button type="button" className="globe-pause" onClick={() => setTurning(!turning)} aria-label={turning ? t('Stop the globe') : t('Turn the globe')}>
        {turning ? <Pause size={16} aria-hidden="true" /> : <Play size={16} aria-hidden="true" />}
      </button>
    </div>
  )
}
